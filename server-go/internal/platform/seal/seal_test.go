package seal

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"testing"
)

func newKeyString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func TestText(t *testing.T) {
	k, err := New(newKeyString())
	if err != nil {
		t.Fatal(err)
	}
	sealed := k.Seal("привет", "conv:1")
	if bytes.Contains(sealed, []byte("привет")) {
		t.Fatal("текст виден в шифровке")
	}
	if got, err := k.Open(sealed, "conv:1"); err != nil || got != "привет" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if _, err := k.Open(sealed, "conv:2"); !errors.Is(err, ErrCorrupt) {
		t.Fatal("шифровка открылась в чужом диалоге")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := k.Open(sealed, "conv:1"); !errors.Is(err, ErrCorrupt) {
		t.Fatal("подмена не замечена")
	}
}

func TestRotation(t *testing.T) {
	oldKey, newKey := newKeyString(), newKeyString()
	before, _ := New(oldKey)
	sealed := before.Seal("старое", "s")
	after, err := New(newKey, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := after.Open(sealed, "s"); err != nil || got != "старое" {
		t.Fatalf("старым ключом не читается: %q %v", got, err)
	}
	if after.Current(sealed) || !after.Current(after.Seal("x", "s")) {
		t.Fatal("Current путает ключи")
	}
	only, _ := New(newKey)
	if _, err := only.Open(sealed, "s"); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("ожидалась ErrUnknownKey, а %v", err)
	}
}

func TestBadKey(t *testing.T) {
	if _, err := New("коротко"); err == nil {
		t.Fatal("принят неверный ключ")
	}
	if _, err := New(base64.StdEncoding.EncodeToString([]byte("16 байт - мало!"))); err == nil {
		t.Fatal("принят короткий ключ")
	}
}

func TestFile(t *testing.T) {
	k, _ := New(newKeyString())
	for _, size := range []int{0, 1, ChunkSize - 1, ChunkSize, ChunkSize + 1, 3*ChunkSize + 777} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		var enc bytes.Buffer
		if err := k.SealFile(&enc, bytes.NewReader(plain), "messages/files/a"); err != nil {
			t.Fatal(err)
		}
		if int64(enc.Len()) != SealedSize(int64(size)) {
			t.Fatalf("размер %d: SealedSize = %d, а на деле %d", size, SealedSize(int64(size)), enc.Len())
		}
		if !IsSealed(enc.Bytes()) {
			t.Fatal("нет заголовка")
		}
		r, err := k.OpenFile(bytes.NewReader(enc.Bytes()), int64(enc.Len()), "messages/files/a")
		if err != nil {
			t.Fatal(err)
		}
		if r.Size() != int64(size) {
			t.Fatalf("Size = %d, ждали %d", r.Size(), size)
		}
		got, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("размер %d: расшифровка не совпала (%v)", size, err)
		}
		// Произвольный доступ, как у Range
		if size > 10 {
			off := int64(size) - 7
			_, _ = r.Seek(off, io.SeekStart)
			part := make([]byte, 7)
			if _, err := io.ReadFull(r, part); err != nil || !bytes.Equal(part, plain[off:]) {
				t.Fatalf("Seek: %v", err)
			}
		}
	}
}

func TestFileTamper(t *testing.T) {
	k, _ := New(newKeyString())
	plain := make([]byte, 2*ChunkSize+5)
	var enc bytes.Buffer
	_ = k.SealFile(&enc, bytes.NewReader(plain), "messages/files/a")
	read := func(data []byte, rel string) error {
		r, err := k.OpenFile(bytes.NewReader(data), int64(len(data)), rel)
		if err != nil {
			return err
		}
		_, err = io.ReadAll(r)
		return err
	}
	if err := read(enc.Bytes(), "messages/files/b"); err == nil {
		t.Fatal("файл открылся под чужим путём")
	}
	// Отрезанный хвост: последний целый кусок не помечен как последний
	cut := enc.Bytes()[:HeaderSize+2*(ChunkSize+tagSize)]
	if err := read(cut, "messages/files/a"); err == nil {
		t.Fatal("обрезка не замечена")
	}
	broken := bytes.Clone(enc.Bytes())
	broken[HeaderSize+100] ^= 1
	if err := read(broken, "messages/files/a"); err == nil {
		t.Fatal("подмена не замечена")
	}
}
