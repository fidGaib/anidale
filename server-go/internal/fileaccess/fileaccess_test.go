package fileaccess

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"anidale/internal/message"
	"anidale/internal/photo"
	"anidale/internal/platform/seal"
	"anidale/internal/post"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

type fixture struct {
	d      testsvc.Deps
	access *Service
	posts  *post.Service
	photos *photo.Service
	msgs   *message.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	images, _ := testsvc.Media(t, d.Files)
	posts := post.NewService(testenv.DB(t), d.Users, d.Access, d.Notify, d.Limiter, d.Files, post.Attachments{Images: images}, testenv.Log())
	posts.SetRealtime(d.Hub)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{d: d, posts: posts,
		access: NewService(testenv.DB(t), d.Users, d.Access, posts),
		photos: photo.NewService(testenv.DB(t), d.Users, d.Access, d.Files, images, d.Limiter),
		msgs:   message.NewService(testenv.DB(t), d.Users, d.Hub, d.Limiter, d.Files, images, keys, testenv.Log())}
}

// allowed — решение без кэша (кэш проверяется отдельно).
func (f fixture) allowed(t *testing.T, rel string, viewer int) bool {
	t.Helper()
	ok, err := f.access.decide(context.Background(), rel, viewer)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return ok
}

func TestPublicAndUnknownDirs(t *testing.T) {
	f := newFixture(t)
	for rel, want := range map[string]bool{
		"avatars/ab/abc.webp":              true,
		"communities/ab/abc.webp":          true,
		"anime/posters/ab/abc.webp":        true,
		"anime/incoming/upload.mp4":        false, // ещё не привязано к серии
		"anime/videos/1/1.mp4":             false, // просмотр серий выключен
		"anime/hls/1/1/master.m3u8":        false,
		"tmp/upload":                       false,
		"secret/whatever":                  false,
		"posts/ab/нет-такой-картинки.webp": false,
	} {
		if got := f.allowed(t, rel, 0); got != want {
			t.Errorf("%s: %v, ждали %v", rel, got, want)
		}
	}
	f.access.SetAnimeVideo(true)
	if !f.allowed(t, "anime/videos/1/1.mp4", 0) {
		t.Error("видео серии закрыто при включённом просмотре")
	}
	if f.allowed(t, "anime/incoming/upload.mp4", 0) {
		t.Error("незаконченная загрузка открыта")
	}
}

func TestPostImageFollowsPost(t *testing.T) {
	f := newFixture(t)
	author, other := testenv.NewUser(t), testenv.NewUser(t)
	actx := testenv.Ctx(t, author)
	p, err := f.posts.Create(actx, post.CreateInput{Images: []post.Upload{{File: testsvc.Image(testenv.Unique("мем"))}}})
	if err != nil {
		t.Fatal(err)
	}
	rel := p.Images[0].Medium + "-480.webp"
	if !f.allowed(t, rel, 0) || !f.allowed(t, rel, other.ID) {
		t.Fatal("картинка открытой записи закрыта")
	}
	// Запись в архиве — картинку видит только автор
	if _, err := f.posts.Archive(actx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if f.allowed(t, rel, other.ID) || f.allowed(t, rel, 0) {
		t.Error("картинка архивной записи видна посторонним")
	}
	if !f.allowed(t, rel, author.ID) {
		t.Error("автор не видит картинку своей архивной записи")
	}
}

func TestMessageFilesOnlyForParticipants(t *testing.T) {
	f := newFixture(t)
	a, b, c := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	m, err := f.msgs.Send(testenv.Ctx(t, a), b.ID, nil,
		[]message.File{{Reader: strings.NewReader("секретный документ"), Name: "doc.txt", Size: 18}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rel := m.Attachments[0].File
	for viewer, want := range map[int]bool{a.ID: true, b.ID: true, c.ID: false, 0: false} {
		if got := f.allowed(t, rel, viewer); got != want {
			t.Errorf("пользователь %d: %v, ждали %v", viewer, got, want)
		}
	}
}

func TestClosedCommunityPhoto(t *testing.T) {
	f := newFixture(t)
	owner, member, outsider := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	communities := f.d.Communities(t)
	closed := true
	c, err := communities.Create(testenv.Ctx(t, owner), "Закрытый клуб", nil, nil, &closed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(testenv.Ctx(t, member), c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := communities.ResolveRequest(testenv.Ctx(t, owner), c.ID, member.ID, true); err != nil {
		t.Fatal(err)
	}
	ph, err := f.photos.Create(testenv.Ctx(t, owner), testsvc.Image(testenv.Unique("для своих")), "", &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	rel := ph.Medium + ".webp"
	for viewer, want := range map[int]bool{owner.ID: true, member.ID: true, outsider.ID: false, 0: false} {
		if got := f.allowed(t, rel, viewer); got != want {
			t.Errorf("пользователь %d: %v, ждали %v", viewer, got, want)
		}
	}
	// Фото профиля открыто всем
	own, err := f.photos.Create(testenv.Ctx(t, outsider), testsvc.Image(testenv.Unique("моё")), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.allowed(t, own.Medium+".webp", 0) {
		t.Error("фото профиля закрыто")
	}
}

func TestHandlers(t *testing.T) {
	f := newFixture(t)
	if err := os.MkdirAll(filepath.Dir(f.d.Files.Full("avatars/ab/a.webp")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.d.Files.Full("avatars/ab/a.webp"), []byte("аватар"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Проверка для nginx (auth_request): только с локального адреса
	auth := f.access.AuthHandler()
	check := func(remote, uri string) int {
		r := httptest.NewRequest(http.MethodGet, "/auth", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Original-URI", uri)
		rec := httptest.NewRecorder()
		auth.ServeHTTP(rec, r)
		return rec.Code
	}
	for _, c := range []struct {
		remote, uri string
		want        int
	}{
		{"127.0.0.1:5000", "/storage/avatars/ab/a.webp", http.StatusNoContent},
		{"10.0.0.7:5000", "/storage/avatars/ab/a.webp", http.StatusForbidden},
		{"127.0.0.1:5000", "/storage/messages/files/x", http.StatusForbidden},
		{"127.0.0.1:5000", "/storage/../.env", http.StatusForbidden},
		{"127.0.0.1:5000", "/other/avatars/ab/a.webp", http.StatusForbidden},
	} {
		if got := check(c.remote, c.uri); got != c.want {
			t.Errorf("auth %s %s: %d, ждали %d", c.remote, c.uri, got, c.want)
		}
	}

	// Раздача файлов: открытый файл отдаётся, закрытый и выход за хранилище — 404
	files := f.access.FileHandler(f.d.Files)
	get := func(p string) (int, string) {
		rec := httptest.NewRecorder()
		files.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		body, _ := io.ReadAll(rec.Body)
		return rec.Code, string(body)
	}
	if code, body := get("/storage/avatars/ab/a.webp"); code != http.StatusOK || body != "аватар" {
		t.Errorf("аватар: %d %q", code, body)
	}
	for _, p := range []string{"/storage/messages/files/x", "/storage/%2e%2e/%2e%2e/go.mod", "/storage/avatars/ab", "/storage/avatars/ab/нет.webp"} {
		if code, _ := get(p); code != http.StatusNotFound {
			t.Errorf("%s: %d, ждали 404", p, code)
		}
	}
}

// Решение кэшируется ненадолго, но отказ по сообщениям не кэшируется: файл может появиться через миг.
func TestDecisionCache(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if !f.access.Allowed(ctx, "avatars/ab/x.webp", 0) {
		t.Fatal("аватар закрыт")
	}
	if _, ok := f.access.decisions["0:avatars/ab/x.webp"]; !ok {
		t.Error("решение не закэшировано")
	}
	f.access.Allowed(ctx, "messages/files/нет", 5)
	if _, ok := f.access.decisions["5:messages/files/нет"]; ok {
		t.Error("отказ по сообщению закэширован")
	}
}

// Одинаковая картинка — один файл на несколько записей: он открыт, если открыта хоть одна из них.
// Раньше решала первая попавшаяся запись, и картинка открытой записи могла закрыться из-за архивной.
func TestSharedFileVisibleThroughAnyOwner(t *testing.T) {
	f := newFixture(t)
	author, other := testenv.NewUser(t), testenv.NewUser(t)
	actx := testenv.Ctx(t, author)
	same := testenv.Unique("общая картинка")

	hidden, err := f.posts.Create(actx, post.CreateInput{Images: []post.Upload{{File: testsvc.Image(same)}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.posts.Archive(actx, hidden.ID, true); err != nil {
		t.Fatal(err)
	}
	rel := hidden.Images[0].Medium + ".webp"
	if f.allowed(t, rel, other.ID) {
		t.Fatal("картинка только архивной записи видна посторонним")
	}
	shown, err := f.posts.Create(actx, post.CreateInput{Images: []post.Upload{{File: testsvc.Image(same)}}})
	if err != nil {
		t.Fatal(err)
	}
	if shown.Images[0].Medium != hidden.Images[0].Medium {
		t.Fatal("одинаковые картинки в разных файлах")
	}
	if !f.allowed(t, rel, other.ID) || !f.allowed(t, rel, 0) {
		t.Error("картинка открытой записи закрыта из-за такой же в архиве")
	}

	// Фото: закрытое сообщество и открытый профиль с той же картинкой
	closed := true
	c, err := f.d.Communities(t).Create(actx, testenv.Unique("Закрытое"), nil, nil, &closed)
	if err != nil {
		t.Fatal(err)
	}
	photo := testenv.Unique("общее фото")
	inClosed, err := f.photos.Create(actx, testsvc.Image(photo), "", &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if f.allowed(t, inClosed.Medium+".webp", other.ID) {
		t.Fatal("фото закрытого сообщества видно постороннему")
	}
	if _, err := f.photos.Create(testenv.Ctx(t, other), testsvc.Image(photo), "", nil); err != nil {
		t.Fatal(err)
	}
	if !f.allowed(t, inClosed.Medium+".webp", 0) {
		t.Error("фото открытого профиля закрыто из-за такого же в закрытом сообществе")
	}
}
