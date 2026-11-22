// Package seal — шифрование личных данных на сервере (envelope encryption): текст сообщений,
// имена и файлы вложений. Утёкший дамп базы, резервная копия или бакет без мастер-ключа бесполезны.
//
// Мастер-ключ (MESSAGE_KEY, 32 байта в base64) хранится вне базы. Из него через HKDF-SHA256 выводятся
// ключи: один для текстов и свой для каждого файла (по случайной соли из заголовка файла).
// Шифр — AES-256-GCM. В каждой шифровке есть номер ключа (первые 4 байта SHA-256 мастер-ключа),
// поэтому ключ можно сменить: новый пишется в MESSAGE_KEY, прежний — в MESSAGE_KEYS_OLD, и старые
// данные читаются, пока их не перешифруют.
//
// Файлы шифруются кусками по 64 КиБ (схема STREAM: номер куска и признак последнего — в nonce),
// поэтому их можно отдавать с Range — перематывать аудио и докачивать, расшифровывая только нужное.
// Куски нельзя переставить, отрезать или подставить из другого файла: путь файла входит в AAD.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	keySize   = 32
	idSize    = 4
	nonceSize = 12
	tagSize   = 16
	saltSize  = 16
	// ChunkSize — открытый текст одного куска файла.
	ChunkSize = 64 << 10
)

// magic — начало зашифрованного файла: так старые (открытые) файлы отличаются от новых.
var magic = []byte("ADSEAL1\n")

// HeaderSize — заголовок файла: magic, номер ключа, соль.
var HeaderSize = int64(len(magic) + idSize + saltSize)

var (
	ErrUnknownKey = errors.New("seal: шифровка сделана ключом, которого нет (MESSAGE_KEY / MESSAGE_KEYS_OLD)")
	ErrCorrupt    = errors.New("seal: данные повреждены или подменены")
)

type key struct {
	id     [idSize]byte
	master []byte
	text   cipher.AEAD
}

// Keys — текущий ключ (им шифруется всё новое) и прежние (только для чтения).
type Keys struct {
	current *key
	byID    map[[idSize]byte]*key
}

// ParseKey — ключ из base64 (стандартный или URL-вариант); ровно 32 байта.
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			if len(b) != keySize {
				return nil, fmt.Errorf("ключ должен быть %d байт, а он %d (создать: openssl rand -base64 32)", keySize, len(b))
			}
			return b, nil
		}
	}
	return nil, errors.New("ключ не в base64 (создать: openssl rand -base64 32)")
}

// New — current и необязательные прежние ключи в base64.
func New(current string, old ...string) (*Keys, error) {
	k := &Keys{byID: map[[idSize]byte]*key{}}
	for i, s := range append([]string{current}, old...) {
		if strings.TrimSpace(s) == "" {
			if i == 0 {
				return nil, errors.New("не задан ключ шифрования сообщений")
			}
			continue
		}
		master, err := ParseKey(s)
		if err != nil {
			return nil, err
		}
		one, err := newKey(master)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			k.current = one
		}
		if _, dup := k.byID[one.id]; !dup {
			k.byID[one.id] = one
		}
	}
	return k, nil
}

func newKey(master []byte) (*key, error) {
	sum := sha256.Sum256(master)
	k := &key{master: master}
	copy(k.id[:], sum[:idSize])
	textKey, err := hkdf.Key(sha256.New, master, nil, "anidale message text v1", keySize)
	if err != nil {
		return nil, err
	}
	if k.text, err = gcm(textKey); err != nil {
		return nil, err
	}
	return k, nil
}

func gcm(k []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// ---------- Текст ----------

// Seal шифрует короткие данные (текст, имя файла). scope — к чему они привязаны (диалог):
// шифровку нельзя перенести в другой диалог, она не расшифруется.
func (k *Keys) Seal(plain, scope string) []byte {
	out := make([]byte, idSize+nonceSize, idSize+nonceSize+len(plain)+tagSize)
	copy(out, k.current.id[:])
	if _, err := rand.Read(out[idSize:]); err != nil {
		panic(err) // crypto/rand не ломается; без случайного nonce шифровать нельзя
	}
	return k.current.text.Seal(out, out[idSize:idSize+nonceSize], []byte(plain), []byte(scope))
}

// Open — обратное к Seal.
func (k *Keys) Open(sealed []byte, scope string) (string, error) {
	if len(sealed) < idSize+nonceSize+tagSize {
		return "", ErrCorrupt
	}
	one := k.byID[[idSize]byte(sealed[:idSize])]
	if one == nil {
		return "", ErrUnknownKey
	}
	plain, err := one.text.Open(nil, sealed[idSize:idSize+nonceSize], sealed[idSize+nonceSize:], []byte(scope))
	if err != nil {
		return "", ErrCorrupt
	}
	return string(plain), nil
}

// Current — шифровка сделана текущим ключом (иначе её стоит перешифровать).
func (k *Keys) Current(sealed []byte) bool {
	return len(sealed) >= idSize && [idSize]byte(sealed[:idSize]) == k.current.id
}

// ---------- Файлы ----------

// IsSealed — начало файла похоже на зашифрованный файл.
func IsSealed(head []byte) bool {
	return len(head) >= len(magic) && string(head[:len(magic)]) == string(magic)
}

func (one *key) fileCipher(salt []byte) (cipher.AEAD, error) {
	fk, err := hkdf.Key(sha256.New, one.master, salt, "anidale file v1", keySize)
	if err != nil {
		return nil, err
	}
	return gcm(fk)
}

func chunkNonce(i uint64, last bool) []byte {
	n := make([]byte, nonceSize)
	binary.BigEndian.PutUint64(n[:8], i)
	if last {
		n[nonceSize-1] = 1
	}
	return n
}

// SealFile шифрует src в dst. rel — путь файла в хранилище: входит в AAD каждого куска.
func (k *Keys) SealFile(dst io.Writer, src io.Reader, rel string) error {
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	aead, err := k.current.fileCipher(salt)
	if err != nil {
		return err
	}
	header := append(append(append([]byte{}, magic...), k.current.id[:]...), salt...)
	if _, err := dst.Write(header); err != nil {
		return err
	}
	// Читаем на кусок вперёд: последний кусок помечается особо, а узнать, что он последний, можно только заранее
	cur, next := make([]byte, ChunkSize), make([]byte, ChunkSize)
	n, err := io.ReadFull(src, cur)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return err
	}
	out := make([]byte, 0, ChunkSize+tagSize)
	for i := uint64(0); ; i++ {
		m := 0
		if n == ChunkSize {
			m, err = io.ReadFull(src, next)
			if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
				return err
			}
		}
		last := m == 0
		out = aead.Seal(out[:0], chunkNonce(i, last), cur[:n], []byte(rel))
		if _, err := dst.Write(out); err != nil {
			return err
		}
		if last {
			return nil
		}
		cur, next, n = next, cur, m
	}
}

// SealedSize — размер зашифрованного файла по размеру открытого.
func SealedSize(plain int64) int64 {
	chunks := plain/ChunkSize + 1
	if plain > 0 && plain%ChunkSize == 0 {
		chunks--
	}
	return HeaderSize + plain + chunks*tagSize
}

// Reader — расшифровка файла с произвольным доступом (io.ReadSeeker для http.ServeContent).
type Reader struct {
	src    io.ReaderAt
	rel    string
	aead   cipher.AEAD
	body   int64 // зашифрованные куски без заголовка
	chunks int64
	size   int64 // открытый текст
	pos    int64

	cached int64 // номер расшифрованного куска в buf, -1 — нет
	buf    []byte
	raw    []byte
}

// OpenFile — расшифровка файла размером size (вместе с заголовком), прочитанного через src.
func (k *Keys) OpenFile(src io.ReaderAt, size int64, rel string) (*Reader, error) {
	if size < HeaderSize+tagSize {
		return nil, ErrCorrupt
	}
	header := make([]byte, HeaderSize)
	if _, err := src.ReadAt(header, 0); err != nil {
		return nil, err
	}
	if !IsSealed(header) {
		return nil, ErrCorrupt
	}
	one := k.byID[[idSize]byte(header[len(magic):len(magic)+idSize])]
	if one == nil {
		return nil, ErrUnknownKey
	}
	aead, err := one.fileCipher(header[len(magic)+idSize:])
	if err != nil {
		return nil, err
	}
	body := size - HeaderSize
	full := int64(ChunkSize + tagSize)
	chunks := (body + full - 1) / full
	plain := body - chunks*tagSize
	if plain < 0 || (chunks > 1 && body-(chunks-1)*full < tagSize) {
		return nil, ErrCorrupt
	}
	return &Reader{src: src, rel: rel, aead: aead, body: body, chunks: chunks, size: plain, cached: -1,
		buf: make([]byte, 0, ChunkSize), raw: make([]byte, full)}, nil
}

// Size — размер расшифрованного файла.
func (r *Reader) Size() int64 { return r.size }

func (r *Reader) chunk(i int64) error {
	if r.cached == i {
		return nil
	}
	full := int64(ChunkSize + tagSize)
	start := i * full
	length := min(full, r.body-start)
	raw := r.raw[:length]
	if _, err := r.src.ReadAt(raw, HeaderSize+start); err != nil && !(errors.Is(err, io.EOF) && int64(len(raw)) == length) {
		return err
	}
	plain, err := r.aead.Open(r.buf[:0], chunkNonce(uint64(i), i == r.chunks-1), raw, []byte(r.rel))
	if err != nil {
		r.cached = -1
		return ErrCorrupt
	}
	r.buf, r.cached = plain, i
	return nil
}

func (r *Reader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	i := r.pos / ChunkSize
	if err := r.chunk(i); err != nil {
		return 0, err
	}
	n := copy(p, r.buf[r.pos-i*ChunkSize:])
	r.pos += int64(n)
	return n, nil
}

func (r *Reader) Seek(offset int64, whence int) (int64, error) {
	var pos int64
	switch whence {
	case io.SeekStart:
		pos = offset
	case io.SeekCurrent:
		pos = r.pos + offset
	case io.SeekEnd:
		pos = r.size + offset
	default:
		return 0, errors.New("seal: неверный whence")
	}
	if pos < 0 {
		return 0, errors.New("seal: отрицательная позиция")
	}
	r.pos = pos
	return pos, nil
}
