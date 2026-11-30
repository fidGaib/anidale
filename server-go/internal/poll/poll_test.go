// Тесты в отдельном пакете: записи с опросами создаёт модуль post, а он сам зависит от poll.
package poll_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"anidale/internal/platform/apperr"
	"anidale/internal/poll"
	"anidale/internal/post"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

type fixture struct {
	posts *post.Service
	polls *poll.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	pool := testenv.DB(t)
	posts := post.NewService(pool, d.Users, d.Access, d.Notify, d.Limiter, d.Files, post.Attachments{}, testenv.Log())
	posts.SetRealtime(d.Hub)
	polls := poll.NewService(pool, d.Users, d.Limiter)
	polls.SetRealtime(d.Hub)
	polls.SetPosts(posts)
	posts.SetPolls(polls)
	return fixture{posts: posts, polls: polls}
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

func (f fixture) create(t *testing.T, ctx context.Context, in poll.Input) *post.Post {
	t.Helper()
	p, err := f.posts.Create(ctx, post.CreateInput{Poll: &in})
	if err != nil {
		t.Fatalf("запись с опросом: %v", err)
	}
	if p.Poll == nil {
		t.Fatal("у записи нет опроса")
	}
	return p
}

// reload — опрос глазами пользователя после перечитывания записи.
func (f fixture) reload(t *testing.T, ctx context.Context, postID int) *poll.Poll {
	t.Helper()
	p, err := f.posts.One(ctx, postID)
	if err != nil || p == nil || p.Poll == nil {
		t.Fatalf("запись %d: %+v, %v", postID, p, err)
	}
	return p.Poll
}

func votes(p *poll.Poll) []int {
	out := make([]int, len(p.Options))
	for i, o := range p.Options {
		out[i] = o.Votes
	}
	return out
}

func TestCreateValidation(t *testing.T) {
	f := newFixture(t)
	ctx := testenv.Ctx(t, testenv.NewUser(t))
	past := time.Now().Add(-time.Hour)
	cases := map[string]poll.Input{
		"Напишите вопрос опроса":                   {Question: "  ", Options: []string{"а", "б"}},
		"В опросе нужно хотя бы 2 варианта ответа": {Question: "?", Options: []string{"а", "   "}},
		"В опросе не больше 10 вариантов ответа":   {Question: "?", Options: strings.Split("1 2 3 4 5 6 7 8 9 10 11", " ")},
		"Дата окончания опроса уже прошла":         {Question: "?", Options: []string{"а", "б"}, EndsAt: &past},
	}
	for want, in := range cases {
		if _, err := f.posts.Create(ctx, post.CreateInput{Poll: &in}); msg(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}

	ends := time.Now().Add(24 * time.Hour)
	p := f.create(t, ctx, poll.Input{Question: "  Лучшее аниме?  ", Options: []string{" Ева ", "", "Бибоп", "Гинтама"},
		Multiple: true, Anonymous: true, EndsAt: &ends})
	got := p.Poll
	if p.Description != "" || got.Question != "Лучшее аниме?" || !got.Multiple || !got.Anonymous || got.Closed ||
		got.EndsAt == nil || got.VotersCount != 0 || len(got.MyVotes) != 0 {
		t.Errorf("опрос: %+v", got)
	}
	texts := []string{}
	for _, o := range got.Options {
		texts = append(texts, o.Text)
	}
	if !slices.Equal(texts, []string{"Ева", "Бибоп", "Гинтама"}) {
		t.Errorf("варианты: %v", texts)
	}
	// Запись только с опросом можно оставить без текста и при правке
	if _, err := f.posts.Edit(ctx, p.ID, ""); err != nil {
		t.Errorf("правка записи с опросом: %v", err)
	}
}

func TestVoteSingle(t *testing.T) {
	f := newFixture(t)
	author, voter, other := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	p := f.create(t, testenv.Ctx(t, author), poll.Input{Question: "Кто?", Options: []string{"А", "Б", "В"}})
	opts := p.Poll.Options
	ctx := testenv.Ctx(t, voter)

	if _, err := f.polls.Vote(testenv.Guest(t), p.Poll.ID, []int{opts[0].ID}); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("гость: %v", err)
	}
	if _, err := f.polls.Vote(ctx, p.Poll.ID, nil); msg(err) != "Выберите вариант ответа" {
		t.Errorf("без варианта: %v", err)
	}
	if _, err := f.polls.Vote(ctx, p.Poll.ID, []int{opts[0].ID, opts[1].ID}); msg(err) !=
		"В этом опросе можно выбрать только один вариант" {
		t.Errorf("два варианта в простом опросе: %v", err)
	}
	foreign := f.create(t, testenv.Ctx(t, author), poll.Input{Question: "?", Options: []string{"x", "y"}})
	if _, err := f.polls.Vote(ctx, p.Poll.ID, []int{foreign.Poll.Options[0].ID}); msg(err) != "Такого варианта нет в опросе" {
		t.Errorf("вариант чужого опроса: %v", err)
	}
	if _, err := f.polls.Vote(ctx, 999999, []int{opts[0].ID}); msg(err) != "Опрос не найден" {
		t.Errorf("нет опроса: %v", err)
	}

	res, err := f.polls.Vote(ctx, p.Poll.ID, []int{opts[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if res.VotersCount != 1 || !slices.Equal(res.MyVotes, []int{opts[1].ID}) || !slices.Equal(votes(res), []int{0, 1, 0}) {
		t.Errorf("после голоса: %+v", res)
	}
	// Повтор — отказ, голос не удваивается
	if _, err := f.polls.Vote(ctx, p.Poll.ID, []int{opts[2].ID}); msg(err) != "Вы уже проголосовали в этом опросе" {
		t.Errorf("повторный голос: %v", err)
	}
	if _, err := f.polls.Vote(testenv.Ctx(t, other), p.Poll.ID, []int{opts[1].ID}); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(t, ctx, p.ID); got.VotersCount != 2 || !slices.Equal(votes(got), []int{0, 2, 0}) ||
		!slices.Equal(got.MyVotes, []int{opts[1].ID}) {
		t.Errorf("итоги: %+v", got)
	}
	// Гость видит итоги без своего выбора
	if got := f.reload(t, testenv.Guest(t), p.ID); got.VotersCount != 2 || len(got.MyVotes) != 0 {
		t.Errorf("итоги для гостя: %+v", got)
	}

	// Открытый опрос: список проголосовавших
	voters, err := f.polls.Voters(testenv.Guest(t), opts[1].ID, 10, 0)
	if err != nil || len(voters) != 2 {
		t.Errorf("проголосовавшие: %+v, %v", voters, err)
	}

	// Отмена и новый голос
	if _, err := f.polls.Retract(testenv.Ctx(t, author), p.Poll.ID); msg(err) != "Вы не голосовали в этом опросе" {
		t.Errorf("отмена без голоса: %v", err)
	}
	res, err = f.polls.Retract(ctx, p.Poll.ID)
	if err != nil || res.VotersCount != 1 || len(res.MyVotes) != 0 || !slices.Equal(votes(res), []int{0, 1, 0}) {
		t.Fatalf("после отмены: %+v, %v", res, err)
	}
	if res, err = f.polls.Vote(ctx, p.Poll.ID, []int{opts[0].ID}); err != nil || !slices.Equal(votes(res), []int{1, 1, 0}) {
		t.Errorf("новый голос: %+v, %v", res, err)
	}
}

func TestVoteMultipleAndAnonymous(t *testing.T) {
	f := newFixture(t)
	author, voter := testenv.NewUser(t), testenv.NewUser(t)
	p := f.create(t, testenv.Ctx(t, author), poll.Input{Question: "Что смотрим?", Options: []string{"А", "Б", "В"},
		Multiple: true, Anonymous: true})
	opts := p.Poll.Options
	ctx := testenv.Ctx(t, voter)

	// Повторы в наборе схлопываются
	res, err := f.polls.Vote(ctx, p.Poll.ID, []int{opts[2].ID, opts[0].ID, opts[2].ID})
	if err != nil {
		t.Fatal(err)
	}
	want := []int{opts[0].ID, opts[2].ID}
	slices.Sort(want)
	if res.VotersCount != 1 || !slices.Equal(res.MyVotes, want) || !slices.Equal(votes(res), []int{1, 0, 1}) {
		t.Errorf("несколько ответов: %+v", res)
	}
	if _, err := f.polls.Vote(ctx, p.Poll.ID, []int{opts[1].ID}); msg(err) != "Вы уже проголосовали в этом опросе" {
		t.Errorf("добавить вариант к голосу: %v", err)
	}
	if _, err := f.polls.Voters(ctx, opts[0].ID, 10, 0); msg(err) != "Опрос анонимный" {
		t.Errorf("проголосовавшие в анонимном: %v", err)
	}
}

func TestClosedPoll(t *testing.T) {
	f := newFixture(t)
	author, voter := testenv.NewUser(t), testenv.NewUser(t)
	ends := time.Now().Add(time.Hour)
	p := f.create(t, testenv.Ctx(t, author), poll.Input{Question: "?", Options: []string{"А", "Б"}, EndsAt: &ends})
	ctx := testenv.Ctx(t, voter)
	if _, err := f.polls.Vote(ctx, p.Poll.ID, []int{p.Poll.Options[0].ID}); err != nil {
		t.Fatal(err)
	}
	// Срок вышел
	if _, err := testenv.DB(t).Exec(context.Background(),
		`UPDATE "Poll" SET "endsAt" = now() - interval '1 minute' WHERE id = $1`, p.Poll.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(t, ctx, p.ID); !got.Closed || got.VotersCount != 1 {
		t.Errorf("закрытый опрос: %+v", got)
	}
	if _, err := f.polls.Vote(testenv.Ctx(t, author), p.Poll.ID, []int{p.Poll.Options[1].ID}); msg(err) != "Опрос завершён" {
		t.Errorf("голос в закрытом: %v", err)
	}
	if _, err := f.polls.Retract(ctx, p.Poll.ID); msg(err) != "Опрос завершён" {
		t.Errorf("отмена в закрытом: %v", err)
	}
}

func TestNoAccessToPost(t *testing.T) {
	f := newFixture(t)
	author, voter := testenv.NewUser(t), testenv.NewUser(t)
	actx := testenv.Ctx(t, author)
	p := f.create(t, actx, poll.Input{Question: "?", Options: []string{"А", "Б"}})
	if _, err := f.posts.Archive(actx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	ctx := testenv.Ctx(t, voter)
	if _, err := f.polls.Vote(ctx, p.Poll.ID, []int{p.Poll.Options[0].ID}); msg(err) != "Опрос не найден" {
		t.Errorf("голос в скрытой записи: %v", err)
	}
	if _, err := f.polls.Voters(ctx, p.Poll.Options[0].ID, 10, 0); msg(err) != "Опрос не найден" {
		t.Errorf("проголосовавшие скрытой записи: %v", err)
	}
	// Автор свою архивную запись видит и голосовать может
	if _, err := f.polls.Vote(actx, p.Poll.ID, []int{p.Poll.Options[0].ID}); err != nil {
		t.Errorf("голос автора: %v", err)
	}
}

// Одновременные голоса одного человека: проходит ровно один, база не даёт второго бюллетеня.
func TestConcurrentVotes(t *testing.T) {
	f := newFixture(t)
	author, voter := testenv.NewUser(t), testenv.NewUser(t)
	p := f.create(t, testenv.Ctx(t, author), poll.Input{Question: "?", Options: []string{"А", "Б"}, Multiple: true})
	ctx := testenv.Ctx(t, voter)
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() {
			_, errs[i] = f.polls.Vote(ctx, p.Poll.ID, []int{p.Poll.Options[i%2].ID})
		})
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case msg(err) != "Вы уже проголосовали в этом опросе":
			t.Errorf("ошибка голоса: %v", err)
		}
	}
	got := f.reload(t, ctx, p.ID)
	if ok != 1 || got.VotersCount != 1 || len(got.MyVotes) != 1 {
		t.Errorf("прошло %d голосов, итоги %+v", ok, got)
	}
}
