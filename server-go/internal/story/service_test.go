package story_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"anidale/internal/platform/apperr"
	"anidale/internal/story"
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

type fixture struct {
	d testsvc.Deps
	s *story.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	images, _ := testsvc.Media(t, d.Files)
	return fixture{d: d, s: story.NewService(testenv.DB(t), d.Users, d.Access, d.Hub, d.Files, images, d.Limiter, testenv.Log())}
}

func (f fixture) exists(t *testing.T, stem string) bool {
	t.Helper()
	ok, err := f.d.Files.Exists(context.Background(), stem+".webp")
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func groupOf(groups []story.Group, userID int) *story.Group {
	for i := range groups {
		if groups[i].User.ID == userID {
			return &groups[i]
		}
	}
	return nil
}

func TestCreateFeedViews(t *testing.T) {
	f := newFixture(t)
	author, viewer := testenv.NewUser(t), testenv.NewUser(t)
	actx, vctx := testenv.Ctx(t, author), testenv.Ctx(t, viewer)

	if _, err := f.s.Create(actx, testsvc.Image("a"), "video/mp4", nil, nil); msg(err) != "В историю можно добавить только изображение" {
		t.Errorf("не картинка: %v", err)
	}
	st, err := f.s.Create(actx, testsvc.Image(testenv.Unique("закат")), "image/png", ptr("  "+strings.Repeat("я", 250)+"  "), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(st.Text)) != 200 || !f.exists(t, st.Medium) || st.ExpiresAt.Sub(st.Date) < story.TTL-1e9 {
		t.Errorf("история: %d символов, %+v", len([]rune(st.Text)), st)
	}

	// Зритель: история не просмотрена, счётчик просмотров скрыт
	feed, err := f.s.Feed(vctx)
	if err != nil {
		t.Fatal(err)
	}
	g := groupOf(feed, author.ID)
	if g == nil || len(g.Stories) != 1 || g.AllSeen || g.Stories[0].ViewsCount != nil {
		t.Fatalf("лента зрителя: %+v", g)
	}
	if ok, err := f.s.MarkViewed(vctx, st.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if ok, err := f.s.MarkViewed(vctx, st.ID); !ok || err != nil {
		t.Errorf("повторный просмотр: %v", err)
	}
	feed, _ = f.s.Feed(vctx)
	if g := groupOf(feed, author.ID); !g.AllSeen {
		t.Error("после просмотра не отмечено")
	}
	// Автор видит число просмотров и список зрителей; свой просмотр не считается
	if _, err := f.s.MarkViewed(actx, st.ID); err != nil {
		t.Fatal(err)
	}
	feed, _ = f.s.Feed(actx)
	if g := groupOf(feed, author.ID); g == nil || feed[0].User.ID != author.ID || *g.Stories[0].ViewsCount != 1 {
		t.Errorf("лента автора: %+v", feed)
	}
	viewers, err := f.s.Viewers(actx, st.ID)
	if err != nil || len(viewers) != 1 || viewers[0].User.ID != viewer.ID {
		t.Errorf("зрители: %+v, %v", viewers, err)
	}
	if _, err := f.s.Viewers(vctx, st.ID); msg(err) != "Нет доступа" {
		t.Errorf("зрители глазами чужого: %v", err)
	}

	// Удалить может автор; файлы уходят
	if _, err := f.s.Remove(vctx, st.ID); msg(err) != "Нет доступа" {
		t.Errorf("удаление чужой: %v", err)
	}
	if ok, err := f.s.Remove(actx, st.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if f.exists(t, st.Medium) {
		t.Error("файл удалённой истории остался")
	}
	if _, err := f.s.MarkViewed(vctx, st.ID); msg(err) != "История не найдена" {
		t.Errorf("просмотр удалённой: %v", err)
	}
}

// Истёкшие истории пропадают из ленты и удаляются вместе с файлами.
func TestExpiredStoriesAreCleanedUp(t *testing.T) {
	f := newFixture(t)
	u := testenv.NewUser(t)
	ctx := testenv.Ctx(t, u)
	st, err := f.s.Create(ctx, testsvc.Image(testenv.Unique("вчерашнее")), "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testenv.DB(t).Exec(context.Background(),
		`UPDATE "Story" SET "expiresAt" = now() - interval '1 minute' WHERE id = $1`, st.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.MarkViewed(testenv.Ctx(t, testenv.NewUser(t)), st.ID); msg(err) != "История не найдена" {
		t.Errorf("просмотр истёкшей: %v", err)
	}
	feed, err := f.s.Feed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if groupOf(feed, u.ID) != nil {
		t.Error("истёкшая история в ленте")
	}
	if f.exists(t, st.Medium) {
		t.Error("файл истёкшей истории не удалён")
	}
}

func TestCommunityStories(t *testing.T) {
	f := newFixture(t)
	owner, member := testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)
	communities := f.d.Communities(t)
	c, err := communities.Create(octx, "Истории", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(mctx, testsvc.Image("от участника"), "", nil, &c.ID); err == nil {
		t.Error("участник добавил историю в сообщество")
	}
	st, err := f.s.Create(octx, testsvc.Image("новость"), "", nil, &c.ID)
	if err != nil {
		t.Fatal(err)
	}
	list, err := f.s.Community(mctx, c.ID)
	if err != nil || len(list) != 1 || list[0].ID != st.ID || list[0].ViewsCount != nil {
		t.Errorf("глазами участника: %+v, %v", list, err)
	}
	if list, _ := f.s.Community(octx, c.ID); len(list) != 1 || list[0].ViewsCount == nil {
		t.Errorf("глазами администратора: %+v", list)
	}
}
