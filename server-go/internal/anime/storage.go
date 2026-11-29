package anime

import (
	platformstorage "anidale/internal/platform/storage"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/media"
)

// Файлы каталога лежат в storage/anime и открыты всем, кроме anime/incoming —
// там загрузки, ещё не привязанные к серии.
const (
	animeDir    = "anime"
	incomingDir = "anime/incoming"
	// HLSDir — каталог нарезанных в HLS серий: anime/hls/<uuid>/master.m3u8.
	HLSDir = "anime/hls"
	// MaxVideoSize — серия целиком: исходник 1080p спокойно бывает больше гигабайта.
	MaxVideoSize = 2 << 30
)

// ErrTooLarge — файл больше лимита: обработчик загрузки отвечает 413.
var ErrTooLarge = errors.New("Видео больше 2 ГБ")

type storage struct {
	root  string
	media *media.Client
	log   *slog.Logger
	// shared — общее хранилище с бакетом; nil — только диск (тесты)
	shared *platformstorage.Root
}

// Video — загруженный и проверенный видеофайл.
type Video struct {
	File     string  `json:"file"`
	Size     int64   `json:"size"`
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *storage) full(rel string) string { return filepath.Join(s.root, filepath.FromSlash(rel)) }

// inside — путь внутри папки dir хранилища или "", если он ведёт наружу.
func inside(rel, dir string) string {
	clean := path.Clean("/" + strings.TrimSpace(rel))[1:]
	if strings.Contains(rel, `\`) || !strings.HasPrefix(clean, dir+"/") {
		return ""
	}
	return clean
}

// removeImage удаляет картинку: в базе путь без расширения, на диске — .webp.
func (s *storage) removeImage(rel string) {
	if rel = inside(rel, animeDir); rel == "" {
		return
	}
	if s.shared != nil {
		s.shared.Remove(rel, ".webp")
		return
	}
	for _, f := range platformstorage.ImageFiles(rel) {
		if err := os.Remove(s.full(f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Error("не удалось удалить картинку аниме", "file", f, "err", err)
		}
	}
}

// removeHLS удаляет каталог HLS серии ("anime/hls/<uuid>") целиком.
func (s *storage) removeHLS(rel string) {
	rel = inside(rel, HLSDir)
	if rel == "" || strings.Count(rel, "/") != 2 {
		return
	}
	if s.shared != nil {
		s.shared.RemoveDir(rel)
		return
	}
	if err := os.RemoveAll(s.full(rel)); err != nil {
		s.log.Error("не удалось удалить HLS серии", "dir", rel, "err", err)
	}
}

// removeVideo удаляет видео внутри anime/ и опустевшие папки серии и релиза.
func (s *storage) removeVideo(rel string) {
	rel = inside(rel, animeDir)
	if rel == "" {
		return
	}
	if _, ok := media.TypeByExt(strings.TrimPrefix(path.Ext(rel), ".")); !ok {
		return
	}
	if s.shared != nil {
		s.shared.Remove(rel, "")
	} else if err := os.Remove(s.full(rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Error("не удалось удалить видео аниме", "file", rel, "err", err)
		return
	}
	root := s.full(animeDir)
	for dir := filepath.Dir(s.full(rel)); strings.HasPrefix(dir, root+string(filepath.Separator)); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break // в папке ещё что-то есть
		}
	}
}

// SaveIncoming пишет поток прямо на диск, без буфера в памяти. Сначала во временный файл:
// недокачанный кусок не должен выглядеть как рабочая серия. Формат — по первым байтам,
// потом сервис media (ffprobe) проверяет файл целиком, а mp4 с индексом в конце переупаковывается.
func (s *storage) SaveIncoming(ctx context.Context, src io.Reader, fileName string) (Video, error) {
	dir := s.full(incomingDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Video{}, err
	}
	temp := filepath.Join(dir, ".upload-"+randomHex(16))
	f, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return Video{}, err
	}
	keep := false
	defer func() {
		f.Close()
		if !keep {
			_ = os.Remove(temp)
		}
	}()

	head := make([]byte, 12)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return Video{}, err
	}
	if n == 0 {
		return Video{}, &media.ErrRejected{Reason: "Файл пустой"}
	}
	format, ok := media.Detect(head[:n])
	if !ok {
		return Video{}, &media.ErrRejected{Reason: "Можно загружать только видео (mp4, webm, ogv)"}
	}
	if _, err := f.Write(head[:n]); err != nil {
		return Video{}, err
	}
	// +1 байт: так видно, что файл больше лимита, не дочитывая его до конца
	written, err := io.Copy(f, io.LimitReader(src, MaxVideoSize-int64(n)+1))
	if err != nil {
		return Video{}, err
	}
	if int64(n)+written > MaxVideoSize {
		return Video{}, ErrTooLarge
	}
	if err := f.Close(); err != nil {
		return Video{}, err
	}

	info, err := s.prepare(ctx, temp, format.Ext)
	if err != nil {
		return Video{}, err
	}
	rel := incomingDir + "/" + randomHex(16) + "." + format.Ext
	if err := os.Rename(temp, s.full(rel)); err != nil {
		return Video{}, err
	}
	keep = true
	stat, err := os.Stat(s.full(rel))
	if err != nil {
		return Video{}, err
	}
	return Video{File: rel, Size: stat.Size(), Type: format.Type, Title: titleFromName(fileName), Duration: duration(info)}, nil
}

// prepare — проверка файла и faststart для mp4 в сервисе media. Без media шаг пропускается.
func (s *storage) prepare(ctx context.Context, file, ext string) (*media.VideoInfo, error) {
	rel, err := filepath.Rel(s.root, file)
	if err != nil {
		return nil, err
	}
	return s.media.PrepareVideo(ctx, filepath.ToSlash(rel), ext == "mp4")
}

// Accept привязывает загрузку из anime/incoming к серии: переносит на её ключ
// anime/<релиз>/<серия>/source-<id>.<ext>. Так мутация не может сослаться на чужой файл.
func (s *storage) Accept(ctx context.Context, rel string, releaseID, number int) (Video, error) {
	notFound := apperr.New("Видео не найдено. Загрузите файл заново")
	clean := inside(rel, incomingDir)
	ext := strings.TrimPrefix(path.Ext(clean), ".")
	videoType, ok := media.TypeByExt(ext)
	if clean == "" || !ok || strings.HasPrefix(path.Base(clean), ".") {
		return Video{}, notFound
	}
	stat, err := os.Stat(s.full(clean))
	if err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 {
		return Video{}, notFound
	}
	// Файл уже проверен при загрузке; повторная проверка в media быстрая и нужна ради длительности
	info, _ := s.media.PrepareVideo(ctx, clean, false)
	key := path.Join(animeDir, strconv.Itoa(releaseID), strconv.Itoa(number), "source-"+randomHex(4)+"."+ext)
	if err := os.MkdirAll(filepath.Dir(s.full(key)), 0o755); err != nil {
		return Video{}, err
	}
	if err := os.Rename(s.full(clean), s.full(key)); err != nil {
		return Video{}, err
	}
	return Video{File: key, Size: stat.Size(), Type: videoType, Title: titleFromName(path.Base(clean)), Duration: duration(info)}, nil
}

// Discard убирает загрузку, которую так и не привязали к серии.
func (s *storage) Discard(rel string) {
	if clean := inside(rel, incomingDir); clean != "" {
		if err := os.Remove(s.full(clean)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Error("не удалось удалить загрузку", "file", clean, "err", err)
		}
	}
}

func duration(info *media.VideoInfo) float64 {
	if info == nil {
		return 0
	}
	return info.Duration
}

func titleFromName(name string) string {
	title := strings.TrimSpace(strings.TrimSuffix(name, path.Ext(name)))
	if r := []rune(title); len(r) > 120 {
		title = string(r[:120])
	}
	if title == "" {
		return "Видео"
	}
	return title
}
