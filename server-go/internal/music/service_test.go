package music_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"anidale/internal/content"
	"anidale/internal/music"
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

func ptr[T any](v T) *T { return &v }

// mp3 — «трек»: заголовок ID3 и уникальное содержимое.
func mp3(body string) *strings.Reader {
	return strings.NewReader("ID3\x04\x00\x00\x00\x00\x00\x00" + body)
}

type fixture struct {
	d testsvc.Deps
	s *music.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	s := music.NewService(testenv.DB(t), d.Redis, d.Users, d.Access, d.Notify, d.Files, testenv.Log())
	s.SetRealtime(d.Hub)
	s.SetHashes(filehash.New(testenv.DB(t), d.Files, testenv.Log()))
	return fixture{d: d, s: s}
}

func (f fixture) exists(t *testing.T, file string) bool {
	t.Helper()
	ok, err := f.d.Files.Exists(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func titles(list []content.Music) []string {
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = m.Title
	}
	return out
}

func TestCreateValidation(t *testing.T) {
	f := newFixture(t)
	ctx := testenv.Ctx(t, testenv.NewUser(t))
	if _, err := f.s.Create(ctx, "  ", nil, mp3("a"), nil); msg(err) != "Укажите название трека" {
		t.Errorf("без названия: %v", err)
	}
	if _, err := f.s.Create(ctx, "Не музыка", nil, strings.NewReader("<html>это не аудио</html>"), nil); !strings.Contains(msg(err), "только аудио") {
		t.Errorf("не аудио: %v", err)
	}
	if _, err := f.s.Create(testenv.Ctx(t, testenv.NewUser(t, testenv.Unverified())), "x", nil, mp3("a"), nil); err == nil {
		t.Error("загрузка без подтверждённой почты")
	}
	m, err := f.s.Create(ctx, "  Песня  ", nil, mp3(testenv.Unique("песня")), nil)
	if err != nil || m.Title != "Песня" || m.Artist == "" {
		t.Fatalf("трек: %+v, %v", m, err)
	}
}

// Одинаковые загрузки ссылаются на один файл; он удаляется вместе с последним треком.
func TestSameUploadSharesFile(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)

	same := testenv.Unique("одинаковый трек")
	first, err := f.s.Create(actx, "Один", ptr("Исполнитель"), mp3(same), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.s.Create(bctx, "Тот же", nil, mp3(same), nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.s.Create(bctx, "Другой", nil, mp3(testenv.Unique("другой")), nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.File != second.File {
		t.Errorf("одинаковые загрузки в разных файлах: %s и %s", first.File, second.File)
	}
	if other.File == first.File {
		t.Error("разные загрузки в одном файле")
	}

	// Первый трек удалён — файл нужен второму
	if _, err := f.s.Remove(actx, first.ID); err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, first.File) {
		t.Fatal("общий файл удалён, хотя на него ссылается другой трек")
	}
	// Последний — файл и хеш уходят; новая загрузка того же трека — новый файл
	if _, err := f.s.Remove(bctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if f.exists(t, first.File) {
		t.Error("файл пережил последний трек")
	}
	again, err := f.s.Create(actx, "Снова", nil, mp3(same), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, again.File) {
		t.Error("повторная загрузка сослалась на удалённый файл")
	}
}

func TestListsAddRemove(t *testing.T) {
	f := newFixture(t)
	owner, fan, stranger := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, fctx := testenv.Ctx(t, owner), testenv.Ctx(t, fan)
	hit := testenv.Unique("Хит сезона")
	song, err := f.s.Create(octx, hit, ptr("Группа"), mp3(hit), nil)
	if err != nil {
		t.Fatal(err)
	}

	if list, _ := f.s.User(testenv.Guest(t), owner.ID, 10, 0); len(list) != 1 || list[0].ID != song.ID {
		t.Errorf("треки владельца: %v", titles(list))
	}
	if list, _ := f.s.Search(testenv.Guest(t), 10, 0, hit); len(list) != 1 {
		t.Errorf("поиск: %v", titles(list))
	}
	if n, _ := f.s.Count(testenv.Guest(t), hit); n != 1 {
		t.Errorf("счёт: %d", n)
	}

	// Добавить к себе: копия на тот же файл, владельцу уведомление; второй раз нельзя
	if _, err := f.s.Add(octx, song.ID); msg(err) != "Этот трек уже в вашем профиле" {
		t.Errorf("добавление своего: %v", err)
	}
	copied, err := f.s.Add(fctx, song.ID)
	if err != nil || copied.File != song.File {
		t.Fatalf("добавление: %+v, %v", copied, err)
	}
	if _, err := f.s.Add(fctx, song.ID); msg(err) != "Этот трек уже в вашем профиле" {
		t.Errorf("повторное добавление: %v", err)
	}
	if list, _ := f.d.Notify.List(octx, 10, nil); len(list) != 1 || list[0].Type != "track" {
		t.Errorf("уведомления владельца: %+v", list)
	}
	// Кэш списков сбрасывается: новый трек сразу виден
	if list, _ := f.s.User(testenv.Guest(t), fan.ID, 10, 0); len(list) != 1 {
		t.Errorf("треки фаната: %v", titles(list))
	}
	if files, _ := f.s.MyFiles(fctx); len(files) != 1 || files[0] != song.File {
		t.Errorf("мои файлы: %v", files)
	}

	if _, err := f.s.Remove(testenv.Ctx(t, stranger), song.ID); msg(err) != "Нет доступа" {
		t.Errorf("удаление чужого: %v", err)
	}
	if _, err := f.s.RemoveMine(fctx, "music/нет-такого"); msg(err) != "Трека нет в вашем профиле" {
		t.Errorf("удаление несуществующего: %v", err)
	}
	if ok, err := f.s.RemoveMine(fctx, song.File); !ok || err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, song.File) {
		t.Error("файл удалён, хотя трек остался у владельца")
	}
	if _, err := f.s.Add(fctx, -1); msg(err) != "Трек не найден" {
		t.Errorf("несуществующий трек: %v", err)
	}
}

func TestCommunityTracks(t *testing.T) {
	f := newFixture(t)
	owner, member := testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)
	communities := f.d.Communities(t)
	c, err := communities.Create(octx, "Музыкальное", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.s.Create(mctx, "От участника", nil, mp3("участник"), &c.ID); !strings.Contains(msg(err), "только администраторы") {
		t.Errorf("участник загрузил в сообщество: %v", err)
	}
	track, err := f.s.Create(octx, "Гимн", nil, mp3(testenv.Unique("гимн")), &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Community(testenv.Guest(t), c.ID, 10, 0); len(list) != 1 {
		t.Errorf("треки сообщества: %v", titles(list))
	}
	if list, _ := f.s.User(testenv.Guest(t), owner.ID, 10, 0); len(list) != 0 {
		t.Errorf("трек сообщества в профиле: %v", titles(list))
	}
	if err := f.s.RemoveCommunityTracks(octx, c.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Community(testenv.Guest(t), c.ID, 10, 0); len(list) != 0 {
		t.Errorf("после удаления: %v", titles(list))
	}
	if f.exists(t, track.File) {
		t.Error("файл трека сообщества остался")
	}
}

func TestDetectAudio(t *testing.T) {
	cases := map[string]string{
		"ID3\x04\x00\x00\x00\x00\x00\x00\x00\x00":          "mp3",
		"OggS\x00\x02\x00\x00\x00\x00\x00\x00":             "ogg",
		"fLaC\x00\x00\x00\x22\x00\x00\x00\x00":             "flac",
		"RIFF\x24\x00\x00\x00WAVEfmt ":                     "wav",
		"\x00\x00\x00\x20ftypM4A \x00\x00":                 "m4a",
		"\x1a\x45\xdf\xa3\x00\x00\x00\x00\x00\x00\x00\x00": "weba",
		"\xff\xf1\x50\x80\x00\x00\x00\x00\x00\x00\x00\x00": "aac",
		"\xff\xfb\x90\x00\x00\x00\x00\x00\x00\x00\x00\x00": "mp3",
	}
	for head, want := range cases {
		if f, ok := music.DetectAudio([]byte(head)); !ok || f.Ext != want {
			t.Errorf("%q: %v %v, ждали %s", head[:4], f.Ext, ok, want)
		}
	}
	for _, bad := range []string{"", "ID3", "<!doctype html>", "\x89PNG\r\n\x1a\n\x00\x00\x00\x0d"} {
		if _, ok := music.DetectAudio([]byte(bad)); ok {
			t.Errorf("%q принят за аудио", bad)
		}
	}
}
