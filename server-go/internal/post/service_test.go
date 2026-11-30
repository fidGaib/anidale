package post

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"anidale/internal/platform/apperr"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

type fixture struct {
	d testsvc.Deps
	s *Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	s := NewService(testenv.DB(t), d.Users, d.Access, d.Notify, d.Limiter, d.Files, Attachments{}, testenv.Log())
	s.SetRealtime(d.Hub)
	return fixture{d: d, s: s}
}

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

func (f fixture) post(t *testing.T, ctx context.Context, text string) *Post {
	t.Helper()
	p, err := f.s.Create(ctx, CreateInput{Description: text})
	if err != nil {
		t.Fatalf("запись %q: %v", text, err)
	}
	return p
}

func idsOf(list []Post) []int {
	out := make([]int, len(list))
	for i, p := range list {
		out[i] = p.ID
	}
	return out
}

// notifications — типы уведомлений пользователя, новые сверху.
func (f fixture) notifications(t *testing.T, u testenv.User) []string {
	t.Helper()
	list, err := f.d.Notify.List(testenv.Ctx(t, u), 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.Type
	}
	return out
}

func TestCreateAndWalls(t *testing.T) {
	f := newFixture(t)
	me, other := testenv.NewUser(t), testenv.NewUser(t)
	ctx := testenv.Ctx(t, me)

	if _, err := f.s.Create(ctx, CreateInput{Description: "   "}); msg(err) != "У вас пустые поля" {
		t.Errorf("пустая запись: %v", err)
	}
	if _, err := f.s.Create(testenv.Ctx(t, testenv.NewUser(t, testenv.Unverified())), CreateInput{Description: "x"}); err == nil {
		t.Error("запись без подтверждённой почты")
	}
	if _, err := f.s.Create(testenv.Guest(t), CreateInput{Description: "x"}); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("гость: %v", err)
	}

	first := f.post(t, ctx, "  первая  ")
	if first.Description != "первая" || first.User == nil || first.User.ID != me.ID {
		t.Errorf("запись: %+v", first)
	}
	second := f.post(t, ctx, "вторая про котиков")
	f.post(t, testenv.Ctx(t, other), "чужая")

	wall, err := f.s.Wall(ctx, me.ID, 10, 0, "", "")
	if err != nil || !slices.Equal(idsOf(wall), []int{second.ID, first.ID}) {
		t.Errorf("стена: %v, %v", idsOf(wall), err)
	}
	if found, _ := f.s.Wall(ctx, me.ID, 10, 0, "котиков", ""); !slices.Equal(idsOf(found), []int{second.ID}) {
		t.Errorf("поиск по стене: %v", idsOf(found))
	}
	if _, err := f.s.Wall(ctx, me.ID, 10, 0, "", "нечто"); err == nil {
		t.Error("неизвестный вид стены принят")
	}
	feed, err := f.s.Feed(testenv.Guest(t), 50, 0, "")
	if err != nil || !slices.Contains(idsOf(feed), first.ID) {
		t.Errorf("лента: %v, %v", idsOf(feed), err)
	}

	// Архив: пропадает со стены, виден только хозяину
	if _, err := f.s.Archive(testenv.Ctx(t, other), first.ID, true); msg(err) != "Нет доступа" {
		t.Errorf("архив чужой записи: %v", err)
	}
	if _, err := f.s.Archive(ctx, first.ID, true); err != nil {
		t.Fatal(err)
	}
	if wall, _ := f.s.Wall(ctx, me.ID, 10, 0, "", WallAll); slices.Contains(idsOf(wall), first.ID) {
		t.Error("архивная запись на стене")
	}
	if arch, _ := f.s.Wall(ctx, me.ID, 10, 0, "", WallArchive); !slices.Equal(idsOf(arch), []int{first.ID}) {
		t.Errorf("архив: %v", idsOf(arch))
	}
	if arch, _ := f.s.Wall(testenv.Ctx(t, other), me.ID, 10, 0, "", WallArchive); len(arch) != 0 {
		t.Errorf("чужой архив виден: %v", idsOf(arch))
	}
	if p, _ := f.s.One(testenv.Ctx(t, other), first.ID); p != nil {
		t.Error("архивная запись открывается посторонним")
	}
	if _, err := f.s.Pin(ctx, first.ID, true); err == nil {
		t.Error("закреплена запись из архива")
	}
	if _, err := f.s.Archive(ctx, first.ID, false); err != nil {
		t.Fatal(err)
	}

	// Закреп: на стене одна закреплённая и она первая
	if _, err := f.s.Pin(ctx, first.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Pin(ctx, second.ID, true); err != nil {
		t.Fatal(err)
	}
	wall, _ = f.s.Wall(ctx, me.ID, 10, 0, "", "")
	pinned := 0
	for _, p := range wall {
		if p.Pinned {
			pinned++
		}
	}
	if pinned != 1 || wall[0].ID != second.ID || !wall[0].Pinned {
		t.Errorf("закреп: %d закреплённых, первая %d", pinned, wall[0].ID)
	}
}

func TestEditAndRemove(t *testing.T) {
	f := newFixture(t)
	me, other := testenv.NewUser(t), testenv.NewUser(t)
	ctx := testenv.Ctx(t, me)
	p := f.post(t, ctx, "черновик")

	if _, err := f.s.Edit(testenv.Ctx(t, other), p.ID, "взлом"); msg(err) != "Нет доступа" {
		t.Errorf("правка чужой: %v", err)
	}
	if _, err := f.s.Edit(ctx, p.ID, "  "); msg(err) != "Пост не может быть пустым" {
		t.Errorf("правка в пустую: %v", err)
	}
	edited, err := f.s.Edit(ctx, p.ID, "чистовик")
	if err != nil || edited.Description != "чистовик" || edited.EditedAt == nil {
		t.Fatalf("правка: %+v, %v", edited, err)
	}

	if _, err := f.s.Remove(testenv.Ctx(t, other), p.ID); msg(err) != "Нет доступа" {
		t.Errorf("удаление чужой: %v", err)
	}
	if ok, err := f.s.Remove(ctx, p.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.One(ctx, p.ID); got != nil {
		t.Error("удалённая запись открывается")
	}
	if _, err := f.s.Remove(ctx, p.ID); msg(err) != msg(errNotFound) {
		t.Errorf("повторное удаление: %v", err)
	}
}

func TestLikesCommentsNotifications(t *testing.T) {
	f := newFixture(t)
	author, fan := testenv.NewUser(t), testenv.NewUser(t)
	actx, fctx := testenv.Ctx(t, author), testenv.Ctx(t, fan)
	p := f.post(t, actx, "оцените")

	like, err := f.s.SetLike(fctx, p.ID, true)
	if err != nil || !like.Liked || like.LikesCount != 1 {
		t.Fatalf("лайк: %+v, %v", like, err)
	}
	// Повторный лайк не удваивает ни счётчик, ни уведомление
	if like, _ := f.s.SetLike(fctx, p.ID, true); like.LikesCount != 1 {
		t.Errorf("повторный лайк: %d", like.LikesCount)
	}
	if got := f.notifications(t, author); !slices.Equal(got, []string{"like"}) {
		t.Errorf("уведомления после лайка: %v", got)
	}
	// Свой лайк — без уведомления себе
	if _, err := f.s.SetLike(actx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.One(fctx, p.ID); got.LikesCount != 2 || !got.Liked {
		t.Errorf("запись глазами фаната: %d, %v", got.LikesCount, got.Liked)
	}
	// Снятый лайк убирает уведомление
	if like, _ := f.s.SetLike(fctx, p.ID, false); like.LikesCount != 1 {
		t.Errorf("после снятия: %d", like.LikesCount)
	}
	if got := f.notifications(t, author); len(got) != 0 {
		t.Errorf("уведомление о снятом лайке осталось: %v", got)
	}

	// Комментарии
	if _, err := f.s.AddComment(fctx, p.ID, "  ", nil); msg(err) != "Комментарий пустой" {
		t.Errorf("пустой комментарий: %v", err)
	}
	if _, err := f.s.AddComment(fctx, -1, "есть кто?", nil); err == nil {
		t.Error("комментарий к несуществующей записи")
	}
	c, err := f.s.AddComment(fctx, p.ID, "  отлично  ", nil)
	if err != nil || c.Text != "отлично" || c.User.ID != fan.ID {
		t.Fatalf("комментарий: %+v, %v", c, err)
	}
	mine, _ := f.s.AddComment(actx, p.ID, "спасибо", nil)
	if list, _ := f.s.Comments(testenv.Guest(t), p.ID, 10, 0); len(list) != 2 {
		t.Errorf("комментарии: %d", len(list))
	}
	if got := f.notifications(t, author); !slices.Equal(got, []string{"comment"}) {
		t.Errorf("уведомления после комментария: %v", got)
	}
	if n, _ := f.d.Notify.Unread(actx); n != 1 {
		t.Errorf("непрочитанных: %d", n)
	}
	if _, err := f.d.Notify.MarkAllRead(actx); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.d.Notify.Unread(actx); n != 0 {
		t.Errorf("после прочтения: %d", n)
	}

	// Удалить комментарий может его автор или хозяин записи, но не посторонний
	if _, err := f.s.RemoveComment(fctx, mine.ID); msg(err) != "Нет доступа" {
		t.Errorf("фанат удалил ответ автора: %v", err)
	}
	if ok, err := f.s.RemoveComment(actx, c.ID); !ok || err != nil {
		t.Errorf("хозяин записи удаляет комментарий: %v", err)
	}
	if _, err := f.s.RemoveComment(actx, c.ID); msg(err) != "Комментарий не найден" {
		t.Errorf("повторное удаление: %v", err)
	}
	if got, _ := f.s.One(actx, p.ID); got.CommentsCount != 1 {
		t.Errorf("счётчик комментариев: %d", got.CommentsCount)
	}
}

func TestRepostBookmarkReportViews(t *testing.T) {
	f := newFixture(t)
	author, fan, admin := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t, testenv.Admin())
	actx, fctx := testenv.Ctx(t, author), testenv.Ctx(t, fan)
	p := f.post(t, actx, "оригинал")

	// Репост репоста ссылается на исходную запись
	rp, err := f.s.Repost(fctx, p.ID, ptr("смотрите"))
	if err != nil || rp.RepostOf == nil || rp.Description != "смотрите" {
		t.Fatalf("репост: %+v, %v", rp, err)
	}
	rp2, err := f.s.Repost(actx, rp.ID, nil)
	if err != nil || rp2.RepostOf == nil || rp2.RepostOf.ID != p.ID {
		t.Fatalf("репост репоста: %+v, %v", rp2, err)
	}
	if got := f.notifications(t, author); !slices.Contains(got, "repost") {
		t.Errorf("нет уведомления о репосте: %v", got)
	}

	// Закладки
	if _, err := f.s.Bookmark(fctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Bookmarks(fctx, 10, 0); !slices.Equal(idsOf(list), []int{p.ID}) || !list[0].Bookmarked {
		t.Errorf("закладки: %v", idsOf(list))
	}
	if _, err := f.s.Bookmark(fctx, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.Bookmarks(fctx, 10, 0); len(list) != 0 {
		t.Errorf("закладка не снята: %v", idsOf(list))
	}
	if _, err := f.s.Bookmark(fctx, -1, true); err == nil {
		t.Error("закладка на несуществующую запись")
	}

	// Просмотры: свои не считаются, чужие — один раз на человека
	for range 2 {
		if _, err := f.s.View(fctx, []int{p.ID, p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	views, err := f.s.View(actx, []int{p.ID})
	if err != nil || len(views) != 1 || views[0].Views != 1 {
		t.Errorf("просмотры: %+v, %v", views, err)
	}

	// Жалобы и модерация
	if _, err := f.s.Report(actx, p.ID, "spam"); msg(err) != "Нельзя пожаловаться на свой пост" {
		t.Errorf("жалоба на своё: %v", err)
	}
	if _, err := f.s.Report(fctx, p.ID, "просто так"); msg(err) != "Выберите причину жалобы" {
		t.Errorf("причина: %v", err)
	}
	if _, err := f.s.Report(fctx, p.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ResolveReports(fctx, p.ID, true); err == nil {
		t.Error("не админ разбирает жалобы")
	}
	adminCtx := testenv.Ctx(t, admin)
	if n, err := f.s.OpenReportsCount(adminCtx); err != nil || n != 1 {
		t.Errorf("открытых жалоб: %d, %v", n, err)
	}
	reported, err := f.s.ReportedPosts(adminCtx, 10, 0)
	if err != nil || len(reported) != 1 {
		t.Fatalf("жалобы: %d, %v", len(reported), err)
	}
	if ok, err := f.s.ResolveReports(adminCtx, p.ID, false); !ok || err != nil {
		t.Errorf("отклонение жалобы: %v", err)
	}
	if n, _ := f.s.OpenReportsCount(adminCtx); n != 0 {
		t.Errorf("после разбора: %d", n)
	}

	// Исходник удалён — репост остаётся, но помечен
	if _, err := f.s.Remove(actx, p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.One(fctx, rp.ID)
	if err != nil || got == nil || got.RepostOf != nil || !got.RepostDeleted {
		t.Errorf("репост удалённой: %+v, %v", got, err)
	}
	if _, err := f.s.Repost(actx, rp.ID, nil); err == nil {
		t.Error("репост удалённой записи")
	}
}

func ptr(s string) *string { return &s }

func TestCommunityPosts(t *testing.T) {
	f := newFixture(t)
	communities := f.d.Communities(t)
	owner, member, outsider := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)

	c, err := communities.Create(octx, "Клуб любителей тестов", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}

	// Администратор публикует сразу
	news, err := f.s.Create(octx, CreateInput{Description: "новости", CommunityID: &c.ID})
	if err != nil || news.Community == nil || news.Community.ID != c.ID {
		t.Fatalf("запись сообщества: %+v, %v", news, err)
	}
	// Участник предлагает: на стене нет, в предложенных есть
	idea, err := f.s.Create(mctx, CreateInput{Description: "предложение", CommunityID: &c.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(testenv.Ctx(t, outsider), CreateInput{Description: "чужак", CommunityID: &c.ID}); msg(err) !=
		"Предлагать записи могут только участники сообщества" {
		t.Errorf("не участник: %v", err)
	}
	wall, _ := f.s.CommunityWall(testenv.Guest(t), c.ID, 10, 0)
	if !slices.Equal(idsOf(wall), []int{news.ID}) {
		t.Errorf("стена сообщества: %v", idsOf(wall))
	}
	if _, err := f.s.Suggested(mctx, c.ID, 10, 0); err == nil {
		t.Error("участник видит предложенные")
	}
	sugg, err := f.s.Suggested(octx, c.ID, 10, 0)
	if err != nil || !slices.Equal(idsOf(sugg), []int{idea.ID}) {
		t.Fatalf("предложенные: %v, %v", idsOf(sugg), err)
	}

	// Одобрение: запись на стене, автору уведомление
	if _, err := f.s.ReviewSuggested(mctx, idea.ID, true); err == nil {
		t.Error("участник одобрил сам")
	}
	if ok, err := f.s.ReviewSuggested(octx, idea.ID, true); !ok || err != nil {
		t.Fatal(err)
	}
	wall, _ = f.s.CommunityWall(testenv.Guest(t), c.ID, 10, 0)
	if !slices.Contains(idsOf(wall), idea.ID) {
		t.Errorf("одобренной нет на стене: %v", idsOf(wall))
	}
	if got := f.notifications(t, member); !slices.Contains(got, "community_accept") {
		t.Errorf("уведомления участника: %v", got)
	}
	if _, err := f.s.ReviewSuggested(octx, idea.ID, true); msg(err) != "Предложенная запись не найдена" {
		t.Errorf("повторное одобрение: %v", err)
	}

	// Отклонение удаляет запись
	bad, _ := f.s.Create(mctx, CreateInput{Description: "плохая идея", CommunityID: &c.ID})
	if ok, err := f.s.ReviewSuggested(octx, bad.ID, false); !ok || err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.One(octx, bad.ID); got != nil {
		t.Error("отклонённая запись осталась")
	}
	if strings.TrimSpace(news.Description) == "" {
		t.Error("пустое описание")
	}
}

// Одинаковая картинка в двух записях — один файл; удаление одной записи его не трогает.
func TestSharedPostImage(t *testing.T) {
	d := testsvc.New(t)
	images, _ := testsvc.Media(t, d.Files)
	s := NewService(testenv.DB(t), d.Users, d.Access, d.Notify, d.Limiter, d.Files, Attachments{Images: images}, testenv.Log())
	s.SetRealtime(d.Hub)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)

	meme := testenv.Unique("мем")
	first, err := s.Create(actx, CreateInput{Images: []Upload{{File: testsvc.Image(meme), Name: "mem.png"}}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(bctx, CreateInput{Description: "тоже", Images: []Upload{{File: testsvc.Image(meme), Name: "mem.png"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Images) != 1 || len(second.Images) != 1 {
		t.Fatalf("картинки: %d и %d", len(first.Images), len(second.Images))
	}
	file := first.Images[0].Medium
	if second.Images[0].Medium != file {
		t.Fatalf("одинаковые картинки в разных файлах: %s и %s", file, second.Images[0].Medium)
	}
	exists := func() bool {
		ok, err := d.Files.Exists(context.Background(), file+".webp")
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if _, err := s.Remove(actx, first.ID); err != nil {
		t.Fatal(err)
	}
	if !exists() {
		t.Fatal("удалена картинка, которая нужна другой записи")
	}
	if _, err := s.Remove(bctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if exists() {
		t.Error("картинка пережила последнюю запись")
	}
	if _, err := s.Create(actx, CreateInput{Images: []Upload{{File: strings.NewReader("не картинка")}}}); msg(err) != "Файл не похож на картинку" {
		t.Errorf("не картинка: %v", err)
	}
}
