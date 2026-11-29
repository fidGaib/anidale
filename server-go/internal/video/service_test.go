package video

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/filehash"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

func msg(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Message
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// mp4 — «ролик»: заголовок ftyp и уникальное содержимое.
func mp4(body string) *strings.Reader { return strings.NewReader("\x00\x00\x00\x18ftypisom" + body) }

type nudger struct{ n atomic.Int32 }

func (n *nudger) Nudge() { n.n.Add(1) }

type fixture struct {
	d     testsvc.Deps
	s     *Service
	nudge *nudger
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	s := NewService(testenv.DB(t), d.Users, d.Access, d.Limiter, d.Files)
	s.SetUploads(true)
	s.SetHashes(filehash.New(testenv.DB(t), d.Files, testenv.Log()))
	n := &nudger{}
	s.SetTranscoder(n)
	return fixture{d: d, s: s, nudge: n}
}

func (f fixture) exists(t *testing.T, file string) bool {
	t.Helper()
	ok, err := f.d.Files.Exists(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestCreateListRemove(t *testing.T) {
	f := newFixture(t)
	me, other := testenv.NewUser(t), testenv.NewUser(t)
	ctx, octx := testenv.Ctx(t, me), testenv.Ctx(t, other)

	if _, err := f.s.Create(ctx, strings.NewReader("<html>не видео</html>"), "page.html", nil, nil); !strings.Contains(msg(err), "только видео") {
		t.Errorf("не видео: %v", err)
	}
	v, err := f.s.Create(ctx, mp4(testenv.Unique("ролик")), "Мой отпуск.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Title != "Мой отпуск" || v.Type != "video/mp4" || !f.exists(t, v.File) {
		t.Errorf("видео: %+v", v)
	}
	if f.nudge.n.Load() != 1 {
		t.Errorf("сжатие не запрошено: %d", f.nudge.n.Load())
	}
	named, err := f.s.Create(ctx, mp4("второй"), "x.mp4", ptr("  Своё название  "), nil)
	if err != nil || named.Title != "Своё название" {
		t.Errorf("своё название: %+v, %v", named, err)
	}

	if n, _ := f.s.Count(testenv.Guest(t), me.ID); n != 2 {
		t.Errorf("счёт: %d", n)
	}
	if list, _ := f.s.Profile(testenv.Guest(t), me.ID, nil, nil); len(list) != 2 {
		t.Errorf("видео профиля: %d", len(list))
	}

	if _, err := f.s.Save(ctx, v.ID, true); msg(err) != "Своё видео не нужно сохранять" {
		t.Errorf("сохранение своего: %v", err)
	}
	if _, err := f.s.Save(octx, v.ID, true); err != nil {
		t.Fatal(err)
	}
	if saved, _ := f.s.Saved(octx, nil, nil); len(saved) != 1 || saved[0].ID != v.ID || !saved[0].Saved {
		t.Errorf("сохранённые: %+v", saved)
	}

	if _, err := f.s.Remove(octx, v.ID); msg(err) != "Нет доступа" {
		t.Errorf("удаление чужого: %v", err)
	}
	if ok, err := f.s.Remove(ctx, v.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if f.exists(t, v.File) {
		t.Error("файл удалённого видео остался")
	}
	if _, err := f.s.Remove(ctx, v.ID); msg(err) != "Видео не найдено" {
		t.Errorf("повторное удаление: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

// Тот же ролик второй раз не сжимается: копия получает готовые mp4, AV1 и HLS первого.
func TestSameUploadReusesTranscoded(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	same := testenv.Unique("одинаковый")
	first, err := f.s.Create(testenv.Ctx(t, a), mp4(same), "a.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Как будто воркер уже сжал ролик
	if _, err := testenv.DB(t).Exec(context.Background(),
		`UPDATE "Video" SET "fileAv1" = 'videos/a.av1.mp4', hls = 'videos/hls/a', transcode = 'done' WHERE id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	nudges := f.nudge.n.Load()
	second, err := f.s.Create(testenv.Ctx(t, b), mp4(same), "b.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.File != first.File || second.FileAv1 != "videos/a.av1.mp4" || second.Hls != "videos/hls/a" {
		t.Errorf("копия: %+v", second)
	}
	if f.nudge.n.Load() != nudges {
		t.Error("повторная загрузка снова отправлена на сжатие")
	}
	// Удаление первого не трогает общий файл
	if _, err := f.s.Remove(testenv.Ctx(t, a), first.ID); err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, first.File) {
		t.Fatal("удалён файл, нужный копии")
	}
	if _, err := f.s.Remove(testenv.Ctx(t, b), second.ID); err != nil {
		t.Fatal(err)
	}
	if f.exists(t, first.File) {
		t.Error("файл пережил последнее видео")
	}
}

func TestCommunityAndUploadsOff(t *testing.T) {
	f := newFixture(t)
	owner, member := testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)
	c, err := f.d.Communities(t).Create(octx, "Кино", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Communities(t).Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(mctx, mp4("x"), "x.mp4", nil, &c.ID); msg(err) != "Добавлять видео в сообщество могут только администраторы" {
		t.Errorf("участник: %v", err)
	}
	v, err := f.s.Create(octx, mp4(testenv.Unique("трейлер")), "trailer.mp4", nil, &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Community(testenv.Guest(t), c.ID, nil, nil); len(list) != 1 || list[0].ID != v.ID {
		t.Errorf("видео сообщества: %+v", list)
	}

	f.s.SetUploads(false)
	if _, err := f.s.Create(octx, mp4("ещё"), "x.mp4", nil, nil); !errors.Is(err, ErrUploadsOff) {
		t.Errorf("загрузка при выключенном VIDEO_UPLOAD: %v", err)
	}
}

func TestTitleFromName(t *testing.T) {
	for name, want := range map[string]string{
		"Отпуск.mp4":                       "Отпуск",
		"  .mp4":                           "Видео",
		"":                                 "Видео",
		"архив.tar.mp4":                    "архив.tar",
		strings.Repeat("я", 200) + ".webm": strings.Repeat("я", 120),
	} {
		if got := TitleFromName(name); got != want {
			t.Errorf("%.20q → %.20q, ждали %.20q", name, got, want)
		}
	}
}
