package storage

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, r *Root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.Full(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Full(rel), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(r *Root, rel string) bool {
	_, err := os.Stat(r.Full(rel))
	return err == nil
}

// Удаление картинки забирает и оригинал без сжатия, но не чужие файлы с похожим именем.
func TestRemoveImageTakesOriginal(t *testing.T) {
	r := New(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, f := range append(ImageFiles("posts/ab/abc"), "posts/ab/abc-orig.png", "posts/ab/abcd-orig.png") {
		write(t, r, f)
	}
	r.Remove("posts/ab/abc", ".webp")
	for _, f := range append(ImageFiles("posts/ab/abc"), "posts/ab/abc-orig.png") {
		if exists(r, f) {
			t.Errorf("%s остался", f)
		}
	}
	if !exists(r, "posts/ab/abcd-orig.png") {
		t.Error("удалён оригинал другой картинки")
	}
}

// Без бакета Exists смотрит только на диск и не выпускает путь за пределы хранилища.
func TestExistsOnDisk(t *testing.T) {
	r := New(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	write(t, r, "posts/ab/abc.webp")
	ctx := context.Background()
	for rel, want := range map[string]bool{"posts/ab/abc.webp": true, "posts/ab/abd.webp": false, "../x": false, "": false} {
		got, err := r.Exists(ctx, rel)
		if err != nil || got != want {
			t.Errorf("Exists(%q) = %v, %v; ждали %v", rel, got, err, want)
		}
	}
}

func TestMove(t *testing.T) {
	r := New(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	write(t, r, "tmp/upload")
	if err := r.Move("tmp/upload", "posts/ab/abc-orig.jpg"); err != nil {
		t.Fatal(err)
	}
	if exists(r, "tmp/upload") || !exists(r, "posts/ab/abc-orig.jpg") {
		t.Error("файл не перенесён")
	}
	if err := r.Move("tmp/../x", "posts/x"); err == nil {
		t.Error("путь с .. принят")
	}
}
