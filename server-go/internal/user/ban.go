package user

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/user/userdb"
)

// ---------- Блокировка аккаунта администратором ----------
//
// Заблокированный не может войти, а его открытые сеансы закрываются сразу: каждый запрос проверяет
// сессию по базе (SessionByToken не находит заблокированного). Блокировка со сроком снимается сама.
// Администратора заблокировать нельзя.

// Ban — сведения о действующей блокировке; Until == nil — навсегда.
type Ban struct {
	At     time.Time
	Until  *time.Time
	Reason string
}

// BannedUser — строка списка заблокированных для админки.
type BannedUser struct {
	ID          int
	Login       string
	Avatar      string
	BannedAt    time.Time
	BannedUntil *time.Time
	Reason      string
}

// activeBan — действующая блокировка пользователя или nil.
func activeBan(at, until *time.Time, reason *string, now time.Time) *Ban {
	if at == nil || (until != nil && !until.After(now)) {
		return nil
	}
	b := &Ban{At: *at, Until: until}
	if reason != nil {
		b.Reason = *reason
	}
	return b
}

// BanMessage — что увидит заблокированный при входе.
func BanMessage(b Ban) string {
	msg := "Аккаунт заблокирован навсегда"
	if b.Until != nil {
		msg = "Аккаунт заблокирован до " + b.Until.In(moscow).Format("02.01.2006 15:04") + " (МСК)"
	}
	if b.Reason != "" {
		msg += ". Причина: " + b.Reason
	}
	return msg
}

var moscow = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Moscow"); err == nil {
		return loc
	}
	return time.FixedZone("MSK", 3*60*60)
}()

// banOf — действующая блокировка или nil (для входа).
func (s *Service) banOf(ctx context.Context, id int) (*Ban, error) {
	row, err := s.q.BanOf(ctx, id)
	if err != nil {
		return nil, err
	}
	return activeBan(row.BannedAt, row.BannedUntil, row.BanReason, time.Now().UTC()), nil
}

// BanUser — заблокировать пользователя на days дней (0 — навсегда) и закрыть все его сеансы.
func (s *Service) BanUser(ctx context.Context, id, days int, reason string) (bool, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	if !sess.IsAdmin() {
		return false, apperr.New("Нет доступа")
	}
	if id == sess.ID {
		return false, apperr.New("Нельзя заблокировать себя")
	}
	if days < 0 || days > 3650 {
		return false, apperr.New("Срок блокировки — от 1 дня до 10 лет или навсегда")
	}
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 500 {
		return false, apperr.New("Причина слишком длинная")
	}
	var until *time.Time
	if days > 0 {
		t := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour)
		until = &t
	}
	var banned bool
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.SetBan(ctx, userdb.SetBanParams{ID: id, Until: until, Reason: &reason})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		banned = true
		return q.DeleteUserTokens(ctx, id)
	})
	if err != nil {
		return false, err
	}
	if !banned {
		return false, apperr.New("Пользователь не найден или это администратор")
	}
	s.log.Info("пользователь заблокирован", "user", id, "admin", sess.ID, "days", days, "reason", reason)
	return true, nil
}

// UnbanUser — снять блокировку.
func (s *Service) UnbanUser(ctx context.Context, id int) (bool, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	if !sess.IsAdmin() {
		return false, apperr.New("Нет доступа")
	}
	n, err := s.q.ClearBan(ctx, id)
	if err != nil {
		return false, err
	}
	if n > 0 {
		s.log.Info("блокировка снята", "user", id, "admin", sess.ID)
	}
	return n > 0, nil
}

// BannedUsers — действующие блокировки, новые сверху.
func (s *Service) BannedUsers(ctx context.Context) ([]BannedUser, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	if !sess.IsAdmin() {
		return nil, apperr.New("Нет доступа")
	}
	rows, err := s.q.BannedUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BannedUser, 0, len(rows))
	now := time.Now().UTC()
	for _, r := range rows {
		b := activeBan(r.BannedAt, r.BannedUntil, r.BanReason, now)
		if b == nil {
			continue
		}
		out = append(out, BannedUser{ID: r.ID, Login: r.Login, Avatar: r.Avatar, BannedAt: b.At, BannedUntil: b.Until, Reason: b.Reason})
	}
	return out, nil
}

// errBanned — ошибка входа заблокированного.
func errBanned(b Ban) error { return apperr.New(BanMessage(b)) }
