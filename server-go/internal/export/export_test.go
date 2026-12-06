package export

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"anidale/internal/message"
	"anidale/internal/platform/seal"
	"anidale/internal/platform/storage"
	"anidale/internal/realtime"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

func TestWriteArchive(t *testing.T) {
	d := testsvc.New(t)
	db := testenv.DB(t)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	hub := realtime.NewHub(d.Redis, testenv.Log())
	msgs := message.NewService(db, d.Users, hub, d.Limiter, storage.New(t.TempDir(), testenv.Log()), nil, keys, testenv.Log())
	s := New(db, d.Users, msgs, d.Limiter, testenv.Log())

	a, b := testenv.NewUser(t), testenv.NewUser(t)
	text := "секретное письмо"
	if _, err := msgs.Send(testenv.Ctx(t, a), b.ID, &text, nil, nil); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := s.Write(context.Background(), &buf, a.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(data)
		if f.Name != "README.txt" && !json.Valid(data) {
			t.Errorf("%s — не JSON: %.200s", f.Name, data)
		}
	}
	for _, sec := range sections {
		if _, ok := files[sec.file]; !ok {
			t.Errorf("нет файла %s", sec.file)
		}
	}
	if !strings.Contains(files["messages.json"], text) {
		t.Errorf("сообщение не расшифровано в messages.json: %s", files["messages.json"])
	}
	var profile map[string]any
	if err := json.Unmarshal([]byte(files["profile.json"]), &profile); err != nil {
		t.Fatal(err)
	}
	if int(profile["id"].(float64)) != a.ID {
		t.Errorf("profile.json не того пользователя: %v", profile["id"])
	}
	if _, leaked := profile["pass"]; leaked {
		t.Error("хеш пароля попал в выгрузку")
	}
	if strings.Contains(files["sessions.json"], "refreshToken") {
		t.Error("токен сессии попал в выгрузку")
	}
}
