package video

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Пока загрузка выключена (VIDEO_UPLOAD), Store отказывает до того, как что-то запишет в хранилище.
func TestStoreRefusesWhenUploadsOff(t *testing.T) {
	s := &Service{}
	if s.Uploads() {
		t.Fatal("по умолчанию загрузка должна быть выключена")
	}
	if _, err := s.Store(context.Background(), strings.NewReader("data"), "clip.mp4"); !errors.Is(err, ErrUploadsOff) {
		t.Fatalf("ждали ErrUploadsOff, получили %v", err)
	}
	var none *Service
	if none.Uploads() {
		t.Fatal("без сервиса загрузка выключена")
	}
	s.SetUploads(true)
	if !s.Uploads() {
		t.Fatal("SetUploads(true) не включил загрузку")
	}
}
