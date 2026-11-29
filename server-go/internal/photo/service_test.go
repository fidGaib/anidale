package photo_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"anidale/internal/photo"
	"anidale/internal/platform/apperr"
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

type fixture struct {
	d    testsvc.Deps
	s    *photo.Service
	fake *testsvc.FakeMedia
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	images, fake := testsvc.Media(t, d.Files)
	images.UseCache(testenv.DB(t))
	return fixture{d: d, s: photo.NewService(testenv.DB(t), d.Users, d.Access, d.Files, images, d.Limiter), fake: fake}
}

func (f fixture) exists(t *testing.T, stem string) bool {
	t.Helper()
	ok, err := f.d.Files.Exists(context.Background(), stem+".webp")
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestUploadListRemove(t *testing.T) {
	f := newFixture(t)
	me, other := testenv.NewUser(t), testenv.NewUser(t)
	ctx := testenv.Ctx(t, me)

	if _, err := f.s.Create(ctx, testsvc.Image("a"), "text/html", nil); msg(err) != "Можно загрузить только изображение" {
		t.Errorf("не картинка по типу: %v", err)
	}
	if _, err := f.s.Create(ctx, strings.NewReader("<svg>не картинка</svg>"), "", nil); msg(err) != "Файл не похож на картинку" {
		t.Errorf("не картинка по содержимому: %v", err)
	}
	if _, err := f.s.Create(testenv.Ctx(t, testenv.NewUser(t, testenv.Unverified())), testsvc.Image("a"), "", nil); err == nil {
		t.Error("загрузка без подтверждённой почты")
	}

	p, err := f.s.Create(ctx, testsvc.Image(testenv.Unique("кот")), "image/png", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.OwnerID != me.ID || p.Medium == "" || p.Small == "" || !f.exists(t, p.Medium) {
		t.Fatalf("фото: %+v", p)
	}
	if n, _ := f.s.Count(testenv.Guest(t), me.ID); n != 1 {
		t.Errorf("счёт: %d", n)
	}
	list, err := f.s.Profile(testenv.Guest(t), me.ID, nil, nil)
	if err != nil || len(list) != 1 || list[0].ID != p.ID {
		t.Errorf("альбом: %+v, %v", list, err)
	}

	// Сохранить чужое можно, своё — нет
	if _, err := f.s.Save(ctx, "ALBUM", p.ID, true); msg(err) != "Своё фото не нужно сохранять" {
		t.Errorf("сохранение своего: %v", err)
	}
	octx := testenv.Ctx(t, other)
	if _, err := f.s.Save(octx, "ALBUM", p.ID, true); err != nil {
		t.Fatal(err)
	}
	if saved, _ := f.s.Saved(octx, nil, nil); len(saved) != 1 || saved[0].ID != p.ID || saved[0].SavedAt == nil {
		t.Errorf("сохранённые: %+v", saved)
	}
	if _, err := f.s.Save(octx, "НЕЧТО", p.ID, true); msg(err) != "Неизвестный источник фотографии" {
		t.Errorf("источник: %v", err)
	}

	if _, err := f.s.Remove(octx, p.ID); msg(err) != "Нет доступа" {
		t.Errorf("удаление чужого: %v", err)
	}
	if ok, err := f.s.Remove(ctx, p.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if f.exists(t, p.Medium) || f.exists(t, p.Small) {
		t.Error("файлы удалённого фото остались")
	}
	if _, err := f.s.Remove(ctx, p.ID); msg(err) != "Фотография не найдена" {
		t.Errorf("повторное удаление: %v", err)
	}
}

// Одинаковая картинка второй раз не сжимается, а файл общий: удаление одного фото его не трогает.
func TestSameImageIsCachedAndShared(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)

	same := testenv.Unique("одна и та же")
	first, err := f.s.Create(actx, testsvc.Image(same), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.s.Create(bctx, testsvc.Image(same), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := f.fake.Images.Load(); n != 1 {
		t.Errorf("media сжимал %d раз, ждали 1 (кэш по хешу)", n)
	}
	if first.Medium != second.Medium {
		t.Fatalf("одинаковые картинки в разных файлах: %s и %s", first.Medium, second.Medium)
	}
	if _, err := f.s.Remove(actx, first.ID); err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, second.Medium) {
		t.Fatal("удалён файл, который нужен другому фото")
	}
	if _, err := f.s.Remove(bctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if f.exists(t, second.Medium) {
		t.Error("файл пережил последнее фото")
	}
	// Кэш не отдаёт удалённый файл: картинка сжимается заново
	third, err := f.s.Create(actx, testsvc.Image(same), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.exists(t, third.Medium) {
		t.Error("кэш вернул удалённый файл")
	}
	if n := f.fake.Images.Load(); n != 2 {
		t.Errorf("после удаления media сжимал %d раз, ждали 2", n)
	}
}

func TestCommunityAlbum(t *testing.T) {
	f := newFixture(t)
	owner, member := testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)
	c, err := f.d.Communities(t).Create(octx, "Фотоклуб", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Communities(t).Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(mctx, testsvc.Image("от участника"), "", &c.ID); msg(err) != "Добавлять фото в сообщество могут только администраторы" {
		t.Errorf("участник: %v", err)
	}
	p, err := f.s.Create(octx, testsvc.Image(testenv.Unique("обложка")), "", &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Community(testenv.Guest(t), c.ID, nil, nil); len(list) != 1 || list[0].ID != p.ID {
		t.Errorf("альбом сообщества: %+v", list)
	}
	if list, _ := f.s.Profile(testenv.Guest(t), owner.ID, nil, nil); len(list) != 0 {
		t.Errorf("фото сообщества в профиле: %+v", list)
	}
}
