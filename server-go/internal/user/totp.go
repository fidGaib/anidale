package user

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/seal"
)

// Двухфакторный вход: одноразовые коды из приложения-аутентификатора (TOTP: SHA-1, 6 цифр, 30 с).
//
// Вход: после верного пароля, если 2FA включена, сеанс не начинается — выдаётся подписанный
// «билет» на 5 минут (TotpTicket), и вход завершает LoginTotp(билет, код). Код подходит из
// окна ±1 шаг, один и тот же шаг дважды не принимается; вместо кода можно ввести один из
// 10 одноразовых кодов восстановления.

const (
	totpStep      = 30
	totpDigits    = 6
	ticketTTL     = 5 * time.Minute
	recoveryCount = 10
	totpIssuer    = "AniDale"
)

// TotpPolicy — попытки ввода кода: 6 за 5 минут на аккаунт.
var TotpPolicy = ratelimit.Policy{Max: 6, Window: 5 * time.Minute, Message: "Слишком много неверных кодов, подождите несколько минут"}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// SetSealer — ключи шифрования секретов 2FA (те же, что у личных сообщений).
func (s *Service) SetSealer(keys *seal.Keys) { s.sealer = keys }

func totpScope(id int) string { return "totp:" + strconv.Itoa(id) }

// totpCode — код для шага step.
func totpCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, v%1_000_000)
}

// totpMatch — шаг, для которого подходит код (окно ±1), или 0.
func totpMatch(secret []byte, code string, now time.Time) int64 {
	code = normalizeCode(code)
	if len(code) != totpDigits {
		return 0
	}
	cur := now.Unix() / totpStep
	for _, st := range []int64{cur, cur - 1, cur + 1} {
		if hmac.Equal([]byte(totpCode(secret, st)), []byte(code)) {
			return st
		}
	}
	return 0
}

func normalizeCode(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code)))
}

// TotpSetup — новый секрет для подключения приложения.
type TotpSetup struct {
	Secret string
	URI    string
}

// TotpStatus — включена ли 2FA и сколько кодов восстановления осталось.
func (s *Service) TotpStatus(ctx context.Context) (enabled bool, recoveryLeft int, err error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, 0, err
	}
	err = s.db.QueryRow(ctx, `SELECT u."totpEnabledAt" IS NOT NULL,
		(SELECT count(*)::int FROM "TotpRecovery" r WHERE r."userId" = u.id AND r."usedAt" IS NULL)
		FROM "User" u WHERE u.id = $1`, sess.ID).Scan(&enabled, &recoveryLeft)
	return enabled, recoveryLeft, err
}

// StartTotp — сгенерировать секрет (ещё не включён): его надо подтвердить кодом в EnableTotp.
func (s *Service) StartTotp(ctx context.Context) (TotpSetup, error) {
	sess, err := s.RequireVerified(ctx)
	if err != nil {
		return TotpSetup{}, err
	}
	if s.sealer == nil {
		return TotpSetup{}, apperr.New("Двухфакторный вход недоступен")
	}
	secret := make([]byte, 20)
	_, _ = rand.Read(secret)
	enc := b32.EncodeToString(secret)
	if _, err := s.db.Exec(ctx, `UPDATE "User" SET "totpPending" = $2 WHERE id = $1`,
		sess.ID, s.sealer.Seal(enc, totpScope(sess.ID))); err != nil {
		return TotpSetup{}, err
	}
	label := url.PathEscape(totpIssuer + ":" + sess.Login)
	uri := "otpauth://totp/" + label + "?" + url.Values{
		"secret": {enc}, "issuer": {totpIssuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"},
	}.Encode()
	return TotpSetup{Secret: enc, URI: uri}, nil
}

func (s *Service) openSecret(id int, sealed []byte) ([]byte, error) {
	if s.sealer == nil || len(sealed) == 0 {
		return nil, apperr.New("Двухфакторный вход не настроен")
	}
	enc, err := s.sealer.Open(sealed, totpScope(id))
	if err != nil {
		return nil, err
	}
	return b32.DecodeString(enc)
}

// EnableTotp — подтвердить секрет кодом из приложения. Ответ — коды восстановления (показать один раз).
func (s *Service) EnableTotp(ctx context.Context, code string) ([]string, error) {
	sess, err := s.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "totp", TotpPolicy, sess.ID); err != nil {
		return nil, err
	}
	var pending []byte
	if err := s.db.QueryRow(ctx, `SELECT "totpPending" FROM "User" WHERE id = $1`, sess.ID).Scan(&pending); err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return nil, apperr.New("Сначала отсканируйте QR-код")
	}
	secret, err := s.openSecret(sess.ID, pending)
	if err != nil {
		return nil, err
	}
	step := totpMatch(secret, code, time.Now())
	if step == 0 {
		return nil, apperr.New("Неверный код. Проверьте время на телефоне")
	}
	var codes []string
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE "User" SET "totpSecret" = "totpPending", "totpPending" = NULL,
			"totpEnabledAt" = (now() AT TIME ZONE 'utc'), "totpLastStep" = $2 WHERE id = $1`, sess.ID, step); err != nil {
			return err
		}
		codes, err = newRecoveryCodes(ctx, tx, sess.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.limiter.Reset(ctx, "totp", strconv.Itoa(sess.ID))
	s.log.Info("2FA включена", "user", sess.ID)
	return codes, nil
}

// newRecoveryCodes — 10 новых кодов вида xxxx-xxxx-xx; старые стираются.
func newRecoveryCodes(ctx context.Context, tx pgx.Tx, userID int) ([]string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM "TotpRecovery" WHERE "userId" = $1`, userID); err != nil {
		return nil, err
	}
	codes := make([]string, recoveryCount)
	for i := range codes {
		raw := make([]byte, 7)
		_, _ = rand.Read(raw)
		c := strings.ToLower(b32.EncodeToString(raw))[:10]
		codes[i] = c[:4] + "-" + c[4:8] + "-" + c[8:]
		sum := sha256.Sum256([]byte(normalizeCode(codes[i])))
		if _, err := tx.Exec(ctx, `INSERT INTO "TotpRecovery" ("userId", "codeHash") VALUES ($1, $2)`, userID, sum[:]); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// checkSecond — код из приложения или код восстановления для пользователя id (после пароля).
func (s *Service) checkSecond(ctx context.Context, id int, code string) error {
	if err := s.limiter.Throttle(ctx, "totp", TotpPolicy, id); err != nil {
		return err
	}
	var sealed []byte
	var last int64
	if err := s.db.QueryRow(ctx, `SELECT "totpSecret", "totpLastStep" FROM "User" WHERE id = $1`, id).Scan(&sealed, &last); err != nil {
		return err
	}
	secret, err := s.openSecret(id, sealed)
	if err != nil {
		return err
	}
	if step := totpMatch(secret, code, time.Now()); step != 0 {
		// Шаг уже использован — тот же код второй раз не пускает
		tag, err := s.db.Exec(ctx, `UPDATE "User" SET "totpLastStep" = $2 WHERE id = $1 AND "totpLastStep" < $2`, id, step)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			s.limiter.Reset(ctx, "totp", strconv.Itoa(id))
			return nil
		}
		return apperr.New("Этот код уже использован, дождитесь следующего")
	}
	sum := sha256.Sum256([]byte(normalizeCode(code)))
	tag, err := s.db.Exec(ctx, `UPDATE "TotpRecovery" SET "usedAt" = (now() AT TIME ZONE 'utc')
		WHERE id = (SELECT id FROM "TotpRecovery" WHERE "userId" = $1 AND "codeHash" = $2 AND "usedAt" IS NULL LIMIT 1)`, id, sum[:])
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		s.log.Info("вход по коду восстановления 2FA", "user", id)
		s.limiter.Reset(ctx, "totp", strconv.Itoa(id))
		return nil
	}
	return apperr.New("Неверный код")
}

// DisableTotp — выключить 2FA: нужен пароль и код.
func (s *Service) DisableTotp(ctx context.Context, pass, code string) (bool, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	if err := s.checkPassword(ctx, sess.ID, pass); err != nil {
		return false, err
	}
	if err := s.checkSecond(ctx, sess.ID, code); err != nil {
		return false, err
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE "User" SET "totpSecret" = NULL, "totpPending" = NULL, "totpEnabledAt" = NULL,
			"totpLastStep" = 0 WHERE id = $1`, sess.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM "TotpRecovery" WHERE "userId" = $1`, sess.ID)
		return err
	})
	if err != nil {
		return false, err
	}
	s.log.Info("2FA выключена", "user", sess.ID)
	return true, nil
}

// RegenerateRecoveryCodes — новые коды восстановления (старые перестают действовать); нужен пароль.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, pass string) ([]string, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkPassword(ctx, sess.ID, pass); err != nil {
		return nil, err
	}
	var enabled bool
	if err := s.db.QueryRow(ctx, `SELECT "totpEnabledAt" IS NOT NULL FROM "User" WHERE id = $1`, sess.ID).Scan(&enabled); err != nil {
		return nil, err
	}
	if !enabled {
		return nil, apperr.New("Двухфакторный вход не включён")
	}
	var codes []string
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		codes, err = newRecoveryCodes(ctx, tx, sess.ID)
		return err
	})
	return codes, err
}

// checkPassword — верный ли пароль у пользователя id (с лимитом попыток); без пароля — пропускает.
func (s *Service) checkPassword(ctx context.Context, id int, pass string) error {
	if err := s.limiter.Throttle(ctx, "password", ratelimit.Login, id); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRow(ctx, `SELECT pass FROM "User" WHERE id = $1`, id).Scan(&hash); err != nil {
		return err
	}
	// Аккаунт из соцсети без пароля: проверять нечего, хватает сеанса (и кода 2FA, где он нужен)
	if hash == "" {
		return nil
	}
	if !s.pw.Verify(pass, hash) {
		return apperr.New("Неверный пароль")
	}
	return nil
}

// ---------- Билет второго шага входа ----------

// ticket — id.срок.подпись (HMAC-SHA256 ключом refresh-токенов с отдельной меткой).
func (s *Service) ticket(id int, now time.Time) string {
	payload := strconv.Itoa(id) + "." + strconv.FormatInt(now.Add(ticketTTL).Unix(), 10)
	return payload + "." + s.ticketSig(payload)
}

func (s *Service) ticketSig(payload string) string {
	mac := hmac.New(sha256.New, s.tok.refreshSecret)
	mac.Write([]byte("totp-ticket:" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Service) parseTicket(t string, now time.Time) (int, bool) {
	parts := strings.Split(t, ".")
	if len(parts) != 3 {
		return 0, false
	}
	payload := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(s.ticketSig(payload)), []byte(parts[2])) {
		return 0, false
	}
	id, err1 := strconv.Atoi(parts[0])
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || now.Unix() > exp {
		return 0, false
	}
	return id, true
}

// LoginTotp — второй шаг входа: билет из Login и код.
func (s *Service) LoginTotp(ctx context.Context, ticket, code string) (Auth, error) {
	id, ok := s.parseTicket(ticket, time.Now())
	if !ok {
		return Auth{}, apperr.New("Время на ввод кода вышло — войдите ещё раз")
	}
	if err := s.checkSecond(ctx, id, code); err != nil {
		return Auth{}, err
	}
	row, err := s.q.CredentialsByID(ctx, id)
	if db.IsNoRows(err) {
		return Auth{}, apperr.New("Пользователь не найден")
	}
	if err != nil {
		return Auth{}, err
	}
	return s.finishLogin(ctx, loginRow{ID: row.ID, Avatar: row.Avatar, Email: row.Email, Login: row.Login,
		IsActivated: row.IsActivated, CreatedAt: row.CreatedAt, DeletionRequestedAt: row.DeletionRequestedAt})
}
