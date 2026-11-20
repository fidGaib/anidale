// Package friend — друзья и подписки.
package friend

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"anidale/internal/friend/frienddb"
	"anidale/internal/platform/apperr"
	"anidale/internal/user"
)

// Статус отношений просматривающего с профилем.
const (
	StatusNone       = "NONE"
	StatusFriend     = "FRIEND"
	StatusSubscribed = "SUBSCRIBED"
	StatusSubscriber = "SUBSCRIBER"
)

// State — статус и публичные счётчики профиля (тип FriendState).
type State struct {
	Status             string
	FriendsCount       int
	SubscribersCount   int
	SubscriptionsCount int
}

type Service struct {
	q     *frienddb.Queries
	users *user.Service
	rdb   *redis.Client
}

func NewService(pool *pgxpool.Pool, rdb *redis.Client, users *user.Service) *Service {
	return &Service{q: frienddb.New(pool), users: users, rdb: rdb}
}

func page(limit, offset *int) (take, skip int) {
	take = 50
	if limit != nil {
		take = *limit
	}
	if offset != nil {
		skip = max(*offset, 0)
	}
	return min(max(take, 1), 100), skip
}

// State — статус зрителя относительно профиля id и счётчики профиля.
func (s *Service) State(ctx context.Context, id int) (State, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return State{}, err
	}
	counts, err := s.q.Counts(ctx, id)
	if err != nil {
		return State{}, err
	}
	state := State{Status: StatusNone, FriendsCount: counts.Friends, SubscribersCount: counts.Subscribers,
		SubscriptionsCount: counts.Subscriptions}
	viewer := s.users.OptionalID(ctx)
	if viewer == 0 || viewer == id {
		return state, nil
	}
	rel, err := s.q.Relation(ctx, frienddb.RelationParams{Viewer: viewer, Target: id})
	if err != nil {
		return State{}, err
	}
	switch {
	case rel.Forward && rel.Backward:
		state.Status = StatusFriend
	case rel.Forward:
		state.Status = StatusSubscribed
	case rel.Backward:
		state.Status = StatusSubscriber
	}
	return state, nil
}

func (s *Service) Friends(ctx context.Context, id int, limit, offset *int) ([]user.Profile, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	ids, err := s.q.Friends(ctx, frienddb.FriendsParams{FollowerId: id, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	return s.users.ProfilesByIDs(ctx, ids)
}

// Subscriptions — на кого подписан человек, не считая друзей.
func (s *Service) Subscriptions(ctx context.Context, id int, limit, offset *int) ([]user.Profile, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	ids, err := s.q.Subscriptions(ctx, frienddb.SubscriptionsParams{FollowerId: id, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	return s.users.ProfilesByIDs(ctx, ids)
}

func (s *Service) Subscribers(ctx context.Context, id int, limit, offset *int) ([]user.Profile, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	ids, err := s.q.Subscribers(ctx, frienddb.SubscribersParams{FollowingId: id, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	return s.users.ProfilesByIDs(ctx, ids)
}

// FriendsOnline — друзья, у которых сейчас открыто подключение (среди последних 200 друзей).
func (s *Service) FriendsOnline(ctx context.Context, id int, limit *int) ([]user.Profile, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return nil, err
	}
	ids, err := s.q.Friends(ctx, frienddb.FriendsParams{FollowerId: id, Skip: 0, Take: 200})
	if err != nil {
		return nil, err
	}
	take, _ := page(limit, nil)
	online := make([]int, 0, take)
	for _, friendID := range s.online(ctx, ids) {
		if len(online) == take {
			break
		}
		online = append(online, friendID)
	}
	return s.users.ProfilesByIDs(ctx, online)
}

// online — кто из списка в сети. Присутствие ведёт реалтайм-часть сервера в Redis:
// у каждого пользователя набор подключений со сроком годности. Без Redis — никого.
func (s *Service) online(ctx context.Context, ids []int) []int {
	if s.rdb == nil || len(ids) == 0 {
		return nil
	}
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	pipe := s.rdb.Pipeline()
	cards := make([]*redis.IntCmd, len(ids))
	for i, id := range ids {
		key := "anidale:presence:" + strconv.Itoa(id)
		pipe.ZRemRangeByScore(ctx, key, "-inf", now)
		cards[i] = pipe.ZCard(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil && err != redis.Nil {
		return nil
	}
	var result []int
	for i, card := range cards {
		if card.Val() > 0 {
			result = append(result, ids[i])
		}
	}
	return result
}

func (s *Service) Subscribe(ctx context.Context, target int) (State, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return State{}, err
	}
	if sess.ID == target {
		return State{}, apperr.New("Нельзя подписаться на себя")
	}
	if err := s.users.AssertExists(ctx, target); err != nil {
		return State{}, err
	}
	if err := s.q.Subscribe(ctx, frienddb.SubscribeParams{FollowerId: sess.ID, FollowingId: target}); err != nil {
		return State{}, err
	}
	return s.State(ctx, target)
}

func (s *Service) Unsubscribe(ctx context.Context, target int) (State, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return State{}, err
	}
	if err := s.users.AssertExists(ctx, target); err != nil {
		return State{}, err
	}
	if err := s.q.Unsubscribe(ctx, frienddb.UnsubscribeParams{FollowerId: sess.ID, FollowingId: target}); err != nil {
		return State{}, err
	}
	return s.State(ctx, target)
}
