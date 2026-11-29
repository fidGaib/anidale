// Package privacy — личный чёрный список и настройки приватности: кто видит страницу и записи,
// список друзей, «в сети», кто пишет в личку и комментирует. Правила проверяются здесь, а
// применяют их модули страницы, друзей, сообщений, записей и реалтайм.
//
// Методы проверок безопасны на nil *Service: без модуля ограничений нет (так работают тесты
// других модулей, которым приватность не нужна).
package privacy

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/friend"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/privacy/privacydb"
	"anidale/internal/user"
)

// Кому доступно.
const (
	All     = "all"
	Friends = "friends"
	Nobody  = "nobody"
)

// Settings — настройки приватности (тип PrivacySettings).
type Settings struct {
	Profile    string
	Friends    string
	Messages   string
	Comments   string
	ShowOnline bool
}

// Update — изменения настроек; nil — не трогаем.
type Update struct {
	Profile, Friends, Messages, Comments *string
	ShowOnline                           *bool
}

// Access — что зритель может на странице владельца (тип ProfileAccess).
type Access struct {
	UserID int
	// Blocked — владелец добавил зрителя в чёрный список.
	Blocked bool
	// BlockedByMe — зритель добавил владельца в чёрный список.
	BlockedByMe   bool
	CanView       bool
	CanSeeFriends bool
	CanMessage    bool
	CanComment    bool
	CanBefriend   bool
	// ShowOnline — зрителю видно «в сети» и время последнего визита.
	ShowOnline bool
}

var defaults = Settings{Profile: All, Friends: All, Messages: All, Comments: All, ShowOnline: true}

var (
	ErrBlocked       = apperr.New("Пользователь ограничил доступ")
	errBlockedByMe   = apperr.New("Пользователь в вашем чёрном списке")
	errMessages      = apperr.New("Пользователь ограничил круг лиц, которые могут ему писать")
	errHidden        = apperr.New("Пост не найден")
	errComments      = apperr.New("Автор ограничил круг лиц, которые могут комментировать записи")
	errSelf          = apperr.New("Нельзя заблокировать себя")
	errUnknownOption = apperr.New("Неизвестное значение настройки приватности")
)

type Service struct {
	q       *privacydb.Queries
	users   *user.Service
	friends *friend.Service
}

func NewService(pool *pgxpool.Pool, users *user.Service, friends *friend.Service) *Service {
	return &Service{q: privacydb.New(pool), users: users, friends: friends}
}

// ---------- Настройки ----------

func (s *Service) settingsOf(ctx context.Context, id int) (Settings, error) {
	row, err := s.q.Settings(ctx, id)
	if db.IsNoRows(err) {
		return defaults, nil
	}
	if err != nil {
		return Settings{}, err
	}
	return Settings(row), nil
}

// Settings — настройки текущего пользователя.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return Settings{}, err
	}
	return s.settingsOf(ctx, sess.ID)
}

func pick(dst *string, v *string, allowed ...string) error {
	if v == nil {
		return nil
	}
	if !slices.Contains(allowed, *v) {
		return errUnknownOption
	}
	*dst = *v
	return nil
}

// Save меняет настройки текущего пользователя.
func (s *Service) Save(ctx context.Context, u Update) (Settings, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return Settings{}, err
	}
	cur, err := s.settingsOf(ctx, sess.ID)
	if err != nil {
		return Settings{}, err
	}
	for _, e := range []error{
		pick(&cur.Profile, u.Profile, All, Friends),
		pick(&cur.Friends, u.Friends, All, Friends, Nobody),
		pick(&cur.Messages, u.Messages, All, Friends, Nobody),
		pick(&cur.Comments, u.Comments, All, Friends, Nobody),
	} {
		if e != nil {
			return Settings{}, e
		}
	}
	if u.ShowOnline != nil {
		cur.ShowOnline = *u.ShowOnline
	}
	err = s.q.SaveSettings(ctx, privacydb.SaveSettingsParams{UserID: sess.ID, Profile: cur.Profile, Friends: cur.Friends,
		Messages: cur.Messages, Comments: cur.Comments, ShowOnline: cur.ShowOnline, Now: time.Now().UTC()})
	return cur, err
}

// ---------- Чёрный список ----------

// Block добавляет человека в чёрный список и разрывает подписки в обе стороны.
func (s *Service) Block(ctx context.Context, target int) (Access, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return Access{}, err
	}
	if sess.ID == target {
		return Access{}, errSelf
	}
	if err := s.users.AssertExists(ctx, target); err != nil {
		return Access{}, err
	}
	if err := s.q.Block(ctx, privacydb.BlockParams{UserId: sess.ID, BlockedId: target, CreatedAt: time.Now().UTC()}); err != nil {
		return Access{}, err
	}
	if err := s.friends.Unlink(ctx, sess.ID, target); err != nil {
		return Access{}, err
	}
	return s.Access(ctx, target)
}

// Unblock убирает человека из чёрного списка. Подписки не возвращаются.
func (s *Service) Unblock(ctx context.Context, target int) (Access, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return Access{}, err
	}
	if err := s.q.Unblock(ctx, privacydb.UnblockParams{UserId: sess.ID, BlockedId: target}); err != nil {
		return Access{}, err
	}
	return s.Access(ctx, target)
}

// BlockList — чёрный список текущего пользователя, недавно добавленные первыми.
func (s *Service) BlockList(ctx context.Context, limit, offset *int) ([]user.Profile, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	take, skip := 50, 0
	if limit != nil {
		take = min(max(*limit, 1), 100)
	}
	if offset != nil {
		skip = max(*offset, 0)
	}
	ids, err := s.q.BlockList(ctx, privacydb.BlockListParams{UserId: sess.ID, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	return s.users.ProfilesByIDs(ctx, ids)
}

// ---------- Проверки ----------

func allows(rule string, friend bool) bool {
	return rule == All || rule == Friends && friend
}

// accessMany — что зритель может на страницах владельцев (зритель 0 — гость).
func (s *Service) accessMany(ctx context.Context, viewer int, owners []int) (map[int]Access, error) {
	result := make(map[int]Access, len(owners))
	if len(owners) == 0 {
		return result, nil
	}
	ids := make([]int, 0, len(owners))
	for _, id := range owners {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	rows, err := s.q.Rules(ctx, privacydb.RulesParams{Viewer: viewer, Owners: ids})
	if err != nil {
		return nil, err
	}
	friends, err := s.friends.AreFriends(ctx, viewer, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		a := Access{UserID: r.ID}
		switch {
		case viewer != 0 && r.ID == viewer:
			a = Access{UserID: r.ID, CanView: true, CanSeeFriends: true, CanComment: true, ShowOnline: true}
		case r.BlockedViewer:
			a.Blocked, a.BlockedByMe = true, r.BlockedByViewer
		default:
			f := friends[r.ID]
			a.BlockedByMe = r.BlockedByViewer
			a.CanView = allows(r.Profile, f)
			a.CanSeeFriends = a.CanView && allows(r.Friends, f)
			a.ShowOnline = r.ShowOnline
			if viewer != 0 {
				a.CanMessage = !a.BlockedByMe && allows(r.Messages, f)
				a.CanComment = a.CanView && allows(r.Comments, f)
				a.CanBefriend = !a.BlockedByMe
			}
		}
		result[r.ID] = a
	}
	return result, nil
}

func (s *Service) accessOf(ctx context.Context, viewer, owner int) (Access, error) {
	m, err := s.accessMany(ctx, viewer, []int{owner})
	return m[owner], err
}

// Access — что текущий зритель может на странице владельца.
func (s *Service) Access(ctx context.Context, owner int) (Access, error) {
	if err := s.users.AssertExists(ctx, owner); err != nil {
		return Access{}, err
	}
	return s.accessOf(ctx, s.users.OptionalID(ctx), owner)
}

// CanBefriend — можно ли from подписаться на to (friend.Guard).
func (s *Service) CanBefriend(ctx context.Context, from, to int) error {
	if s == nil {
		return nil
	}
	a, err := s.accessOf(ctx, from, to)
	switch {
	case err != nil:
		return err
	case a.Blocked:
		return ErrBlocked
	case a.BlockedByMe:
		return errBlockedByMe
	}
	return nil
}

// CanSeeFriends — видит ли зритель списки друзей и подписок владельца (friend.Guard).
func (s *Service) CanSeeFriends(ctx context.Context, viewer, owner int) (bool, error) {
	if s == nil {
		return true, nil
	}
	a, err := s.accessOf(ctx, viewer, owner)
	return a.CanSeeFriends, err
}

// OnlineHidden — у кого из ids «в сети» и время визита скрыты от зрителя.
func (s *Service) OnlineHidden(ctx context.Context, viewer int, ids []int) (map[int]bool, error) {
	hidden := map[int]bool{}
	if s == nil {
		return hidden, nil
	}
	m, err := s.accessMany(ctx, viewer, ids)
	if err != nil {
		return nil, err
	}
	for id, a := range m {
		if !a.ShowOnline {
			hidden[id] = true
		}
	}
	return hidden, nil
}

// CanWatch — может ли зритель следить за присутствием человека (realtime.Policy).
func (s *Service) CanWatch(ctx context.Context, viewer, target int) bool {
	hidden, err := s.OnlineHidden(ctx, viewer, []int{target})
	return err == nil && !hidden[target]
}

// CheckMessage — ошибка для человека, если from нельзя писать to.
func (s *Service) CheckMessage(ctx context.Context, from, to int) error {
	if s == nil {
		return nil
	}
	a, err := s.accessOf(ctx, from, to)
	switch {
	case err != nil:
		return err
	case a.BlockedByMe:
		return errBlockedByMe
	case !a.CanMessage:
		return errMessages
	}
	return nil
}

// CheckContact — ошибка, если один из двоих занёс другого в чёрный список (реакции в старой переписке).
func (s *Service) CheckContact(ctx context.Context, me, other int) error {
	if s == nil {
		return nil
	}
	a, err := s.accessOf(ctx, me, other)
	switch {
	case err != nil:
		return err
	case a.BlockedByMe:
		return errBlockedByMe
	case a.Blocked:
		return ErrBlocked
	}
	return nil
}

// CanType — пересылать ли «печатает…» от from к to (realtime.Policy).
func (s *Service) CanType(ctx context.Context, from, to int) bool {
	return s.CheckMessage(ctx, from, to) == nil
}

// CanView — видны ли зрителю страница и записи владельца.
func (s *Service) CanView(ctx context.Context, viewer, owner int) (bool, error) {
	if s == nil {
		return true, nil
	}
	a, err := s.accessOf(ctx, viewer, owner)
	return a.CanView, err
}

// CheckComment — может ли зритель комментировать записи владельца.
func (s *Service) CheckComment(ctx context.Context, viewer, owner int) error {
	if s == nil {
		return nil
	}
	a, err := s.accessOf(ctx, viewer, owner)
	switch {
	case err != nil:
		return err
	case !a.CanView:
		return errHidden
	case !a.CanComment:
		return errComments
	}
	return nil
}

// Hidden — чьи личные записи (из owners) зрителю не видны.
func (s *Service) Hidden(ctx context.Context, viewer int, owners []int) (map[int]bool, error) {
	hidden := map[int]bool{}
	if s == nil || len(owners) == 0 {
		return hidden, nil
	}
	m, err := s.accessMany(ctx, viewer, owners)
	if err != nil {
		return nil, err
	}
	for id, a := range m {
		if !a.CanView {
			hidden[id] = true
		}
	}
	return hidden, nil
}

// Audience — кому рассылать события о записях владельца: Everyone — всем, кроме Except
// (тех, кого владелец заблокировал или кто заблокировал его — их записи друг другу не нужны);
// иначе только Users (сам владелец и друзья).
type Audience struct {
	Everyone bool
	Users    []int
	Except   []int
}

func (s *Service) Audience(ctx context.Context, owner int) (Audience, error) {
	if s == nil {
		return Audience{Everyone: true}, nil
	}
	set, err := s.settingsOf(ctx, owner)
	if err != nil {
		return Audience{}, err
	}
	if set.Profile == All {
		blockers, err := s.q.BlockedBy(ctx, owner)
		if err != nil {
			return Audience{}, err
		}
		return Audience{Everyone: true, Except: blockers}, nil
	}
	friends, err := s.friends.AllFriendIDs(ctx, owner)
	if err != nil {
		return Audience{}, err
	}
	return Audience{Users: append(friends, owner)}, nil
}

// Redact — профили, какими их видит текущий зритель: у закрытых страниц и тех, кто
// заблокировал зрителя, остаются только имя и аватар. drop — убрать заблокировавших
// зрителя совсем (поиск людей).
func (s *Service) Redact(ctx context.Context, list []user.Profile, drop bool) ([]user.Profile, error) {
	if s == nil || len(list) == 0 {
		return list, nil
	}
	ids := make([]int, len(list))
	for i, p := range list {
		ids[i] = p.ID
	}
	m, err := s.accessMany(ctx, s.users.OptionalID(ctx), ids)
	if err != nil {
		return nil, err
	}
	out := make([]user.Profile, 0, len(list))
	for _, p := range list {
		a := m[p.ID]
		if a.Blocked && drop {
			continue
		}
		if !a.CanView {
			p = user.Profile{ID: p.ID, Login: p.Login, Avatar: p.Avatar, IsActivated: p.IsActivated, CreatedAt: p.CreatedAt}
		}
		out = append(out, p)
	}
	return out, nil
}

// RedactOne — профиль страницы глазами зрителя (getUser).
func (s *Service) RedactOne(ctx context.Context, p user.Profile) (user.Profile, error) {
	list, err := s.Redact(ctx, []user.Profile{p}, false)
	if err != nil || len(list) == 0 {
		return p, err
	}
	return list[0], nil
}
