// Package storage — файлы в хранилище: загрузка с проверкой формата и безопасное удаление.
package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/seal"
)

// MaxUserFile — один файл от пользователя: 2 ГБ. Больше не влезает в размер файла в базе (integer)
// и в Int GraphQL; весь запрос и так ограничен 2100 МБ (nginx и обработчик /graphql).
const MaxUserFile = 2<<30 - 1

type Root struct {
	dir string
	log *slog.Logger
	s3  *remote
	// keys и sealedDirs — шифрование файлов (sealed.go)
	keys       *seal.Keys
	sealedDirs []string
}

func New(dir string, log *slog.Logger) *Root { return &Root{dir: dir, log: log} }

// Clean — путь внутри хранилища или "", если он пытается выйти наружу.
func Clean(rel string) string {
	if rel == "" || strings.ContainsAny(rel, "\\\x00") || strings.HasPrefix(rel, "/") {
		return ""
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	return path.Clean(rel)
}

// Full — путь на диске.
func (r *Root) Full(rel string) string { return filepath.Join(r.dir, filepath.FromSlash(rel)) }

// ImageFiles — все файлы картинки по пути без расширения: webp и AVIF полного размера
// и варианты по ширине (их пишет сервис media, клиент выбирает через srcset).
func ImageFiles(stem string) []string {
	return []string{stem + ".webp", stem + ".avif", stem + "-960.webp", stem + "-960.avif", stem + "-480.webp", stem + "-480.avif"}
}

// Originals — оригиналы без сжатия картинки stem (<stem>-orig.<формат>) на диске и в бакете:
// формат у каждого свой, поэтому файлы ищутся. Пути — относительно хранилища.
func (r *Root) Originals(stem string) []string {
	return append(localOriginals(r.dir, stem), r.remoteOriginals(stem)...)
}

func localOriginals(dir, stem string) []string {
	found, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(stem)) + "-orig.*")
	var out []string
	for _, f := range found {
		if rel, err := filepath.Rel(dir, f); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
	}
	return out
}

// Remove удаляет файл (ext добавляется к пути: картинки в базе хранятся без .webp).
// Для картинки (ext == ".webp") удаляются и все её варианты, и оригинал без сжатия (<путь>-orig.*).
// Удаляется и с диска, и из бакета. Отсутствующий файл — не ошибка.
func (r *Root) Remove(rel, ext string) {
	clean := Clean(rel)
	if clean == "" {
		return
	}
	files := []string{clean + ext}
	if ext == ".webp" {
		files = append(ImageFiles(clean), r.Originals(clean)...)
	}
	for _, f := range files {
		r.removeLocal(f)
	}
	r.removeRemote(files, "")
}

// retryDelay — пауза между попытками удалить занятый файл.
var retryDelay = 30 * time.Second

// retryRemove удаляет файл позже. На Windows файл, который сейчас кто-то скачивает или смотрит,
// удалить нельзя; через полминуты-минуту он обычно освобождается. Десять попыток, потом — в журнал.
func (r *Root) retryRemove(rel string, first error) {
	err := first
	for range 10 {
		time.Sleep(retryDelay)
		if err = os.Remove(r.Full(rel)); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
	}
	r.log.Error("не удалось удалить файл", "file", rel, "err", err)
}

// Move переносит файл внутри хранилища (заменяя существующий: тот же путь — то же содержимое).
func (r *Root) Move(from, to string) error {
	from, to = Clean(from), Clean(to)
	if from == "" || to == "" {
		return errors.New("неверный путь в хранилище")
	}
	if err := os.MkdirAll(filepath.Dir(r.Full(to)), 0o755); err != nil {
		return err
	}
	return os.Rename(r.Full(from), r.Full(to))
}

// RemoveDir удаляет каталог со всем содержимым (HLS серии) с диска и из бакета. Корень и каталоги верхнего уровня не трогает.
func (r *Root) RemoveDir(rel string) {
	clean := Clean(rel)
	if clean == "" || strings.Count(clean, "/") < 2 {
		return
	}
	if err := os.RemoveAll(r.Full(clean)); err != nil {
		r.log.Error("не удалось удалить каталог", "dir", clean, "err", err)
	}
	r.removeRemote(nil, clean+"/")
}

// Format — что за файл: расширение, которое выбирает сервер, и MIME.
type Format struct {
	Ext  string
	Type string
}

// Saved — сохранённый файл.
type Saved struct {
	File   string
	Size   int64
	Format Format
	// SHA256 — хеш содержимого (hex): по нему находится уже загруженный такой же файл.
	// Считается на лету, пока файл пишется: отдельно читать его не нужно.
	SHA256 string
}

// Save пишет поток в dir под случайным именем. Формат определяет detect по первым байтам (не по имени
// и MIME от клиента: их можно подделать). Файл больше limit не принимается; tooLarge и badFormat —
// тексты ошибок для человека.
func (r *Root) Save(src io.Reader, dir string, limit int64, detect func(head []byte) (Format, bool), tooLarge, badFormat string) (Saved, error) {
	if err := os.MkdirAll(r.Full(dir), 0o755); err != nil {
		return Saved{}, err
	}
	head := make([]byte, 16)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return Saved{}, err
	}
	format, ok := detect(head[:n])
	if !ok {
		return Saved{}, apperr.New(badFormat)
	}
	name := make([]byte, 16)
	_, _ = rand.Read(name)
	// Без расширения (Ext == "") сервер не угадает тип по имени и не отдаст файл как html/svg/js
	rel := dir + "/" + hex.EncodeToString(name)
	if format.Ext != "" {
		rel += "." + format.Ext
	}
	temp := r.Full(rel) + ".part"
	f, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return Saved{}, err
	}
	sum := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, sum), io.MultiReader(strings.NewReader(string(head[:n])), io.LimitReader(src, limit-int64(n)+1)))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && written > limit {
		err = apperr.New(tooLarge)
	}
	if err == nil {
		err = os.Rename(temp, r.Full(rel))
	}
	if err != nil {
		_ = os.Remove(temp)
		return Saved{}, err
	}
	return Saved{File: rel, Size: written, Format: format, SHA256: hex.EncodeToString(sum.Sum(nil))}, nil
}
