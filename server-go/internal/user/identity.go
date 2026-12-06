package user

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/user/userdb"
)

// Вход через ВКонтакте и Telegram. Соцсеть подтверждает, что человек владеет внешним аккаунтом;
// дальше это обычный вход: блокировка, 2FA и сеанс — как после пароля.
//
// Новый аккаунт создаётся только с согласием на обработку данных. Если почта из соцсети уже
// занята аккаунтом с паролем, он не присоединяется сам (иначе вход в чужой аккаунт через соцсеть
// с той же почтой): нужно войти паролем и привязать соцсеть в настройках.

// Провайдеры.
const (
	ProviderVK       = "vk"
	ProviderTelegram = "telegram"
)

// noEmailDomain — служебные адреса аккаунтов без почты (зона .invalid зарезервирована, RFC 2606).
const noEmailDomain = "no-email.anidale.invalid"

// Identity — подтверждённый соцсетью внешний аккаунт.
type Identity struct {
	Provider   string
	ProviderID string
	// Name — имя для показа в настройках («Иван Петров», @username)
	Name string
	// Login — желаемый логин нового аккаунта (username); пусто — придумаем
	Login string
	// Email — подтверждённая соцсетью почта; пусто — нет
	Email string
}

// SocialPolicy — входы через соцсети с одного адреса.
var SocialPolicy = ratelimit.Policy{Max: 30, Window: 15 * time.Minute, Message: "Слишком много попыток входа"}

// ErrNeedConsent — внешний аккаунт новый, а согласия на обработку данных нет.
var ErrNeedConsent = apperr.New("Чтобы создать аккаунт, отметьте согласие на обработку персональных данных")

// SocialLogin — вход (или регистрация) по внешнему аккаунту. Включена 2FA — в ответе TotpTicket.
func (s *Service) SocialLogin(ctx context.Context, id Identity, consent bool) (Auth, error) {
	if err := s.limiter.Throttle(ctx, "social", SocialPolicy, httpx.FromContext(ctx).IP()); err != nil {
		return Auth{}, err
	}
	var userID int
	err := s.db.QueryRow(ctx, `SELECT "userId" FROM "UserIdentity" WHERE provider = $1 AND "providerId" = $2`,
		id.Provider, id.ProviderID).Scan(&userID)
	if db.IsNoRows(err) {
		if !consent {
			return Auth{}, ErrNeedConsent
		}
		userID, err = s.createSocialUser(ctx, id)
	}
	if err != nil {
		return Auth{}, err
	}
	var row loginRow
	var totp bool
	err = s.db.QueryRow(ctx, `SELECT id, avatar, email, login, "isActivated", "createdAt", "deletionRequestedAt",
		"totpEnabledAt" IS NOT NULL FROM "User" WHERE id = $1 AND "deletedAt" IS NULL`, userID).
		Scan(&row.ID, &row.Avatar, &row.Email, &row.Login, &row.IsActivated, &row.CreatedAt, &row.DeletionRequestedAt, &totp)
	if db.IsNoRows(err) {
		return Auth{}, apperr.New("Пользователь не найден")
	}
	if err != nil {
		return Auth{}, err
	}
	if ban, err := s.banOf(ctx, row.ID); err != nil {
		return Auth{}, err
	} else if ban != nil {
		return Auth{}, errBanned(*ban)
	}
	if totp {
		return Auth{Profile: Profile{ID: row.ID, Login: row.Login, Avatar: row.Avatar}, TotpTicket: s.ticket(row.ID, time.Now())}, nil
	}
	return s.finishLogin(ctx, row)
}

// createSocialUser — аккаунт без пароля; почта из соцсети считается подтверждённой.
func (s *Service) createSocialUser(ctx context.Context, id Identity) (int, error) {
	email := strings.ToLower(strings.TrimSpace(id.Email))
	if email != "" {
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM "User" WHERE lower(email) = $1)`, email).Scan(&exists); err != nil {
			return 0, err
		}
		if exists {
			return 0, apperr.New("Аккаунт с почтой " + email + " уже есть. Войдите с паролем и привяжите " +
				providerTitle(id.Provider) + " в настройках → «Безопасность»")
		}
	}
	login, err := s.freeLogin(ctx, id.Login)
	if err != nil {
		return 0, err
	}
	avatar := defaultAvatars[rand.IntN(len(defaultAvatars))]
	var userID int
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		addr := email
		if addr == "" {
			addr = fmt.Sprintf("%s-%s@%s", id.Provider, id.ProviderID, noEmailDomain)
		}
		row, err := q.InsertUser(ctx, userdb.InsertUserParams{Email: addr, Pass: "", Login: login, Avatar: avatar,
			ConsentVersion: PrivacyVersion})
		if db.IsUniqueViolation(err) {
			return apperr.New("Аккаунт с этой почтой уже есть")
		}
		if err != nil {
			return err
		}
		userID = row.ID
		if err := q.ActivateUser(ctx, row.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO "UserIdentity" (provider, "providerId", "userId", name) VALUES ($1, $2, $3, $4)`,
			id.Provider, id.ProviderID, row.ID, clipName(id.Name))
		return err
	})
	if err != nil {
		return 0, err
	}
	s.log.Info("аккаунт создан через соцсеть", "user", userID, "provider", id.Provider)
	return userID, nil
}

// freeLogin — желаемый логин, если свободен и подходит, иначе bot#число.
func (s *Service) freeLogin(ctx context.Context, want string) (string, error) {
	want = strings.TrimSpace(want)
	if socialLogin.MatchString(want) {
		var taken bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM "User" WHERE lower(login) = lower($1))`, want).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return want, nil
		}
	}
	return fmt.Sprintf("bot#%d", rand.IntN(100_000_000)), nil
}

// socialLogin — какой username из соцсети годится в логин как есть.
var socialLogin = regexp.MustCompile(`^[A-Za-z0-9_.]{3,30}$`)

func clipName(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > 100 {
		r = r[:100]
	}
	return string(r)
}

func providerTitle(p string) string {
	if p == ProviderVK {
		return "ВКонтакте"
	}
	return "Telegram"
}

// LinkIdentity — привязать внешний аккаунт к текущему пользователю.
func (s *Service) LinkIdentity(ctx context.Context, id Identity) error {
	sess, err := s.Current(ctx)
	if err != nil {
		return err
	}
	var owner int
	err = s.db.QueryRow(ctx, `SELECT "userId" FROM "UserIdentity" WHERE provider = $1 AND "providerId" = $2`,
		id.Provider, id.ProviderID).Scan(&owner)
	switch {
	case err == nil && owner == sess.ID:
		return nil
	case err == nil:
		return apperr.New("Этот аккаунт " + providerTitle(id.Provider) + " уже привязан к другому пользователю")
	case !db.IsNoRows(err):
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO "UserIdentity" (provider, "providerId", "userId", name) VALUES ($1, $2, $3, $4)`,
		id.Provider, id.ProviderID, sess.ID, clipName(id.Name))
	if db.IsUniqueViolation(err) {
		return apperr.New("К вашему аккаунту уже привязан другой аккаунт " + providerTitle(id.Provider) + " — сначала отвяжите его")
	}
	if err == nil {
		s.log.Info("соцсеть привязана", "user", sess.ID, "provider", id.Provider)
	}
	return err
}

// LinkedAccount — привязанный внешний аккаунт (для настроек).
type LinkedAccount struct {
	Provider string
	Name     string
	LinkedAt time.Time
}

// LoginMethods — пароль и привязанные соцсети текущего пользователя.
func (s *Service) LoginMethods(ctx context.Context) (hasPassword bool, linked []LinkedAccount, err error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, nil, err
	}
	if err := s.db.QueryRow(ctx, `SELECT pass <> '' FROM "User" WHERE id = $1`, sess.ID).Scan(&hasPassword); err != nil {
		return false, nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT provider, name, "createdAt" FROM "UserIdentity" WHERE "userId" = $1 ORDER BY provider`, sess.ID)
	if err != nil {
		return false, nil, err
	}
	linked, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LinkedAccount, error) {
		var a LinkedAccount
		return a, r.Scan(&a.Provider, &a.Name, &a.LinkedAt)
	})
	return hasPassword, linked, err
}

// UnlinkIdentity — отвязать соцсеть. Последний способ входа отвязать нельзя.
func (s *Service) UnlinkIdentity(ctx context.Context, provider string) (bool, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	hasPassword, linked, err := s.LoginMethods(ctx)
	if err != nil {
		return false, err
	}
	if !hasPassword && len(linked) <= 1 {
		return false, apperr.New("Это единственный способ входа. Сначала задайте пароль (восстановление пароля по почте)")
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM "UserIdentity" WHERE "userId" = $1 AND provider = $2`, sess.ID, provider)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
