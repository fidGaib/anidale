package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"anidale/internal/platform/seal"
)

func TestSealedOnDisk(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	keys, err := seal.New(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	r := New(t.TempDir(), slog.Default())
	r.UseSeal(keys, "messages/")

	plain := bytes.Repeat([]byte("секретный файл "), 20000)
	for _, rel := range []string{"messages/files/a", "posts/b.webp"} {
		if err := os.MkdirAll(filepath.Dir(r.Full(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.Full(rel), plain, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Publish(context.Background(), "messages/files/a", "posts/b.webp"); err != nil {
		t.Fatal(err)
	}
	onDisk, _ := os.ReadFile(r.Full("messages/files/a"))
	if !seal.IsSealed(onDisk) || bytes.Contains(onDisk, []byte("секрет")) {
		t.Fatal("вложение сообщения лежит на диске открытым")
	}
	if other, _ := os.ReadFile(r.Full("posts/b.webp")); !bytes.Equal(other, plain) {
		t.Fatal("файлы других папок шифроваться не должны")
	}
	// Повторный Publish не шифрует второй раз
	if err := r.Publish(context.Background(), "messages/files/a"); err != nil {
		t.Fatal(err)
	}
	c, err := r.Open(context.Background(), "messages/files/a")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Size != int64(len(plain)) {
		t.Fatalf("Size = %d, ждали %d", c.Size, len(plain))
	}
	got, _ := io.ReadAll(c)
	if !bytes.Equal(got, plain) {
		t.Fatal("расшифровка не совпала")
	}
	if !r.Sealed("messages/images/x-480.webp") || r.Sealed("avatars/x.webp") {
		t.Fatal("Sealed путает папки")
	}
}
