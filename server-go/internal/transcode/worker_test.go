package transcode

import (
	"context"
	"os"
	"strings"
	"testing"

	"anidale/internal/platform/filehash"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
	"anidale/internal/video"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

type fixture struct {
	d      testsvc.Deps
	w      *Worker
	fake   *testsvc.FakeMedia
	videos *video.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	client, fake := testsvc.Media(t, d.Files)
	videos := video.NewService(testenv.DB(t), d.Users, d.Access, d.Limiter, d.Files)
	videos.SetUploads(true)
	videos.SetHashes(filehash.New(testenv.DB(t), d.Files, testenv.Log()))
	w := New(testenv.DB(t), client, d.Files, testenv.Log())
	videos.SetTranscoder(w)
	return fixture{d: d, w: w, fake: fake, videos: videos}
}

func (f fixture) exists(t *testing.T, rel string) bool {
	t.Helper()
	ok, err := f.d.Files.Exists(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

type row struct{ file, av1, hls, state string }

func (f fixture) video(t *testing.T, id int) row {
	t.Helper()
	var r row
	if err := testenv.DB(t).QueryRow(context.Background(),
		`SELECT file, "fileAv1", hls, transcode FROM "Video" WHERE id = $1`, id).Scan(&r.file, &r.av1, &r.hls, &r.state); err != nil {
		t.Fatal(err)
	}
	return r
}

func mp4(body string) *strings.Reader { return strings.NewReader("\x00\x00\x00\x18ftypisom" + body) }

// Сжатое видео заменяет исходник, а хеш переезжает на сжатый файл: повторная загрузка его находит.
func TestVideoIsTranscodedAndHashMoves(t *testing.T) {
	f := newFixture(t)
	u := testenv.NewUser(t)
	ctx := testenv.Ctx(t, u)
	trip := testenv.Unique("отпуск")
	v, err := f.videos.Create(ctx, mp4(trip), "trip.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := v.File
	f.w.drain(context.Background())

	got := f.video(t, v.ID)
	if got.state != "done" || got.file == source || !strings.HasSuffix(got.file, ".compat.mp4") || got.av1 == "" || got.hls == "" {
		t.Fatalf("после сжатия: %+v", got)
	}
	if f.exists(t, source) || !f.exists(t, got.file) || !f.exists(t, got.av1) {
		t.Errorf("файлы: исходник остался=%v, сжатый есть=%v", f.exists(t, source), f.exists(t, got.file))
	}

	again, err := f.videos.Create(testenv.Ctx(t, testenv.NewUser(t)), mp4(trip), "trip.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again.File != got.file || again.FileAv1 != got.av1 || again.Hls != got.hls {
		t.Errorf("повторная загрузка не нашла сжатый файл: %+v", again)
	}
	before := f.fake.Transcodes.Load()
	f.w.drain(context.Background())
	if f.fake.Transcodes.Load() != before {
		t.Error("готовое видео сжато ещё раз")
	}
}

func TestBrokenVideoFails(t *testing.T) {
	f := newFixture(t)
	v, err := f.videos.Create(testenv.Ctx(t, testenv.NewUser(t)), mp4(testsvc.BrokenVideo), "bad.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.w.drain(context.Background())
	got := f.video(t, v.ID)
	if got.state != "failed" || got.file != v.File {
		t.Errorf("испорченное видео: %+v", got)
	}
	if !f.exists(t, v.File) {
		t.Error("исходник испорченного видео удалён: смотреть нечего")
	}
}

// Без нарезки оригинал остаётся как есть и считается готовым.
func TestPassthrough(t *testing.T) {
	f := newFixture(t)
	f.w.SetPassthrough(true)
	v, err := f.videos.Create(testenv.Ctx(t, testenv.NewUser(t)), mp4(testenv.Unique("как есть")), "raw.mp4", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.w.drain(context.Background())
	got := f.video(t, v.ID)
	if got.state != "done" || got.file != v.File || f.fake.Transcodes.Load() != 0 {
		t.Errorf("без нарезки: %+v, сжатий %d", got, f.fake.Transcodes.Load())
	}
}

// Nudge не блокирует, сколько бы раз ни звали: в очереди один сигнал.
func TestNudge(t *testing.T) {
	w := &Worker{nudge: make(chan struct{}, 1)}
	for range 5 {
		w.Nudge()
	}
	if len(w.nudge) != 1 {
		t.Errorf("сигналов: %d", len(w.nudge))
	}
}
