package friend

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
	"anidale/internal/user"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

func ids(list []user.Profile) []int {
	out := make([]int, len(list))
	for i, p := range list {
		out[i] = p.ID
	}
	return out
}

func TestSubscribeBecomesFriendship(t *testing.T) {
	d := testsvc.New(t)
	s := NewService(testenv.DB(t), d.Redis, d.Users)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)

	if _, err := s.Subscribe(actx, a.ID); err == nil {
		t.Error("подписка на себя принята")
	}
	if _, err := s.Subscribe(actx, -1); err == nil {
		t.Error("подписка на несуществующего принята")
	}
	if _, err := s.Subscribe(testenv.Guest(t), b.ID); err == nil {
		t.Error("гость подписался")
	}

	// a подписан на b: у a — SUBSCRIBED, у b — SUBSCRIBER
	st, err := s.Subscribe(actx, b.ID)
	if err != nil || st.Status != StatusSubscribed || st.SubscribersCount != 1 || st.FriendsCount != 0 {
		t.Fatalf("после подписки: %+v, %v", st, err)
	}
	// Повторная подписка ничего не ломает
	if st, err := s.Subscribe(actx, b.ID); err != nil || st.SubscribersCount != 1 {
		t.Errorf("повторная подписка: %+v, %v", st, err)
	}
	if st, _ := s.State(bctx, a.ID); st.Status != StatusSubscriber || st.SubscriptionsCount != 1 {
		t.Errorf("со стороны b: %+v", st)
	}
	if list, _ := s.Subscriptions(actx, a.ID, nil, nil); len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("подписки a: %v", ids(list))
	}
	if list, _ := s.Subscribers(actx, b.ID, nil, nil); len(list) != 1 || list[0].ID != a.ID {
		t.Errorf("подписчики b: %v", ids(list))
	}

	// Встречная подписка — дружба; друзья не считаются подписками
	st, err = s.Subscribe(bctx, a.ID)
	if err != nil || st.Status != StatusFriend || st.FriendsCount != 1 {
		t.Fatalf("встречная подписка: %+v, %v", st, err)
	}
	if list, _ := s.Friends(actx, a.ID, nil, nil); len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("друзья a: %v", ids(list))
	}
	if list, _ := s.Subscriptions(actx, a.ID, nil, nil); len(list) != 0 {
		t.Errorf("друг остался в подписках: %v", ids(list))
	}
	// Гость видит счётчики без статуса
	if st, _ := s.State(testenv.Guest(t), a.ID); st.Status != StatusNone || st.FriendsCount != 1 {
		t.Errorf("гость: %+v", st)
	}

	// Отписка возвращает в подписчики
	st, err = s.Unsubscribe(actx, b.ID)
	if err != nil || st.Status != StatusSubscriber || st.FriendsCount != 0 {
		t.Errorf("после отписки: %+v, %v", st, err)
	}
	if _, err := s.Friends(actx, -1, nil, nil); err == nil {
		t.Error("друзья несуществующего")
	}
}

func TestPaging(t *testing.T) {
	d := testsvc.New(t)
	s := NewService(testenv.DB(t), d.Redis, d.Users)
	star := testenv.NewUser(t)
	for range 5 {
		fan := testenv.NewUser(t)
		if _, err := s.Subscribe(testenv.Ctx(t, fan), star.ID); err != nil {
			t.Fatal(err)
		}
	}
	two, three := 2, 3
	first, _ := s.Subscribers(testenv.Guest(t), star.ID, &two, nil)
	rest, _ := s.Subscribers(testenv.Guest(t), star.ID, &two, &three)
	if len(first) != 2 || len(rest) != 2 {
		t.Errorf("страницы: %d и %d", len(first), len(rest))
	}
	zero, huge := 0, 1000
	if take, _ := page(&zero, nil); take != 1 {
		t.Errorf("limit 0 → %d", take)
	}
	if take, _ := page(&huge, nil); take != 100 {
		t.Errorf("limit 1000 → %d", take)
	}
	neg := -10
	if _, skip := page(nil, &neg); skip != 0 {
		t.Errorf("offset -10 → %d", skip)
	}
}

func TestFriendsOnline(t *testing.T) {
	d := testsvc.New(t)
	s := NewService(testenv.DB(t), d.Redis, d.Users)
	me := testenv.NewUser(t)
	on, off, gone := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	for _, f := range []testenv.User{on, off, gone} {
		if _, err := s.Subscribe(testenv.Ctx(t, me), f.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Subscribe(testenv.Ctx(t, f), me.ID); err != nil {
			t.Fatal(err)
		}
	}
	// Присутствие — набор подключений с временем, до которого оно живо
	ctx := context.Background()
	future := float64(time.Now().Add(time.Minute).UnixMilli())
	past := float64(time.Now().Add(-time.Minute).UnixMilli())
	d.Redis.ZAdd(ctx, "anidale:presence:"+strconv.Itoa(on.ID), redisZ(future, "conn1"))
	d.Redis.ZAdd(ctx, "anidale:presence:"+strconv.Itoa(gone.ID), redisZ(past, "conn2"))

	list, err := s.FriendsOnline(testenv.Ctx(t, me), me.ID, nil)
	if err != nil || len(list) != 1 || list[0].ID != on.ID {
		t.Errorf("в сети: %v, %v", ids(list), err)
	}
	// Без Redis в сети никого
	if list, _ := NewService(testenv.DB(t), nil, d.Users).FriendsOnline(testenv.Guest(t), me.ID, nil); len(list) != 0 {
		t.Errorf("без Redis: %v", ids(list))
	}
}

func redisZ(score float64, member string) redis.Z { return redis.Z{Score: score, Member: member} }
