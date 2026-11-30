// Package poll — опросы в записях: варианты, голоса, отмена голоса, списки проголосовавших.
// Запись с опросом создаёт модуль записей (опрос пишется в той же транзакции), видимость записи
// для голосования и списков проверяет тоже он — через интерфейс Posts.
package poll

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/poll/polldb"
	"anidale/internal/realtime"
	"anidale/internal/user"
)

const (
	MinOptions  = 2
	MaxOptions  = 10
	maxQuestion = 255
	maxOption   = 100
	// maxDuration — дальше этой даты опрос не планируется.
	maxDuration = 366 * 24 * time.Hour
	maxVoters   = 50
)

var errNotFound = apperr.New("Опрос не найден")

// Input — опрос новой записи.
type Input struct {
	Question  string
	Options   []string
	Anonymous bool
	Multiple  bool
	EndsAt    *time.Time
}

// Poll — опрос с итогами (тип Poll в схеме).
type Poll struct {
	ID          int        `json:"id"`
	PostID      int        `json:"postId"`
	Question    string     `json:"question"`
	Anonymous   bool       `json:"anonymous"`
	Multiple    bool       `json:"multiple"`
	EndsAt      *time.Time `json:"endsAt"`
	Closed      bool       `json:"closed"`
	VotersCount int        `json:"votersCount"`
	// MyVotes — варианты, выбранные просматривающим; пусто — не голосовал (или гость).
	MyVotes []int    `json:"myVotes"`
	Options []Option `json:"options"`
}

// Option — вариант ответа и число голосов за него.
type Option struct {
	ID    int    `json:"id"`
	Text  string `json:"text"`
	Votes int    `json:"votes"`
}

// Posts — видимость записи (модуль записей): голосовать и смотреть голоса может тот, кому видна запись.
type Posts interface {
	CanSee(ctx context.Context, id, viewer int) (bool, error)
}

type Service struct {
	q       *polldb.Queries
	db      *pgxpool.Pool
	users   *user.Service
	limiter *ratelimit.Limiter
	posts   Posts
	hub     *realtime.Hub
}

func NewService(pool *pgxpool.Pool, users *user.Service, limiter *ratelimit.Limiter) *Service {
	return &Service{q: polldb.New(pool), db: pool, users: users, limiter: limiter}
}

// SetPosts подключает проверку видимости записей (модуль записей создаётся после опросов).
func (s *Service) SetPosts(posts Posts) { s.posts = posts }

// SetRealtime подключает рассылку итогов голосования.
func (s *Service) SetRealtime(hub *realtime.Hub) { s.hub = hub }

// Normalize проверяет опрос новой записи и убирает пробелы и пустые варианты.
func Normalize(in Input, now time.Time) (Input, error) {
	out := Input{Question: strings.TrimSpace(in.Question), Anonymous: in.Anonymous, Multiple: in.Multiple}
	if out.Question == "" {
		return out, apperr.New("Напишите вопрос опроса")
	}
	if utf8.RuneCountInString(out.Question) > maxQuestion {
		return out, apperr.New(fmt.Sprintf("Вопрос длиннее %d символов", maxQuestion))
	}
	for _, o := range in.Options {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if utf8.RuneCountInString(o) > maxOption {
			return out, apperr.New(fmt.Sprintf("Вариант ответа длиннее %d символов", maxOption))
		}
		out.Options = append(out.Options, o)
	}
	if len(out.Options) < MinOptions {
		return out, apperr.New(fmt.Sprintf("В опросе нужно хотя бы %d варианта ответа", MinOptions))
	}
	if len(out.Options) > MaxOptions {
		return out, apperr.New(fmt.Sprintf("В опросе не больше %d вариантов ответа", MaxOptions))
	}
	if in.EndsAt != nil {
		ends := in.EndsAt.UTC().Truncate(time.Millisecond)
		if !ends.After(now) {
			return out, apperr.New("Дата окончания опроса уже прошла")
		}
		if ends.After(now.Add(maxDuration)) {
			return out, apperr.New("Опрос можно провести не дольше года")
		}
		out.EndsAt = &ends
	}
	return out, nil
}

// InsertTx сохраняет уже проверенный (Normalize) опрос записи в транзакции создания записи.
func (s *Service) InsertTx(ctx context.Context, tx pgx.Tx, postID int, in Input) error {
	q := s.q.WithTx(tx)
	id, err := q.InsertPoll(ctx, polldb.InsertPollParams{PostID: postID, Question: in.Question, Anonymous: in.Anonymous,
		Multiple: in.Multiple, EndsAt: in.EndsAt})
	if err != nil {
		return err
	}
	for i, text := range in.Options {
		if err := q.InsertOption(ctx, polldb.InsertOptionParams{PollID: id, Position: i, Text: text}); err != nil {
			return err
		}
	}
	return nil
}

// ForPosts — опросы записей (по id записи) с итогами и выбором просматривающего (0 — гость).
// Видимость записей проверил вызывающий.
func (s *Service) ForPosts(ctx context.Context, postIDs []int, viewer int) (map[int]*Poll, error) {
	result := map[int]*Poll{}
	if len(postIDs) == 0 {
		return result, nil
	}
	rows, err := s.q.PollsByPosts(ctx, postIDs)
	if err != nil || len(rows) == 0 {
		return result, err
	}
	now := time.Now().UTC()
	byID := make(map[int]*Poll, len(rows))
	pollIDs := make([]int, 0, len(rows))
	for _, r := range rows {
		p := &Poll{ID: r.ID, PostID: r.PostId, Question: r.Question, Anonymous: r.Anonymous, Multiple: r.Multiple,
			EndsAt: r.EndsAt, Closed: closed(r.EndsAt, now), VotersCount: r.Voters, MyVotes: []int{}, Options: []Option{}}
		byID[r.ID] = p
		result[r.PostId] = p
		pollIDs = append(pollIDs, r.ID)
	}
	options, err := s.q.OptionsOf(ctx, pollIDs)
	if err != nil {
		return nil, err
	}
	for _, o := range options {
		if p := byID[o.PollId]; p != nil {
			p.Options = append(p.Options, Option{ID: o.ID, Text: o.Text, Votes: o.Votes})
		}
	}
	if viewer != 0 {
		votes, err := s.q.ViewerVotes(ctx, polldb.ViewerVotesParams{Viewer: viewer, PollIds: pollIDs})
		if err != nil {
			return nil, err
		}
		for _, v := range votes {
			if p := byID[v.PollId]; p != nil {
				p.MyVotes = append(p.MyVotes, v.OptionId)
			}
		}
	}
	return result, nil
}

func closed(endsAt *time.Time, now time.Time) bool { return endsAt != nil && !now.Before(*endsAt) }

// votable — опрос есть, запись видна, опрос не закрыт.
func (s *Service) votable(ctx context.Context, pollID, viewer int) (polldb.PollByIDRow, error) {
	p, err := s.q.PollByID(ctx, pollID)
	if db.IsNoRows(err) {
		return p, errNotFound
	}
	if err != nil {
		return p, err
	}
	if err := s.requireVisible(ctx, p.PostId, viewer); err != nil {
		return p, err
	}
	if closed(p.EndsAt, time.Now().UTC()) {
		return p, apperr.New("Опрос завершён")
	}
	return p, nil
}

func (s *Service) requireVisible(ctx context.Context, postID, viewer int) error {
	ok, err := s.posts.CanSee(ctx, postID, viewer)
	if err != nil {
		return err
	}
	if !ok {
		return errNotFound
	}
	return nil
}

// Vote — голос за варианты: в опросе с одним ответом ровно один, с несколькими — от одного до всех.
// Переголосовать можно, только отменив голос.
func (s *Service) Vote(ctx context.Context, pollID int, optionIDs []int) (*Poll, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "poll", ratelimit.Reaction, sess.ID); err != nil {
		return nil, err
	}
	p, err := s.votable(ctx, pollID, sess.ID)
	if err != nil {
		return nil, err
	}
	chosen := slices.Compact(slices.Sorted(slices.Values(optionIDs)))
	if len(chosen) == 0 {
		return nil, apperr.New("Выберите вариант ответа")
	}
	if !p.Multiple && len(chosen) > 1 {
		return nil, apperr.New("В этом опросе можно выбрать только один вариант")
	}
	valid, err := s.q.OptionIDs(ctx, pollID)
	if err != nil {
		return nil, err
	}
	for _, id := range chosen {
		if !slices.Contains(valid, id) {
			return nil, apperr.New("Такого варианта нет в опросе")
		}
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// Второй одновременный голос того же человека ждёт здесь первичного ключа и получает 0 строк
		n, err := q.InsertBallot(ctx, polldb.InsertBallotParams{PollID: pollID, UserID: sess.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.New("Вы уже проголосовали в этом опросе")
		}
		for _, id := range chosen {
			if err := q.InsertVote(ctx, polldb.InsertVoteParams{PollID: pollID, UserID: sess.ID, OptionID: id}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.afterChange(ctx, p.PostId, sess.ID)
}

// Retract отменяет свой голос, пока опрос не закрыт.
func (s *Service) Retract(ctx context.Context, pollID int) (*Poll, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "poll", ratelimit.Reaction, sess.ID); err != nil {
		return nil, err
	}
	p, err := s.votable(ctx, pollID, sess.ID)
	if err != nil {
		return nil, err
	}
	n, err := s.q.DeleteBallot(ctx, polldb.DeleteBallotParams{PollID: pollID, UserID: sess.ID})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, apperr.New("Вы не голосовали в этом опросе")
	}
	return s.afterChange(ctx, p.PostId, sess.ID)
}

// afterChange — опрос глазами голосовавшего; остальные получают новые итоги по сокету.
func (s *Service) afterChange(ctx context.Context, postID, viewer int) (*Poll, error) {
	polls, err := s.ForPosts(ctx, []int{postID}, viewer)
	if err != nil {
		return nil, err
	}
	p := polls[postID]
	if p == nil {
		return nil, errNotFound
	}
	s.broadcast(ctx, *p)
	return p, nil
}

// broadcast рассылает итоги всем, если запись открыта и гостю: итоги записей закрытых сообществ
// и архивов не уходят посторонним. Выбор голосовавшего в рассылку не попадает.
func (s *Service) broadcast(ctx context.Context, p Poll) {
	if s.hub == nil {
		return
	}
	if public, err := s.posts.CanSee(ctx, p.PostID, 0); err != nil || !public {
		return
	}
	p.MyVotes = []int{}
	s.hub.ToAll(ctx, "pollResults", map[string]any{"postId": p.PostID, "poll": p})
}

// Voters — кто голосовал за вариант. В анонимном опросе список закрыт.
func (s *Service) Voters(ctx context.Context, optionID, limit, offset int) ([]content.Owner, error) {
	viewer := s.users.OptionalID(ctx)
	o, err := s.q.OptionByID(ctx, optionID)
	if db.IsNoRows(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.requireVisible(ctx, o.PostId, viewer); err != nil {
		return nil, err
	}
	if o.Anonymous {
		return nil, apperr.New("Опрос анонимный")
	}
	rows, err := s.q.OptionVoters(ctx, polldb.OptionVotersParams{OptionID: optionID,
		Take: min(max(limit, 1), maxVoters), Skip: max(offset, 0)})
	if err != nil {
		return nil, err
	}
	out := make([]content.Owner, len(rows))
	for i, r := range rows {
		out[i] = content.Owner{ID: r.ID, Login: r.Login, Avatar: r.Avatar}
	}
	return out, nil
}
