package anime_test

import (
	"context"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"anidale/internal/anime"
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

func ptr[T any](v T) *T { return &v }

// mp4 — «серия»: заголовок ftyp и уникальное содержимое.
func mp4(body string) *strings.Reader { return strings.NewReader("\x00\x00\x00\x18ftypisom" + body) }

type fixture struct {
	d     testsvc.Deps
	s     *anime.Service
	admin testenv.User
	actx  context.Context
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	images, _ := testsvc.Media(t, d.Files)
	s := anime.NewService(testenv.DB(t), d.Redis, d.Users, d.Files.Full(""), images, testenv.Log())
	s.SetFiles(d.Files)
	s.SetImages(images)
	s.SetRealtime(d.Hub)
	s.SetNotifier(d.Notify)
	s.SetPlayback(true)
	admin := testenv.NewUser(t, testenv.Admin())
	return fixture{d: d, s: s, admin: admin, actx: testenv.Ctx(t, admin)}
}

func (f fixture) release(t *testing.T, title string, genres ...string) *anime.Release {
	t.Helper()
	r, err := f.s.SaveRelease(f.actx, anime.ReleaseInput{Title: title, Year: 2024, Season: "Осень", Type: "ТВ",
		AgeRating: "16+", Status: "ongoing", IsPublished: ptr(true), Genres: genres, Poster: testsvc.Image("постер " + title)})
	if err != nil {
		t.Fatalf("релиз %q: %v", title, err)
	}
	return r
}

func (f fixture) episode(t *testing.T, releaseID, number int) *anime.Episode {
	t.Helper()
	e, err := f.s.SaveEpisode(f.actx, anime.EpisodeInput{ReleaseID: releaseID, Number: number, Duration: ptr("24:00"),
		Video: mp4("серия"), VideoName: "ep.mp4"})
	if err != nil {
		t.Fatalf("серия %d: %v", number, err)
	}
	return e
}

func TestReleaseAdmin(t *testing.T) {
	f := newFixture(t)
	user := testenv.Ctx(t, testenv.NewUser(t))

	if _, err := f.s.SaveRelease(user, anime.ReleaseInput{Title: "x"}); msg(err) != "Нет доступа" {
		t.Errorf("не админ: %v", err)
	}
	if _, err := f.s.SaveRelease(f.actx, anime.ReleaseInput{Title: " ", Year: 2024}); msg(err) != "Укажите название релиза" {
		t.Errorf("без названия: %v", err)
	}
	if _, err := f.s.SaveRelease(f.actx, anime.ReleaseInput{Title: "x", Year: 1800}); msg(err) != "Год должен быть от 1900 до 2100" {
		t.Errorf("год: %v", err)
	}
	if _, err := f.s.SaveRelease(f.actx, anime.ReleaseInput{Title: "x", Year: 2024, Season: "Осень", Type: "ТВ", AgeRating: "16+",
		Status: "ongoing"}); msg(err) != "Загрузите постер" {
		t.Errorf("без постера: %v", err)
	}

	title := testenv.Unique("Магическая битва")
	r := f.release(t, title, "Экшен", "Фэнтези")
	if r.Poster == "" || len(r.Genres) != 2 {
		t.Fatalf("релиз: %+v", r)
	}
	got, err := f.s.Release(testenv.Guest(t), r.ID)
	if err != nil || got == nil || got.Title != title {
		t.Fatalf("страница релиза: %+v, %v", got, err)
	}

	// Скрытый релиз не виден на сайте, но остаётся в админке
	if _, err := f.s.SaveRelease(f.actx, anime.ReleaseInput{ID: &r.ID, Title: title, Year: 2024, Season: "Осень",
		Type: "ТВ", AgeRating: "16+", Status: "completed", IsPublished: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Release(testenv.Guest(t), r.ID); got != nil {
		t.Error("скрытый релиз виден")
	}
	if list, _ := f.s.AdminReleases(f.actx, ptr(title), nil, nil); len(list) != 1 {
		t.Errorf("админка: %d", len(list))
	}

	// Каталог, фильтры, жанры
	school := testenv.Unique("Повседневность в школе")
	f.release(t, school, "Повседневность")
	page, err := f.s.Catalog(testenv.Guest(t), anime.CatalogFilter{Search: ptr(school)}, nil, nil, nil)
	if err != nil || page.Total != 1 || page.Items[0].Title != school {
		t.Errorf("каталог: %+v, %v", page, err)
	}
	filters, err := f.s.Filters(testenv.Guest(t))
	if err != nil || !slices.Contains(filters.Years, 2024) {
		t.Errorf("фильтры: %+v, %v", filters, err)
	}
	genres, err := f.s.AdminGenres(f.actx)
	if err != nil || len(genres) < 3 {
		t.Errorf("жанры: %+v, %v", genres, err)
	}

	if _, err := f.s.DeleteRelease(user, r.ID); msg(err) != "Нет доступа" {
		t.Errorf("удаление не админом: %v", err)
	}
	if ok, err := f.s.DeleteRelease(f.actx, r.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.AdminReleases(f.actx, ptr(title), nil, nil); len(list) != 0 {
		t.Errorf("после удаления: %d", len(list))
	}
}

func TestEpisodesAndPlayback(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Фрирен")

	if _, err := f.s.SaveEpisode(f.actx, anime.EpisodeInput{ReleaseID: r.ID, Number: 0}); msg(err) != "Номер серии должен быть от 1" {
		t.Errorf("номер: %v", err)
	}
	if _, err := f.s.SaveEpisode(f.actx, anime.EpisodeInput{ReleaseID: r.ID, Number: 1, Duration: ptr("24 минуты")}); msg(err) != "Длительность укажите как «24:00»" {
		t.Errorf("длительность: %v", err)
	}
	if _, err := f.s.SaveEpisode(f.actx, anime.EpisodeInput{ReleaseID: r.ID, Number: 1}); msg(err) != "Загрузите видео серии" {
		t.Errorf("без видео: %v", err)
	}
	if _, err := f.s.SaveEpisode(f.actx, anime.EpisodeInput{ReleaseID: -1, Number: 1}); msg(err) != "Релиз не найден" {
		t.Errorf("чужой релиз: %v", err)
	}
	e1 := f.episode(t, r.ID, 1)
	f.episode(t, r.ID, 2)
	if e1.Video == "" || e1.Duration != "24:00" {
		t.Errorf("серия: %+v", e1)
	}
	if _, err := f.s.SaveEpisode(f.actx, anime.EpisodeInput{ReleaseID: r.ID, Number: 1, Video: mp4("x"), VideoName: "x.mp4"}); msg(err) != "Серия с таким номером уже есть" {
		t.Errorf("повтор номера: %v", err)
	}

	got, _ := f.s.Release(testenv.Guest(t), r.ID)
	if len(got.Episodes) != 2 || got.Episodes[0].Video == "" {
		t.Fatalf("серии на странице: %+v", got.Episodes)
	}
	if eps, _ := f.s.AdminEpisodes(f.actx, r.ID); len(eps) != 2 {
		t.Errorf("серии в админке: %d", len(eps))
	}

	// Без ANIME_PLAYBACK видео серий не отдаются, прогресс не пишется
	f.s.SetPlayback(false)
	if ok, err := f.d.Redis.FlushAll(context.Background()).Result(); err != nil || ok != "OK" {
		t.Fatal(err)
	}
	got, _ = f.s.Release(testenv.Guest(t), r.ID)
	if got.Episodes[0].Video != "" || got.Episodes[0].HLS != "" {
		t.Error("при выключенном просмотре отдан файл серии")
	}
	ctx := testenv.Ctx(t, testenv.NewUser(t))
	if _, err := f.s.SaveProgress(ctx, anime.ProgressInput{ReleaseID: r.ID, EpisodeID: e1.ID, Position: 10, Duration: 1440}); !errors.Is(err, anime.ErrPlaybackOff) {
		t.Errorf("прогресс при выключенном просмотре: %v", err)
	}
	f.s.SetPlayback(true)

	if ok, err := f.s.DeleteEpisode(f.actx, e1.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if eps, _ := f.s.AdminEpisodes(f.actx, r.ID); len(eps) != 1 {
		t.Errorf("после удаления серии: %d", len(eps))
	}
}

func TestWatchProgress(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Ван-Пис")
	e1, e2 := f.episode(t, r.ID, 1), f.episode(t, r.ID, 2)
	ctx := testenv.Ctx(t, testenv.NewUser(t))

	for _, pos := range []float64{-1, math.NaN(), math.Inf(1)} {
		if _, err := f.s.SaveProgress(ctx, anime.ProgressInput{ReleaseID: r.ID, EpisodeID: e1.ID, Position: pos, Duration: 1440}); err == nil {
			t.Errorf("позиция %v принята", pos)
		}
	}
	p, err := f.s.SaveProgress(ctx, anime.ProgressInput{ReleaseID: r.ID, EpisodeID: e1.ID, Position: 125, Duration: 1440})
	if err != nil || p.Position != 125 || p.Completed {
		t.Fatalf("прогресс: %+v, %v", p, err)
	}
	if got, _ := f.s.WatchProgress(ctx, r.ID); got == nil || got.Episode.ID != e1.ID || got.Position != 125 {
		t.Errorf("сохранённое место: %+v", got)
	}
	// Досмотрено почти до конца — серия просмотрена
	p, err = f.s.SaveProgress(ctx, anime.ProgressInput{ReleaseID: r.ID, EpisodeID: e2.ID, Position: 1435, Duration: 1440})
	if err != nil || !p.Completed {
		t.Errorf("досмотренная серия: %+v, %v", p, err)
	}
	list, err := f.s.ContinueWatching(ctx, nil)
	if err != nil || len(list) != 1 || list[0].Release.ID != r.ID {
		t.Errorf("продолжить просмотр: %+v, %v", list, err)
	}
	// Гостю — ни места, ни списка, и без ошибки: страница релиза открыта всем
	if got, err := f.s.WatchProgress(testenv.Guest(t), r.ID); got != nil || err != nil {
		t.Errorf("прогресс гостя: %+v, %v", got, err)
	}
	if list, err := f.s.ContinueWatching(testenv.Guest(t), nil); len(list) != 0 || err != nil {
		t.Errorf("«продолжить» у гостя: %+v, %v", list, err)
	}
}

func TestListsRatingComments(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Евангелион")
	e := f.episode(t, r.ID, 1)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)

	if _, err := f.s.SaveListEntry(actx, r.ID, "любимое", nil); msg(err) != "Недопустимый статус списка" {
		t.Errorf("статус: %v", err)
	}
	if _, err := f.s.SaveListEntry(actx, r.ID, "completed", ptr(11)); msg(err) != "Оценка — от 1 до 10" {
		t.Errorf("оценка: %v", err)
	}
	if _, err := f.s.SaveListEntry(actx, -1, "planned", nil); msg(err) != "Релиз не найден" {
		t.Errorf("нет релиза: %v", err)
	}
	if _, err := f.s.SaveListEntry(actx, r.ID, "completed", ptr(10)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SaveListEntry(bctx, r.ID, "watching", ptr(7)); err != nil {
		t.Fatal(err)
	}
	rating, err := f.s.ReleaseRating(testenv.Guest(t), r.ID)
	if err != nil || rating.Votes != 2 || rating.Average != 8.5 || rating.Completed != 1 || rating.Watching != 1 {
		t.Errorf("рейтинг: %+v, %v", rating, err)
	}
	if list, _ := f.s.UserList(testenv.Guest(t), a.ID, ptr("completed"), nil, nil); len(list) != 1 || *list[0].Score != 10 {
		t.Errorf("список a: %+v", list)
	}
	counts, err := f.s.UserListCounts(testenv.Guest(t), b.ID)
	if err != nil || counts.Watching != 1 {
		t.Errorf("счётчики b: %+v, %v", counts, err)
	}
	if mine, _ := f.s.MyListEntry(actx, r); mine == nil || mine.Status != "completed" {
		t.Errorf("моя запись: %+v", mine)
	}
	// Пустой статус и без оценки — убрать из списков
	if _, err := f.s.SaveListEntry(actx, r.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if mine, _ := f.s.MyListEntry(actx, r); mine != nil {
		t.Errorf("запись не убрана: %+v", mine)
	}

	// Комментарии к серии
	if _, err := f.s.AddEpisodeComment(actx, e.ID, "  "); msg(err) != "Напишите комментарий" {
		t.Errorf("пустой: %v", err)
	}
	if _, err := f.s.AddEpisodeComment(actx, -1, "привет"); msg(err) != "Серия не найдена" {
		t.Errorf("нет серии: %v", err)
	}
	c, err := f.s.AddEpisodeComment(actx, e.ID, "шедевр")
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := f.s.EpisodeCommentsCount(testenv.Guest(t), e.ID); n != 1 {
		t.Errorf("комментариев: %d", n)
	}
	if list, _ := f.s.EpisodeComments(testenv.Guest(t), e.ID, nil, nil); len(list) != 1 {
		t.Errorf("комментарии: %+v", list)
	}
	if _, err := f.s.DeleteEpisodeComment(bctx, c.ID); err == nil {
		t.Error("чужой комментарий удалён")
	}
	if ok, err := f.s.DeleteEpisodeComment(f.actx, c.ID); !ok || err != nil {
		t.Errorf("админ удаляет комментарий: %v", err)
	}
}

func TestWatchLinksAndMarks(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Атака титанов")
	e := f.episode(t, r.ID, 1)

	bad := map[string]anime.WatchLink{
		"Укажите название площадки":                  {Title: " ", URL: "https://example.com"},
		"Ссылка «Сайт» должна начинаться с https://": {Title: "Сайт", URL: "javascript:alert(1)"},
	}
	for want, link := range bad {
		if _, err := f.s.SaveWatchLinks(f.actx, r.ID, []anime.WatchLink{link}); msg(err) != want {
			t.Errorf("ждали %q, получили %v", want, err)
		}
	}
	if _, err := f.s.SaveWatchLinks(testenv.Ctx(t, testenv.NewUser(t)), r.ID, nil); msg(err) != "Нет доступа" {
		t.Errorf("не админ: %v", err)
	}
	links, err := f.s.SaveWatchLinks(f.actx, r.ID, []anime.WatchLink{{Title: " Площадка ", URL: "https://example.com/titan"}})
	if err != nil || len(links) != 1 || links[0].Title != "Площадка" {
		t.Fatalf("ссылки: %+v, %v", links, err)
	}
	if got, _ := f.s.Release(testenv.Guest(t), r.ID); len(got.WatchLinks) != 1 {
		t.Errorf("ссылки на странице: %+v", got.WatchLinks)
	}
	if got, _ := f.s.AdminWatchLinks(f.actx, r.ID); len(got) != 1 {
		t.Errorf("ссылки в админке: %+v", got)
	}

	if _, err := f.s.SaveEpisodeMarks(f.actx, e.ID, anime.Marks{OpeningStart: -5, OpeningEnd: 90}); err == nil {
		t.Error("отрицательная отметка принята")
	}
	got, err := f.s.SaveEpisodeMarks(f.actx, e.ID, anime.Marks{OpeningStart: 10, OpeningEnd: 100, EndingStart: 1300, EndingEnd: 1390})
	if err != nil || got.OpeningEnd != 100 || got.EndingStart != 1300 {
		t.Errorf("отметки: %+v, %v", got, err)
	}
}

func TestScheduleAndHome(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Блич")
	f.episode(t, r.ID, 1)
	at := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Minute)

	if _, err := f.s.SaveSchedule(testenv.Ctx(t, testenv.NewUser(t)), r.ID, 2, at); msg(err) != "Нет доступа" {
		t.Errorf("не админ: %v", err)
	}
	entry, err := f.s.SaveSchedule(f.actx, r.ID, 2, at)
	if err != nil || entry.EpisodeNumber != 2 {
		t.Fatalf("расписание: %+v, %v", entry, err)
	}
	from, to := time.Now().UTC(), time.Now().UTC().Add(7*24*time.Hour)
	list, err := f.s.Schedule(testenv.Guest(t), from, to)
	if err != nil || len(list) != 1 || list[0].ReleaseID != r.ID {
		t.Errorf("расписание недели: %+v, %v", list, err)
	}
	if got, _ := f.s.Release(testenv.Guest(t), r.ID); got.NextEpisode == nil || got.NextEpisode.EpisodeNumber != 2 {
		t.Errorf("следующая серия: %+v", got.NextEpisode)
	}
	home, err := f.s.Home(testenv.Guest(t), from, to)
	if err != nil || len(home.NewEpisodes) == 0 || len(home.Schedule) != 1 {
		t.Errorf("главная: %d новых серий, %d в расписании, %v", len(home.NewEpisodes), len(home.Schedule), err)
	}
	if ok, err := f.s.DeleteSchedule(f.actx, entry.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Schedule(testenv.Guest(t), from, to); len(list) != 0 {
		t.Errorf("после удаления: %+v", list)
	}
}

func TestWatchParty(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Наруто")
	e := f.episode(t, r.ID, 1)
	host, guest, late := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	hctx, gctx := testenv.Ctx(t, host), testenv.Ctx(t, guest)

	p, err := f.s.CreateWatchParty(hctx, r.ID, e.ID)
	if err != nil || len(p.Code) == 0 || p.Host.ID != host.ID || len(p.Members) != 1 {
		t.Fatalf("комната: %+v, %v", p, err)
	}
	if _, err := f.s.SyncWatchParty(gctx, p.Code, e.ID, 30, false); msg(err) != "Сначала войдите в комнату" {
		t.Errorf("синхронизация без входа: %v", err)
	}
	if p, err = f.s.JoinWatchParty(gctx, p.Code); err != nil || len(p.Members) != 2 {
		t.Fatalf("вход: %+v, %v", p, err)
	}
	if _, err := f.s.SyncWatchParty(gctx, p.Code, e.ID, -3, false); msg(err) != "Некорректная позиция" {
		t.Errorf("позиция: %v", err)
	}
	synced, err := f.s.SyncWatchParty(gctx, p.Code, e.ID, 42.5, true)
	if err != nil || synced.Position != 42.5 || !synced.Paused {
		t.Errorf("синхронизация: %+v, %v", synced, err)
	}
	if got, _ := f.s.WatchParty(hctx, p.Code); got == nil || got.Position != 42.5 {
		t.Errorf("комната у хозяина: %+v", got)
	}
	if _, err := f.s.JoinWatchParty(testenv.Ctx(t, late), "НЕТ-ТАКОЙ"); msg(err) != "Комната не найдена или уже закрыта" {
		t.Errorf("неизвестная комната: %v", err)
	}
	if ok, err := f.s.LeaveWatchParty(gctx, p.Code); !ok || err != nil {
		t.Fatal(err)
	}
	// Хозяин вышел — комната закрыта
	if _, err := f.s.LeaveWatchParty(hctx, p.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.JoinWatchParty(testenv.Ctx(t, late), p.Code); msg(err) != "Комната не найдена или уже закрыта" {
		t.Errorf("вход в закрытую: %v", err)
	}
}
