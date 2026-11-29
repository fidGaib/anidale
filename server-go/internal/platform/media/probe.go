// Package media — клиент сервиса media (Rust): картинки, проверка и сжатие видео. Здесь же
// определение формата видео по первым байтам. Сам Go-сервер ffmpeg не запускает.
package media

import (
	"bytes"
	"fmt"
	"math"
)

// ErrRejected — файл не прошёл проверку: битый, обрезанный или без видеодорожки. Текст можно показать человеку.
type ErrRejected struct{ Reason string }

func (e *ErrRejected) Error() string { return e.Reason }

func reject(reason string) error { return &ErrRejected{Reason: reason} }

type Format struct {
	Ext  string
	Type string
}

// Detect определяет формат по первым байтам: имени и MIME от клиента верить нельзя.
func Detect(head []byte) (Format, bool) {
	switch {
	case len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")):
		return Format{Ext: "mp4", Type: "video/mp4"}, true
	case len(head) >= 4 && bytes.Equal(head[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return Format{Ext: "webm", Type: "video/webm"}, true
	case len(head) >= 4 && bytes.Equal(head[:4], []byte("OggS")):
		return Format{Ext: "ogv", Type: "video/ogg"}, true
	}
	return Format{}, false
}

// TypeByExt — MIME по расширению, которое выбрал сервер.
func TypeByExt(ext string) (string, bool) {
	t, ok := map[string]string{"mp4": "video/mp4", "webm": "video/webm", "ogv": "video/ogg"}[ext]
	return t, ok
}

// FormatDuration — длительность для карточки серии: «24:00».
func FormatDuration(seconds float64) string {
	total := int(math.Round(seconds))
	if total <= 0 || total/60 > 999 {
		return ""
	}
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}
