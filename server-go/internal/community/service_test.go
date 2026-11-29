package community_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"anidale/internal/community"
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

// cleanup — записи, треки и видео сообщества при удалении (их удаляют свои сервисы).
type cleanup struct{ posts, tracks []int }

func (c *cleanup) RemoveForCommunity(_ context.Context, id int) error {
	c.posts = append(c.posts, id)
	return nil
}
func (c *cleanup) RemoveCommunityTracks(_ context.Context, id int) error {
	c.tracks = append(c.tracks, id)
	return nil
}
func (c *cleanup) RemoveFilesIfUnused(context.Context, ...string) {}

type fixture struct {
	d testsvc.Deps
	s *community.Service
	c *cleanup
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	s := d.Communities(t)
	c := &cleanup{}
	s.SetCleanup(community.Cleanup{Posts: c, Tracks: c, Videos: c})
	return fixture{d: d, s: s, c: c}
}

func (f fixture) create(t *testing.T, owner testenv.User, name string, closed bool) *community.Community {
	t.Helper()
	c, err := f.s.Create(testenv.Ctx(t, owner), name, ptr("описание"), nil, &closed)
	if err != nil {
		t.Fatalf("сообщество %q: %v", name, err)
	}
	return c
}

func memberIDs(list []community.Member) []int {
	out := make([]int, len(list))
	for i, m := range list {
		out[i] = m.User.ID
	}
	return out
}

func TestCreateFindList(t *testing.T) {
	f := newFixture(t)
	owner := testenv.NewUser(t)
	ctx := testenv.Ctx(t, owner)

	if _, err := f.s.Create(ctx, "   ", nil, nil, nil); msg(err) != "Введите название сообщества" {
		t.Errorf("без названия: %v", err)
	}
	if _, err := f.s.Create(ctx, strings.Repeat("я", 61), nil, nil, nil); !strings.Contains(msg(err), "Название длиннее") {
		t.Errorf("длинное название: %v", err)
	}
	if _, err := f.s.Create(testenv.Ctx(t, testenv.NewUser(t, testenv.Unverified())), "x", nil, nil, nil); err == nil {
		t.Error("создание без подтверждённой почты")
	}

	name := testenv.Unique("Аниме клуб")
	c := f.create(t, owner, "  "+strings.Replace(name, " ", "   ", 1)+" ", false)
	if c.Name != name || c.OwnerID != owner.ID || c.Role != community.RoleAdmin || c.MembersCount != 1 {
		t.Errorf("созданное: %+v", c)
	}
	got, err := f.s.Find(testenv.Guest(t), c.ID)
	if err != nil || got == nil || got.IsMember || got.Name != c.Name {
		t.Errorf("глазами гостя: %+v, %v", got, err)
	}
	if got, err := f.s.Find(ctx, -1); err != nil || got != nil {
		t.Errorf("несуществующее: %+v, %v", got, err)
	}

	search := strings.ToLower(name)
	list, err := f.s.List(testenv.Guest(t), &search, nil, 10, 0)
	if err != nil || len(list) != 1 || list[0].ID != c.ID {
		t.Errorf("поиск: %d, %v", len(list), err)
	}
	if n, _ := f.s.CountByName(ctx, name); n != 1 {
		t.Errorf("счёт: %d", n)
	}
	if mine, _ := f.s.List(testenv.Guest(t), nil, ptr("mine"), 10, 0); len(mine) != 0 {
		t.Errorf("«мои» у гостя: %d", len(mine))
	}
	if mine, _ := f.s.List(ctx, nil, ptr("managed"), 10, 0); len(mine) < 1 {
		t.Errorf("управляемые: %d", len(mine))
	}
	of, err := f.s.OfUser(ctx, owner.ID, 10)
	if err != nil || of.Total != 1 || len(of.Items) != 1 {
		t.Errorf("сообщества пользователя: %+v, %v", of, err)
	}
}

func TestOpenAndClosedMembership(t *testing.T) {
	f := newFixture(t)
	owner, fan, other := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, fctx := testenv.Ctx(t, owner), testenv.Ctx(t, fan)

	// Открытое: вступил сразу, вышел
	open := f.create(t, owner, "Открытое", false)
	got, err := f.s.Join(fctx, open.ID)
	if err != nil || !got.IsMember || got.MembersCount != 2 {
		t.Fatalf("вступление: %+v, %v", got, err)
	}
	if members, _ := f.s.Members(testenv.Guest(t), open.ID, 10, 0); len(members) != 2 {
		t.Errorf("участники: %v", memberIDs(members))
	}
	if got, err := f.s.Leave(fctx, open.ID); err != nil || got.IsMember {
		t.Errorf("выход: %+v, %v", got, err)
	}
	if _, err := f.s.Leave(octx, open.ID); err == nil {
		t.Error("создатель вышел из своего сообщества")
	}

	// Закрытое: заявка, которую рассматривает администратор
	closed := f.create(t, owner, "Закрытое", true)
	got, err = f.s.Join(fctx, closed.ID)
	if err != nil || got.IsMember {
		t.Fatalf("заявка: %+v, %v", got, err)
	}
	if _, err := f.s.Requests(fctx, closed.ID, 10, 0); err == nil {
		t.Error("заявки видит не модератор")
	}
	reqs, err := f.s.Requests(octx, closed.ID, 10, 0)
	if err != nil || !slices.Equal(memberIDs(reqs), []int{fan.ID}) {
		t.Fatalf("заявки: %v, %v", memberIDs(reqs), err)
	}
	if list, _ := f.d.Notify.List(octx, 10, nil); len(list) == 0 || list[0].Type != "community_request" {
		t.Errorf("админу не пришло уведомление о заявке: %+v", list)
	}
	if _, err := f.s.ResolveRequest(octx, closed.ID, other.ID, true); msg(err) != "Заявка не найдена" {
		t.Errorf("чужая заявка: %v", err)
	}
	if ok, err := f.s.ResolveRequest(octx, closed.ID, fan.ID, true); !ok || err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Find(fctx, closed.ID); !got.IsMember {
		t.Error("принятый не стал участником")
	}

	// Приглашения: в закрытое приглашают только модераторы
	if _, err := f.s.Invite(fctx, closed.ID, other.ID); msg(err) != "В закрытое сообщество приглашают только администраторы" {
		t.Errorf("приглашение участником: %v", err)
	}
	if _, err := f.s.Invite(octx, closed.ID, fan.ID); msg(err) != "Этот человек уже в сообществе" {
		t.Errorf("приглашение участника: %v", err)
	}
	if ok, err := f.s.Invite(octx, closed.ID, other.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if list, _ := f.d.Notify.List(testenv.Ctx(t, other), 10, nil); len(list) != 1 || list[0].Type != "community_invite" {
		t.Errorf("приглашённому: %+v", list)
	}
}

func TestRolesAndBans(t *testing.T) {
	f := newFixture(t)
	owner, mod, member, troll := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, modctx := testenv.Ctx(t, owner), testenv.Ctx(t, mod)
	c := f.create(t, owner, "С ролями", false)
	for _, u := range []testenv.User{mod, member, troll} {
		if _, err := f.s.Join(testenv.Ctx(t, u), c.ID); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := f.s.SetRole(octx, c.ID, mod.ID, "царь"); msg(err) != "Неизвестная роль" {
		t.Errorf("неизвестная роль: %v", err)
	}
	if _, err := f.s.SetRole(modctx, c.ID, member.ID, community.RoleEditor); err == nil {
		t.Error("участник раздаёт роли")
	}
	if _, err := f.s.SetRole(octx, c.ID, owner.ID, community.RoleMember); msg(err) != "Права создателя изменить нельзя" {
		t.Errorf("роль создателя: %v", err)
	}
	if _, err := f.s.SetRole(octx, c.ID, testenv.NewUser(t).ID, community.RoleEditor); msg(err) != "Пользователь не состоит в сообществе" {
		t.Errorf("роль не участнику: %v", err)
	}
	if ok, err := f.s.SetRole(octx, c.ID, mod.ID, community.RoleModerator); !ok || err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.d.Access.CanModerate(context.Background(), c.ID, mod.ID); !ok {
		t.Error("модератор не может модерировать")
	}
	if ok, _ := f.d.Access.CanPublish(context.Background(), c.ID, mod.ID); ok {
		t.Error("модератор публикует от имени сообщества")
	}

	// Бан: модератор банит участника, но не создателя и не равного
	if _, err := f.s.Ban(modctx, c.ID, owner.ID, nil); msg(err) != "Создателя нельзя заблокировать" {
		t.Errorf("бан создателя: %v", err)
	}
	if ok, err := f.s.Ban(modctx, c.ID, troll.ID, ptr("  флуд  ")); !ok || err != nil {
		t.Fatal(err)
	}
	bans, err := f.s.Bans(modctx, c.ID, 10, 0)
	if err != nil || len(bans) != 1 || bans[0].User.ID != troll.ID || bans[0].Reason != "флуд" {
		t.Errorf("чёрный список: %+v, %v", bans, err)
	}
	if got, _ := f.s.Find(testenv.Ctx(t, troll), c.ID); got.IsMember {
		t.Error("забаненный остался участником")
	}
	if _, err := f.s.Join(testenv.Ctx(t, troll), c.ID); msg(err) != "Вы в чёрном списке этого сообщества" {
		t.Errorf("забаненный вступил: %v", err)
	}
	if _, err := f.s.Unban(modctx, c.ID, troll.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Join(testenv.Ctx(t, troll), c.ID); err != nil {
		t.Errorf("после разбана: %v", err)
	}
	if _, err := f.s.Ban(testenv.Ctx(t, member), c.ID, troll.ID, nil); err == nil {
		t.Error("участник банит")
	}
}

func TestUpdateLinksContactsRemove(t *testing.T) {
	f := newFixture(t)
	owner, member := testenv.NewUser(t), testenv.NewUser(t)
	octx := testenv.Ctx(t, owner)
	c := f.create(t, owner, "Настройки", false)
	if _, err := f.s.Join(testenv.Ctx(t, member), c.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.s.Update(testenv.Ctx(t, member), c.ID, community.UpdateInput{Name: ptr("захват")}); err == nil {
		t.Error("участник меняет настройки")
	}
	got, err := f.s.Update(octx, c.ID, community.UpdateInput{Name: ptr("Новое имя"), Status: ptr("статус")})
	if err != nil || got.Name != "Новое имя" {
		t.Fatalf("настройки: %+v, %v", got, err)
	}

	got, err = f.s.SetLinks(octx, c.ID, []community.LinkInput{{Title: "Сайт", URL: "anidale.ru"}})
	if err != nil || len(got.Links) != 1 {
		t.Fatalf("ссылки: %+v, %v", got, err)
	}
	if _, err := f.s.SetContacts(octx, c.ID, []community.ContactInput{{UserID: testenv.NewUser(t).ID}}); msg(err) !=
		"Контактами могут быть только участники сообщества" {
		t.Errorf("контакт не участник: %v", err)
	}
	got, err = f.s.SetContacts(octx, c.ID, []community.ContactInput{{UserID: member.ID, Position: ptr("редактор")}})
	if err != nil || len(got.Contacts) != 1 {
		t.Fatalf("контакты: %+v, %v", got, err)
	}

	// Удаляет только создатель; записи и треки сообщества уходят своим сервисам
	if _, err := f.s.Remove(testenv.Ctx(t, member), c.ID); err == nil {
		t.Error("участник удалил сообщество")
	}
	if ok, err := f.s.Remove(octx, c.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Find(octx, c.ID); got != nil {
		t.Error("сообщество не удалено")
	}
	if !slices.Equal(f.c.tracks, []int{c.ID}) {
		t.Errorf("треки сообщества: %v", f.c.tracks)
	}
}

func TestDiscussions(t *testing.T) {
	f := newFixture(t)
	owner, member, outsider := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)
	c := f.create(t, owner, "Обсуждения", false)
	if _, err := f.s.Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.s.CreateTopic(mctx, c.ID, "  ", "текст"); err == nil {
		t.Error("тема без названия")
	}
	topic, err := f.s.CreateTopic(mctx, c.ID, "Лучшее аниме сезона", "Пишите свои варианты")
	if err != nil || topic.MessagesCount != 1 || topic.Author.ID != member.ID {
		t.Fatalf("тема: %+v, %v", topic, err)
	}
	reply, err := f.s.AddMessage(octx, topic.ID, "Фрирен, конечно")
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := f.s.Messages(testenv.Guest(t), topic.ID, 10, 0)
	if err != nil || len(msgs) != 2 {
		t.Errorf("сообщения: %d, %v", len(msgs), err)
	}
	if topics, _ := f.s.Topics(testenv.Guest(t), c.ID, 10, 0); len(topics) != 1 || topics[0].MessagesCount != 2 {
		t.Errorf("темы: %+v", topics)
	}

	// Закрытая тема: писать нельзя
	if _, err := f.s.SetTopicFlags(mctx, topic.ID, nil, ptr(true)); err == nil {
		t.Error("участник закрыл тему")
	}
	if _, err := f.s.SetTopicFlags(octx, topic.ID, ptr(true), ptr(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AddMessage(mctx, topic.ID, "ещё"); msg(err) != "Тема закрыта" {
		t.Errorf("сообщение в закрытую тему: %v", err)
	}

	// Удалить сообщение может автор или модератор, но не посторонний
	if _, err := f.s.RemoveMessage(testenv.Ctx(t, outsider), reply.ID); err == nil {
		t.Error("посторонний удалил сообщение")
	}
	if ok, err := f.s.RemoveMessage(octx, reply.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.RemoveMessage(octx, reply.ID); msg(err) != "Сообщение не найдено" {
		t.Errorf("повторное удаление: %v", err)
	}
	if ok, err := f.s.RemoveTopic(octx, topic.ID); !ok || err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Topic(octx, topic.ID); got != nil {
		t.Error("тема не удалена")
	}
}
