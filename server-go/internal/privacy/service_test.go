package privacy_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"anidale/internal/friend"
	"anidale/internal/message"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/seal"
	"anidale/internal/platform/storage"
	"anidale/internal/post"
	"anidale/internal/privacy"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
	"anidale/internal/user"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

// env — все модули, которые применяют правила, на одной базе, как в cmd/anidale.
type env struct {
	d        testsvc.Deps
	friends  *friend.Service
	privacy  *privacy.Service
	posts    *post.Service
	messages *message.Service
}

func newEnv(t *testing.T) env {
	t.Helper()
	d := testsvc.New(t)
	pool := testenv.DB(t)
	friends := friend.NewService(pool, d.Redis, d.Users)
	p := privacy.NewService(pool, d.Users, friends)
	friends.SetGuard(p)
	posts := post.NewService(pool, d.Users, d.Access, d.Notify, d.Limiter, d.Files, post.Attachments{}, testenv.Log())
	posts.SetRealtime(d.Hub)
	posts.SetPrivacy(p)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	messages := message.NewService(pool, d.Users, d.Hub, d.Limiter, storage.New(t.TempDir(), testenv.Log()), nil, keys,
		testenv.Log())
	messages.SetPrivacy(p)
	d.Hub.SetPolicy(p)
	return env{d: d, friends: friends, privacy: p, posts: posts, messages: messages}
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

func ptr[T any](v T) *T { return &v }

func (e env) befriend(t *testing.T, a, b testenv.User) {
	t.Helper()
	if _, err := e.friends.Subscribe(testenv.Ctx(t, a), b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.friends.Subscribe(testenv.Ctx(t, b), a.ID); err != nil {
		t.Fatal(err)
	}
}

func (e env) post(t *testing.T, ctx context.Context, text string) *post.Post {
	t.Helper()
	p, err := e.posts.Create(ctx, post.CreateInput{Description: text})
	if err != nil {
		t.Fatalf("запись %q: %v", text, err)
	}
	return p
}

func ids(list []user.Profile) []int {
	out := make([]int, len(list))
	for i, p := range list {
		out[i] = p.ID
	}
	return out
}

func TestBlockRestrictsEverything(t *testing.T) {
	e := newEnv(t)
	owner, bad, other := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, bctx := testenv.Ctx(t, owner), testenv.Ctx(t, bad)
	e.befriend(t, owner, bad)
	e.befriend(t, owner, other)
	p := e.post(t, octx, "запись владельца")

	if _, err := e.privacy.Block(octx, owner.ID); err == nil {
		t.Error("заблокировал себя")
	}
	if _, err := e.privacy.Block(testenv.Guest(t), bad.ID); err == nil {
		t.Error("гость заблокировал")
	}
	a, err := e.privacy.Block(octx, bad.ID)
	if err != nil || !a.BlockedByMe || a.Blocked {
		t.Fatalf("блокировка: %+v, %v", a, err)
	}

	// Дружба и подписки разорваны в обе стороны, снова подписаться нельзя
	if st, _ := e.friends.State(octx, bad.ID); st.Status != friend.StatusNone {
		t.Errorf("после блокировки статус %s", st.Status)
	}
	if _, err := e.friends.Subscribe(bctx, owner.ID); msg(err) != "Пользователь ограничил доступ" {
		t.Errorf("заблокированный подписался: %v", err)
	}
	if _, err := e.friends.Subscribe(octx, bad.ID); msg(err) != "Пользователь в вашем чёрном списке" {
		t.Errorf("подписка на заблокированного: %v", err)
	}

	// Страница — заглушка, права — никаких
	acc, err := e.privacy.Access(bctx, owner.ID)
	if err != nil || !acc.Blocked || acc.CanView || acc.CanMessage || acc.CanComment || acc.CanSeeFriends || acc.ShowOnline {
		t.Errorf("доступ заблокированного: %+v, %v", acc, err)
	}
	prof, _ := e.d.Users.Find(bctx, owner.ID)
	prof.City = "Токио"
	if red, _ := e.privacy.RedactOne(bctx, prof); red.City != "" || red.Login != owner.Login {
		t.Errorf("профиль для заблокированного: %+v", red)
	}
	if red, _ := e.privacy.RedactOne(testenv.Ctx(t, other), prof); red.City != "Токио" {
		t.Errorf("профиль для остальных испорчен: %+v", red)
	}

	// Записи, лайки, комментарии, репосты, закладки
	if wall, _ := e.posts.Wall(bctx, owner.ID, 20, 0, "", ""); len(wall) != 0 {
		t.Errorf("заблокированный видит стену: %d", len(wall))
	}
	if one, _ := e.posts.One(bctx, p.ID); one != nil {
		t.Error("заблокированный открыл запись")
	}
	feed, _ := e.posts.Feed(bctx, 50, 0, "")
	for _, f := range feed {
		if f.ID == p.ID {
			t.Error("запись в ленте заблокированного")
		}
	}
	if _, err := e.posts.SetLike(bctx, p.ID, true); err == nil {
		t.Error("заблокированный лайкнул")
	}
	if _, err := e.posts.AddComment(bctx, p.ID, "привет", nil); err == nil {
		t.Error("заблокированный прокомментировал")
	}
	if _, err := e.posts.Repost(bctx, p.ID, nil); err == nil {
		t.Error("заблокированный сделал репост")
	}
	if list, _ := e.posts.Comments(bctx, p.ID, 20, 0); len(list) != 0 {
		t.Error("заблокированный читает комментарии")
	}
	if ok, _ := e.posts.CanSee(context.Background(), p.ID, bad.ID); ok {
		t.Error("файлы записи доступны заблокированному")
	}
	// Остальные видят как раньше
	if _, err := e.posts.SetLike(testenv.Ctx(t, other), p.ID, true); err != nil {
		t.Errorf("лайк друга: %v", err)
	}

	// Личка: заблокированный не пишет, заблокировавший тоже
	if _, err := e.messages.Send(bctx, owner.ID, ptr("привет"), nil, nil); msg(err) != "Пользователь ограничил круг лиц, которые могут ему писать" {
		t.Errorf("заблокированный написал: %v", err)
	}
	if _, err := e.messages.Send(octx, bad.ID, ptr("привет"), nil, nil); msg(err) != "Пользователь в вашем чёрном списке" {
		t.Errorf("написал заблокированному: %v", err)
	}
	if _, err := e.messages.Send(testenv.Ctx(t, other), owner.ID, ptr("привет"), nil, nil); err != nil {
		t.Errorf("обычное сообщение: %v", err)
	}
	// Присутствие скрыто
	if pr, err := e.messages.Presence(bctx, owner.ID); err != nil || !pr.Hidden || pr.Online || pr.LastSeenAt != nil {
		t.Errorf("присутствие для заблокированного: %+v, %v", pr, err)
	}
	// Списки друзей закрыты
	if list, _ := e.friends.Friends(bctx, owner.ID, nil, nil); len(list) != 0 {
		t.Errorf("заблокированный видит друзей: %v", ids(list))
	}

	// Поиск людей: заблокировавший не находится
	found, _ := e.privacy.Redact(bctx, []user.Profile{{ID: owner.ID, Login: owner.Login}, {ID: other.ID}}, true)
	if len(found) != 1 || found[0].ID != other.ID {
		t.Errorf("поиск для заблокированного: %v", ids(found))
	}

	// Чёрный список и разблокировка
	if list, _ := e.privacy.BlockList(octx, nil, nil); len(list) != 1 || list[0].ID != bad.ID {
		t.Errorf("чёрный список: %v", ids(list))
	}
	if a, err := e.privacy.Unblock(octx, bad.ID); err != nil || a.BlockedByMe {
		t.Fatalf("разблокировка: %+v, %v", a, err)
	}
	if list, _ := e.privacy.BlockList(octx, nil, nil); len(list) != 0 {
		t.Errorf("после разблокировки: %v", ids(list))
	}
	if one, _ := e.posts.One(bctx, p.ID); one == nil {
		t.Error("после разблокировки запись не видна")
	}
	if _, err := e.messages.Send(bctx, owner.ID, ptr("мир"), nil, nil); err != nil {
		t.Errorf("после разблокировки: %v", err)
	}
}

func TestPrivacySettings(t *testing.T) {
	e := newEnv(t)
	owner, friendU, stranger := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, fctx, sctx := testenv.Ctx(t, owner), testenv.Ctx(t, friendU), testenv.Ctx(t, stranger)
	e.befriend(t, owner, friendU)
	p := e.post(t, octx, "только для друзей")

	if s, err := e.privacy.Settings(octx); err != nil || s.Profile != privacy.All || !s.ShowOnline {
		t.Fatalf("по умолчанию: %+v, %v", s, err)
	}
	if _, err := e.privacy.Save(octx, privacy.Update{Profile: ptr("nobody")}); err == nil {
		t.Error("страница «никому» принята")
	}
	if _, err := e.privacy.Save(octx, privacy.Update{Messages: ptr("кто-то")}); err == nil {
		t.Error("неизвестное значение принято")
	}
	if _, err := e.privacy.Settings(testenv.Guest(t)); err == nil {
		t.Error("гость прочитал настройки")
	}
	s, err := e.privacy.Save(octx, privacy.Update{Profile: ptr(privacy.Friends), Friends: ptr(privacy.Nobody),
		Messages: ptr(privacy.Friends), Comments: ptr(privacy.Friends), ShowOnline: ptr(false)})
	if err != nil || s.Profile != privacy.Friends || s.Friends != privacy.Nobody || s.ShowOnline {
		t.Fatalf("сохранение: %+v, %v", s, err)
	}
	// Частичное изменение не сбрасывает остальное
	if s, _ := e.privacy.Save(octx, privacy.Update{Comments: ptr(privacy.All)}); s.Profile != privacy.Friends || s.Comments != privacy.All {
		t.Errorf("частичное: %+v", s)
	}
	if _, err := e.privacy.Save(octx, privacy.Update{Comments: ptr(privacy.Friends)}); err != nil {
		t.Fatal(err)
	}

	// Страница и записи — только друзьям
	if one, _ := e.posts.One(sctx, p.ID); one != nil {
		t.Error("посторонний видит запись закрытой страницы")
	}
	if one, _ := e.posts.One(testenv.Guest(t), p.ID); one != nil {
		t.Error("гость видит запись закрытой страницы")
	}
	if one, _ := e.posts.One(fctx, p.ID); one == nil {
		t.Error("друг не видит запись")
	}
	if wall, _ := e.posts.Wall(sctx, owner.ID, 20, 0, "", ""); len(wall) != 0 {
		t.Error("посторонний видит стену")
	}
	if wall, _ := e.posts.Wall(octx, owner.ID, 20, 0, "", ""); len(wall) != 1 {
		t.Error("владелец не видит свою стену")
	}
	if _, err := e.posts.SetLike(sctx, p.ID, true); err == nil {
		t.Error("посторонний лайкнул закрытую запись")
	}
	// Комментарии — только друзьям
	if _, err := e.posts.AddComment(fctx, p.ID, "от друга", nil); err != nil {
		t.Errorf("комментарий друга: %v", err)
	}
	if _, err := e.privacy.Save(octx, privacy.Update{Profile: ptr(privacy.All), Comments: ptr(privacy.Nobody)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.posts.AddComment(fctx, p.ID, "снова", nil); msg(err) != "Автор ограничил круг лиц, которые могут комментировать записи" {
		t.Errorf("комментарии закрыты для всех: %v", err)
	}
	if _, err := e.posts.AddComment(octx, p.ID, "свой", nil); err != nil {
		t.Errorf("владелец комментирует сам: %v", err)
	}
	if _, err := e.posts.SetLike(sctx, p.ID, true); err != nil {
		t.Errorf("открытая страница, лайк постороннего: %v", err)
	}

	// Сообщения — только друзьям
	if _, err := e.messages.Send(sctx, owner.ID, ptr("привет"), nil, nil); err == nil {
		t.Error("посторонний написал при «только друзья»")
	}
	if _, err := e.messages.Send(fctx, owner.ID, ptr("привет"), nil, nil); err != nil {
		t.Errorf("друг не смог написать: %v", err)
	}
	if _, err := e.privacy.Save(octx, privacy.Update{Messages: ptr(privacy.Nobody)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.messages.Send(fctx, owner.ID, ptr("ещё"), nil, nil); err == nil {
		t.Error("друг написал при «никто»")
	}

	// Список друзей — никому, кроме самого
	if list, _ := e.friends.Friends(fctx, owner.ID, nil, nil); len(list) != 0 {
		t.Errorf("список друзей виден: %v", ids(list))
	}
	if list, _ := e.friends.Subscribers(sctx, owner.ID, nil, nil); len(list) != 0 {
		t.Errorf("подписчики видны: %v", ids(list))
	}
	if list, _ := e.friends.Friends(octx, owner.ID, nil, nil); len(list) != 1 {
		t.Errorf("свой список друзей: %v", ids(list))
	}

	// «В сети» скрыто: «был недавно»
	if pr, err := e.messages.Presence(fctx, owner.ID); err != nil || !pr.Hidden || pr.LastSeenAt != nil {
		t.Errorf("скрытое присутствие: %+v, %v", pr, err)
	}
	if pr, err := e.messages.Presence(fctx, stranger.ID); err != nil || pr.Hidden {
		t.Errorf("обычное присутствие: %+v, %v", pr, err)
	}
	if !e.privacy.CanWatch(context.Background(), stranger.ID, friendU.ID) || e.privacy.CanWatch(context.Background(), friendU.ID, owner.ID) {
		t.Error("слежение за присутствием")
	}
}
