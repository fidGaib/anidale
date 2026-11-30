package post

import (
	"context"
	"slices"
	"strings"
	"testing"

	"anidale/internal/community"
	"anidale/internal/testenv"
)

// mentionsOf — сколько уведомлений об упоминании получил пользователь и к каким записям.
func (f fixture) mentionsOf(t *testing.T, u testenv.User) []int {
	t.Helper()
	list, err := f.d.Notify.List(testenv.Ctx(t, u), 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	posts := []int{}
	for _, n := range list {
		if n.Type == NotifyMention && n.PostID != nil {
			posts = append(posts, *n.PostID)
		}
	}
	return posts
}

func befriend(t *testing.T, a, b testenv.User) {
	t.Helper()
	_, err := testenv.DB(t).Exec(context.Background(), `
		INSERT INTO "Subscription" ("followerId", "followingId") VALUES ($1, $2), ($2, $1)`, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
}

func addMember(t *testing.T, communityID int, u testenv.User, role string) {
	t.Helper()
	_, err := testenv.DB(t).Exec(context.Background(),
		`INSERT INTO "CommunityMember" ("communityId", "userId", role) VALUES ($1, $2, $3)`, communityID, u.ID, role)
	if err != nil {
		t.Fatal(err)
	}
}

func mentionLogins(list []Mention) map[string]int {
	out := map[string]int{}
	for _, m := range list {
		out[m.Login] = m.User.ID
	}
	return out
}

func TestPostMentions(t *testing.T) {
	f := newFixture(t)
	author := testenv.NewUser(t)
	sakura := testenv.NewUser(t, testenv.Login(uniq("Sakura")))
	naruto := testenv.NewUser(t, testenv.Login(uniq("naruto")))
	ctx := testenv.Ctx(t, author)

	// Логин в любом регистре; себя и несуществующих не уведомляем
	p := f.post(t, ctx, "Смотрим с @"+sakura.Login+" и @"+author.Login+", а @nobody_"+uniq("x")+" не придёт")
	if got := f.mentionsOf(t, sakura); !slices.Equal(got, []int{p.ID}) {
		t.Errorf("упомянутый: %v", got)
	}
	if got := f.mentionsOf(t, author); len(got) != 0 {
		t.Errorf("себя уведомили: %v", got)
	}
	links := mentionLogins(p.Mentions)
	if links[lower(sakura.Login)] != sakura.ID || links[lower(author.Login)] != author.ID || len(links) != 2 {
		t.Errorf("упоминания записи: %+v", p.Mentions)
	}

	// Правка: оставшееся упоминание не уведомляет второй раз, новое — уведомляет
	edited, err := f.s.Edit(ctx, p.ID, "@"+sakura.Login+" и теперь @"+naruto.Login)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, sakura); len(got) != 1 {
		t.Errorf("повторное уведомление при правке: %v", got)
	}
	if got := f.mentionsOf(t, naruto); !slices.Equal(got, []int{p.ID}) {
		t.Errorf("новое упоминание при правке: %v", got)
	}
	if links := mentionLogins(edited.Mentions); len(links) != 2 || links[lower(naruto.Login)] != naruto.ID {
		t.Errorf("упоминания после правки: %+v", edited.Mentions)
	}

	// Убрали и вернули — второй раз не уведомляем; убранное не ссылка
	if edited, err = f.s.Edit(ctx, p.ID, "без упоминаний"); err != nil || len(edited.Mentions) != 0 {
		t.Fatalf("убрали упоминания: %+v, %v", edited, err)
	}
	if _, err := f.s.Edit(ctx, p.ID, "снова @"+naruto.Login); err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, naruto); len(got) != 1 {
		t.Errorf("вернули упоминание — повторное уведомление: %v", got)
	}

	// В ленте и в одной записи упоминания тоже есть; в репосте — у исходной записи
	one, _ := f.s.One(testenv.Guest(t), p.ID)
	if one == nil || mentionLogins(one.Mentions)[lower(naruto.Login)] != naruto.ID {
		t.Errorf("одна запись: %+v", one)
	}
	repost, err := f.s.Repost(testenv.Ctx(t, sakura), p.ID, ptr("репост для @"+author.Login))
	if err != nil {
		t.Fatal(err)
	}
	if mentionLogins(repost.Mentions)[lower(author.Login)] != author.ID ||
		repost.RepostOf == nil || mentionLogins(repost.RepostOf.Mentions)[lower(naruto.Login)] != naruto.ID {
		t.Errorf("репост: %+v / %+v", repost.Mentions, repost.RepostOf)
	}
	if got := f.mentionsOf(t, author); !slices.Equal(got, []int{repost.ID}) {
		t.Errorf("упоминание в репосте: %v", got)
	}
}

// Логин со скобками и точками («Admin[F.I.D.]») упоминается целиком, даже когда за ним запятая;
// у обычного логина знак в конце относится к предложению.
func TestMentionLoginWithPunctuation(t *testing.T) {
	f := newFixture(t)
	author := testenv.NewUser(t)
	admin := testenv.NewUser(t, testenv.Login("Admin["+uniq("F.I.D")+".]"))
	vasya := testenv.NewUser(t, testenv.Login(uniq("vasya")))
	p := f.post(t, testenv.Ctx(t, author), "привет @"+admin.Login+", и @"+vasya.Login+"!")
	links := mentionLogins(p.Mentions)
	if links[strings.ToLower(admin.Login)] != admin.ID || links[strings.ToLower(vasya.Login)] != vasya.ID || len(links) != 2 {
		t.Errorf("упоминания: %+v", p.Mentions)
	}
	for _, u := range []testenv.User{admin, vasya} {
		if got := f.mentionsOf(t, u); !slices.Equal(got, []int{p.ID}) {
			t.Errorf("%s не получил уведомление: %v", u.Login, got)
		}
	}
}

func lower(s string) string { return ParseMarks("@" + s).Mentions[0] }

// uniq — как testenv.Unique, но годится в логин и тег: без пробелов и дефисов.
func uniq(prefix string) string {
	return strings.NewReplacer(" ", "_", "-", "_").Replace(testenv.Unique(prefix))
}

func TestMentionSameLoginPrefersFriend(t *testing.T) {
	f := newFixture(t)
	login := uniq("twin")
	first := testenv.NewUser(t, testenv.Login(login))
	second := testenv.NewUser(t)
	// Тот же логин у второго (логины не уникальны; почта у NewUser — от логина, поэтому меняем после)
	if _, err := testenv.DB(t).Exec(context.Background(), `UPDATE "User" SET login = $1 WHERE id = $2`, login, second.ID); err != nil {
		t.Fatal(err)
	}
	author := testenv.NewUser(t)
	befriend(t, author, second)

	p := f.post(t, testenv.Ctx(t, author), "@"+login)
	if links := mentionLogins(p.Mentions); links[lower(login)] != second.ID {
		t.Errorf("из одинаковых логинов выбран не друг: %+v", p.Mentions)
	}
	if len(f.mentionsOf(t, first)) != 0 || len(f.mentionsOf(t, second)) != 1 {
		t.Error("уведомлён не тот из одинаковых логинов")
	}
}

// Упомянутый, которому запись не видна, уведомления не получает; получает, когда она станет видна.
func TestMentionRespectsAccess(t *testing.T) {
	f := newFixture(t)
	communities := f.d.Communities(t)
	owner, member, outsider, author := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	octx, actx := testenv.Ctx(t, owner), testenv.Ctx(t, author)

	closed, err := communities.Create(octx, testenv.Unique("Закрытый клуб"), nil, nil, closedFlag())
	if err != nil {
		t.Fatal(err)
	}
	addMember(t, closed.ID, member, community.RoleMember)
	secret, err := f.s.Create(octx, CreateInput{Description: "для своих @" + member.Login + " @" + outsider.Login, CommunityID: &closed.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, member); !slices.Equal(got, []int{secret.ID}) {
		t.Errorf("участник закрытого сообщества: %v", got)
	}
	if got := f.mentionsOf(t, outsider); len(got) != 0 {
		t.Errorf("постороннего уведомили о записи закрытого сообщества: %v", got)
	}

	// Комментарий в закрытом сообществе: постороннему тоже нет
	if _, err := f.s.AddComment(octx, secret.ID, "@"+outsider.Login+" смотри", nil); err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, outsider); len(got) != 0 {
		t.Errorf("постороннего уведомили о комментарии закрытого сообщества: %v", got)
	}

	// Предложенная запись: упомянутый узнает после одобрения
	open, err := communities.Create(octx, testenv.Unique("Открытый клуб"), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(actx, open.ID); err != nil {
		t.Fatal(err)
	}
	idea, err := f.s.Create(actx, CreateInput{Description: "идея для @" + outsider.Login, CommunityID: &open.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, outsider); len(got) != 0 {
		t.Errorf("уведомление о предложенной записи до одобрения: %v", got)
	}
	if _, err := f.s.ReviewSuggested(octx, idea.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, outsider); !slices.Equal(got, []int{idea.ID}) {
		t.Errorf("после одобрения: %v", got)
	}

	// Архив: правка архивной записи не уведомляет, возврат из архива — уведомляет
	draft := f.post(t, actx, "черновик")
	if _, err := f.s.Archive(actx, draft.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Edit(actx, draft.ID, "черновик для @"+member.Login); err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, member); slices.Contains(got, draft.ID) {
		t.Errorf("уведомление об архивной записи: %v", got)
	}
	if _, err := f.s.Archive(actx, draft.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, member); !slices.Contains(got, draft.ID) {
		t.Errorf("после возврата из архива: %v", got)
	}
	if _, err := f.s.Archive(actx, draft.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Archive(actx, draft.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := f.mentionsOf(t, member); len(got) != 2 {
		t.Errorf("повторный возврат из архива уведомил снова: %v", got)
	}
}

func TestCommentMentions(t *testing.T) {
	f := newFixture(t)
	author, fan, friend := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	p := f.post(t, testenv.Ctx(t, author), "запись")
	fctx := testenv.Ctx(t, fan)

	c, err := f.s.AddComment(fctx, p.ID, "@"+friend.Login+" и @"+author.Login+" и @"+fan.Login+", гляньте", nil)
	if err != nil {
		t.Fatal(err)
	}
	if links := mentionLogins(c.Mentions); len(links) != 3 || links[lower(friend.Login)] != friend.ID {
		t.Errorf("упоминания нового комментария: %+v", c.Mentions)
	}
	if got := f.mentionsOf(t, friend); !slices.Equal(got, []int{p.ID}) {
		t.Errorf("упомянутый в комментарии: %v", got)
	}
	// Автор записи получает уведомление о комментарии, а не второе — об упоминании; себя не уведомляем
	if got := f.notifications(t, author); !slices.Equal(got, []string{"comment"}) {
		t.Errorf("автор записи: %v", got)
	}
	if got := f.mentionsOf(t, fan); len(got) != 0 {
		t.Errorf("себя уведомили: %v", got)
	}
	list, err := f.s.Comments(testenv.Guest(t), p.ID, 10, 0)
	if err != nil || len(list) != 1 || mentionLogins(list[0].Mentions)[lower(friend.Login)] != friend.ID {
		t.Errorf("комментарии с упоминаниями: %+v, %v", list, err)
	}
}

func TestTagFeed(t *testing.T) {
	f := newFixture(t)
	communities := f.d.Communities(t)
	author, member, outsider := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	actx := testenv.Ctx(t, author)
	tag := uniq("тег")
	other := uniq("другой")

	public := f.post(t, actx, "про #"+tag+" и #"+other)
	upper := f.post(t, actx, "КАПСОМ #"+strings.ToUpper(tag))
	f.post(t, actx, "без тега, но со словом "+tag)
	archived := f.post(t, actx, "#"+tag+" в архив")
	if _, err := f.s.Archive(actx, archived.ID, true); err != nil {
		t.Fatal(err)
	}
	closed, err := communities.Create(actx, testenv.Unique("Закрытое"), nil, nil, closedFlag())
	if err != nil {
		t.Fatal(err)
	}
	addMember(t, closed.ID, member, community.RoleMember)
	secret, err := f.s.Create(actx, CreateInput{Description: "#" + tag + " для своих", CommunityID: &closed.ID})
	if err != nil {
		t.Fatal(err)
	}
	open, err := communities.Create(actx, testenv.Unique("Открытое"), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(testenv.Ctx(t, outsider), open.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(testenv.Ctx(t, outsider), CreateInput{Description: "предлагаю #" + tag, CommunityID: &open.ID}); err != nil {
		t.Fatal(err)
	}

	byTag := func(ctx context.Context, tag string) []int {
		t.Helper()
		list, err := f.s.ByTag(ctx, tag, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		return idsOf(list)
	}
	// Гость и посторонний: без архива, предложенной и закрытого сообщества; регистр и # не важны
	want := []int{upper.ID, public.ID}
	for name, ctx := range map[string]context.Context{"гость": testenv.Guest(t), "посторонний": testenv.Ctx(t, outsider)} {
		if got := byTag(ctx, tag); !slices.Equal(got, want) {
			t.Errorf("%s: %v, ждали %v", name, got, want)
		}
	}
	if got := byTag(testenv.Guest(t), "#"+strings.ToUpper(tag)); !slices.Equal(got, want) {
		t.Errorf("с # и заглавной: %v", got)
	}
	// Участник видит и запись закрытого сообщества; автор — тоже (он администратор)
	if got := byTag(testenv.Ctx(t, member), tag); !slices.Equal(got, []int{secret.ID, upper.ID, public.ID}) {
		t.Errorf("участник: %v", got)
	}
	if got := byTag(actx, tag); slices.Contains(got, archived.ID) {
		t.Errorf("архив в ленте по тегу: %v", got)
	}
	if got := byTag(testenv.Guest(t), "два слова"); len(got) != 0 {
		t.Errorf("не тег: %v", got)
	}
	// Страницы
	if page, _ := f.s.ByTag(testenv.Guest(t), tag, 1, 1); !slices.Equal(idsOf(page), []int{public.ID}) {
		t.Errorf("вторая страница: %v", idsOf(page))
	}

	// Правка меняет теги
	if _, err := f.s.Edit(actx, public.ID, "теперь только #"+other); err != nil {
		t.Fatal(err)
	}
	if got := byTag(testenv.Guest(t), tag); !slices.Equal(got, []int{upper.ID}) {
		t.Errorf("после правки: %v", got)
	}
	if got := byTag(testenv.Guest(t), other); !slices.Equal(got, []int{public.ID}) {
		t.Errorf("второй тег после правки: %v", got)
	}
	// Удалённая запись уходит из ленты по тегу
	if _, err := f.s.Remove(actx, upper.ID); err != nil {
		t.Fatal(err)
	}
	if got := byTag(testenv.Guest(t), tag); len(got) != 0 {
		t.Errorf("после удаления: %v", got)
	}
}

func TestMentionSuggestions(t *testing.T) {
	f := newFixture(t)
	prefix := uniq("sug")
	me := testenv.NewUser(t)
	stranger := testenv.NewUser(t, testenv.Login(prefix+"a"))
	friend := testenv.NewUser(t, testenv.Login(prefix+"zzz_long"))
	following := testenv.NewUser(t, testenv.Login(prefix+"b"))
	testenv.NewUser(t, testenv.Login("x"+prefix)) // не с начала логина
	befriend(t, me, friend)
	if _, err := testenv.DB(t).Exec(context.Background(),
		`INSERT INTO "Subscription" ("followerId", "followingId") VALUES ($1, $2)`, me.ID, following.ID); err != nil {
		t.Fatal(err)
	}
	ctx := testenv.Ctx(t, me)

	got, err := f.s.MentionSuggestions(ctx, "@"+prefix, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int, len(got))
	for i, o := range got {
		ids[i] = o.ID
	}
	if !slices.Equal(ids, []int{friend.ID, following.ID, stranger.ID}) {
		t.Errorf("порядок подсказки: %v, ждали друг, подписка, остальные", ids)
	}
	// Пустой запрос — друзья; % и _ — обычные знаки, не шаблон
	if empty, _ := f.s.MentionSuggestions(ctx, "", nil); len(empty) != 1 || empty[0].ID != friend.ID {
		t.Errorf("пустой запрос: %+v", empty)
	}
	if wild, _ := f.s.MentionSuggestions(ctx, "%", nil); len(wild) != 0 {
		t.Errorf("%% как шаблон: %+v", wild)
	}
	if one, _ := f.s.MentionSuggestions(ctx, prefix, limitOf(1)); len(one) != 1 {
		t.Errorf("limit: %+v", one)
	}
	if _, err := f.s.MentionSuggestions(testenv.Guest(t), prefix, nil); err == nil {
		t.Error("гостю подсказка")
	}
}

func closedFlag() *bool { v := true; return &v }

func limitOf(n int) *int { return &n }
