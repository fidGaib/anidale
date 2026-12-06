// Package user — регистрация, вход, сессии, профиль и пароли.
package user

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/config"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/mail"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/seal"
	"anidale/internal/platform/storage"
	searchindex "anidale/internal/search"
	"anidale/internal/user/userdb"
)

// Session — вошедший пользователь: то, что нужно почти каждому запросу.
type Session struct {
	ID          int
	Login       string
	Avatar      string
	Email       string
	IsActivated bool
	Role        string
}

func (s Session) IsAdmin() bool { return s.Role == "admin" }

// Profile — публичные поля пользователя плюс почта и подтверждённость (их видит владелец).
type Profile struct {
	ID              int
	Email           string
	Login           string
	Avatar          string
	Status          string
	City            string
	Work            string
	Education       string
	About           string
	Website         string
	BirthDate       *time.Time
	BackgroundImage string
	IsActivated     bool
	CreatedAt       time.Time
	// Deleted — страница удалена (или ждёт удаления): вместо данных — «Удалённый пользователь»
	Deleted bool
}

// Auth — пользователь и токены после входа или регистрации.
type Auth struct {
	Profile
	AccessToken  string
	RefreshToken string
	// TotpTicket — пароль верный, но включена 2FA: вход завершает LoginTotp(билет, код).
	TotpTicket string
}

// loginRow — то, что нужно для начала сеанса после проверки пароля (и кода 2FA).
type loginRow struct {
	ID                  int
	Avatar, Email       string
	Login               string
	IsActivated         bool
	CreatedAt           time.Time
	DeletionRequestedAt *time.Time
}

// Update — изменения профиля. nil — поле не трогаем.
type Update struct {
	Login     *string
	Status    *string
	City      *string
	Work      *string
	Education *string
	About     *string
	Website   *string
	// BirthDate: SetBirthDate=true и BirthDate=nil — стереть дату.
	BirthDate    *time.Time
	SetBirthDate bool
	// Avatar и Cover — новые картинки (nil — не менять).
	Avatar io.Reader
	Cover  io.Reader
}

// Предельная длина полей блока «Подробнее».
const (
	limitWork      = 100
	limitEducation = 100
	limitAbout     = 500
	limitWebsite   = 200
)

// Аватары по умолчанию: новый пользователь получает случайный. Картинки лежат в собранном клиенте
// (client/public/avatars) — свой адрес, без внешних сайтов, которые не пускает CSP.
var defaultAvatars = []string{
	"/avatars/default-1.svg",
	"/avatars/default-2.svg",
	"/avatars/default-3.svg",
	"/avatars/default-4.svg",
}

const (
	cookieRefresh = "refreshToken"
	cookieAccess  = "accessToken"
	memoSession   = "user.session"
)

type Service struct {
	// finder — полнотекстовый поиск (сервис search); nil или недоступен — поиск по подстроке
	finder  *searchindex.Service
	db      *pgxpool.Pool
	q       *userdb.Queries
	limiter *ratelimit.Limiter
	mailer  *mail.Mailer
	log     *slog.Logger
	pw      passwords
	tok     tokens
	images  *media.Client
	files   *storage.Root
	// sealer — шифрование секретов 2FA; nil — 2FA недоступна
	sealer *seal.Keys
}

// SetImages подключает сервис media и хранилище: аватар и обложка профиля.
func (s *Service) SetImages(images *media.Client, files *storage.Root) {
	s.images, s.files = images, files
}

func NewService(cfg *config.Config, pool *pgxpool.Pool, limiter *ratelimit.Limiter, mailer *mail.Mailer, log *slog.Logger) *Service {
	return &Service{
		db:      pool,
		q:       userdb.New(pool),
		limiter: limiter,
		mailer:  mailer,
		log:     log,
		pw:      passwords{pepper: cfg.PassPepper},
		tok:     tokens{accessSecret: []byte(cfg.JWTAccessSecret), refreshSecret: []byte(cfg.JWTRefreshSecret)},
	}
}

// ---------- Текущая сессия ----------

// Current — вошедший пользователь по куке refreshToken или apperr.Unauthorized.
// Считается один раз за запрос, сколько бы полей его ни спросили.
func (s *Service) Current(ctx context.Context) (Session, error) {
	req := httpx.FromContext(ctx)
	return httpx.Memo(req, memoSession, func() (Session, error) {
		return s.sessionByToken(ctx, req.Cookie(cookieRefresh))
	})
}

// OptionalID — id вошедшего или 0 для гостя (там, где запрос открыт всем).
func (s *Service) OptionalID(ctx context.Context) int {
	session, err := s.Current(ctx)
	if err != nil {
		return 0
	}
	return session.ID
}

func (s *Service) sessionByToken(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, apperr.Unauthorized
	}
	// Подпись и срок проверяем до базы: поддельный или просроченный токен не стоит запроса
	if _, err := jwt.ParseWithClaims(token, &claims{}, func(*jwt.Token) (any, error) { return s.tok.refreshSecret, nil },
		jwt.WithValidMethods([]string{"HS256"})); err != nil {
		return Session{}, apperr.Unauthorized
	}
	row, err := s.q.SessionByToken(ctx, token)
	if db.IsNoRows(err) {
		return Session{}, apperr.Unauthorized
	}
	if err != nil {
		return Session{}, err
	}
	s.touch(ctx, row)
	return Session{ID: row.ID, Login: row.Login, Avatar: row.Avatar, Email: row.Email, IsActivated: row.IsActivated, Role: row.Role}, nil
}

// startSession выдаёт токены, сохраняет сессию и ставит куки.
func (s *Service) startSession(ctx context.Context, q *userdb.Queries, id int, login, avatar string) (tokenPair, error) {
	pair, err := s.tok.issue(id, login, avatar)
	if err != nil {
		return tokenPair{}, err
	}
	req := httpx.FromContext(ctx)
	if err := q.InsertToken(ctx, userdb.InsertTokenParams{UserId: id, RefreshToken: pair.Refresh,
		UserAgent: truncate(req.UserAgent(), 512), Ip: req.IP()}); err != nil {
		return tokenPair{}, err
	}
	// Изредка чистим сессии старше срока жизни refresh-токена
	if rand.Float64() < 0.02 {
		go func() {
			_ = s.q.DeleteExpiredTokens(context.Background(), time.Now().UTC().Add(-config.RefreshTTL))
		}()
	}
	req.SetCookie(cookieRefresh, pair.Refresh, config.RefreshTTL)
	req.SetCookie(cookieAccess, pair.Access, config.AccessTTL)
	req.Forget(memoSession)
	return pair, nil
}

// ---------- Регистрация и вход ----------

// PrivacyVersion — редакция политики и согласия на обработку персональных данных (дата публикации).
// Совпадает с датой на страницах /privacy и /consent; хранится у пользователя вместе с датой согласия.
const PrivacyVersion = "2026-11-22"

func (s *Service) Register(ctx context.Context, email, pass, pass2 string, consent bool) (Auth, error) {
	req := httpx.FromContext(ctx)
	if err := s.limiter.Throttle(ctx, "registration", ratelimit.Registration, req.IP()); err != nil {
		return Auth{}, err
	}
	email = strings.TrimSpace(email)
	if email == "" || pass == "" || pass2 == "" {
		return Auth{}, apperr.New("У вас пустые поля")
	}
	if pass != pass2 {
		return Auth{}, apperr.New("Пароли не совпадают")
	}
	if !consent {
		return Auth{}, apperr.New("Нужно согласие на обработку персональных данных")
	}
	if err := ValidateEmail(ctx, email, true); err != nil {
		return Auth{}, err
	}
	// Пароль не обрезаем: пробелы внутри и по краям — часть пароля
	if err := AssertStrong(pass, email, ""); err != nil {
		return Auth{}, err
	}
	hash, err := s.pw.Hash(pass)
	if err != nil {
		return Auth{}, err
	}
	login := fmt.Sprintf("bot#%d", rand.IntN(100_000_000))
	avatar := defaultAvatars[rand.IntN(len(defaultAvatars))]

	var auth Auth
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.InsertUser(ctx, userdb.InsertUserParams{Email: email, Pass: hash, Login: login, Avatar: avatar,
			ConsentVersion: PrivacyVersion})
		if db.IsUniqueViolation(err) {
			return apperr.New("E-mail занят")
		}
		if err != nil {
			return err
		}
		auth.ID, auth.CreatedAt = row.ID, row.CreatedAt
		auth.Email, auth.Login, auth.Avatar = email, login, avatar
		pair, err := s.startSession(ctx, q, auth.ID, login, avatar)
		auth.AccessToken, auth.RefreshToken = pair.Access, pair.Refresh
		return err
	})
	if err != nil {
		return Auth{}, err
	}
	// Письмо не должно ломать регистрацию: человек сможет запросить его ещё раз
	if err := s.sendVerification(ctx, auth.ID, email, login); err != nil {
		s.log.Error("не удалось отправить письмо с подтверждением", "user", auth.ID, "err", err)
	}
	return auth, nil
}

func (s *Service) Login(ctx context.Context, email, pass string) (Auth, error) {
	req := httpx.FromContext(ctx)
	email = strings.TrimSpace(email)
	normalized := strings.ToLower(email)
	// Подбор пароля: ограничиваем и попытки под одной почтой, и общий поток с одного адреса
	if err := s.limiter.Throttle(ctx, "login", ratelimit.Login, req.IP()+":"+normalized); err != nil {
		return Auth{}, err
	}
	if err := s.limiter.Throttle(ctx, "loginIp", ratelimit.LoginIP, req.IP()); err != nil {
		return Auth{}, err
	}
	if email == "" || pass == "" {
		return Auth{}, apperr.New("У вас пустые поля")
	}
	if err := ValidateEmail(ctx, email, false); err != nil {
		return Auth{}, err
	}

	row, err := s.q.CredentialsByEmail(ctx, email)
	if db.IsNoRows(err) {
		return Auth{}, apperr.New("Пользователь не найден")
	}
	if err != nil {
		return Auth{}, err
	}
	if !s.pw.Verify(pass, row.Pass) {
		return Auth{}, apperr.New("Не верный пароль.")
	}
	if ban, err := s.banOf(ctx, row.ID); err != nil {
		return Auth{}, err
	} else if ban != nil {
		return Auth{}, errBanned(*ban)
	}
	// Старые bcrypt-хеши незаметно заменяем на Argon2id
	if s.pw.NeedsRehash(row.Pass) {
		if hash, err := s.pw.Hash(pass); err == nil {
			_ = s.q.SetPassword(ctx, userdb.SetPasswordParams{ID: row.ID, Pass: hash})
		}
	}
	// Успешный пароль: счётчик этой почты начинается заново
	s.limiter.Reset(ctx, "login", req.IP()+":"+normalized)
	if row.TotpEnabled {
		return Auth{Profile: Profile{ID: row.ID, Login: row.Login, Avatar: row.Avatar}, TotpTicket: s.ticket(row.ID, time.Now())}, nil
	}
	return s.finishLogin(ctx, loginRow{ID: row.ID, Avatar: row.Avatar, Email: row.Email, Login: row.Login,
		IsActivated: row.IsActivated, CreatedAt: row.CreatedAt, DeletionRequestedAt: row.DeletionRequestedAt})
}

// finishLogin — начать сеанс: отмена удаления аккаунта, токены, куки.
func (s *Service) finishLogin(ctx context.Context, row loginRow) (Auth, error) {
	if ban, err := s.banOf(ctx, row.ID); err != nil {
		return Auth{}, err
	} else if ban != nil {
		return Auth{}, errBanned(*ban)
	}
	// Вход в течение срока восстановления отменяет удаление аккаунта
	if row.DeletionRequestedAt != nil {
		n, err := s.q.CancelDeletion(ctx, row.ID)
		if err != nil {
			return Auth{}, err
		}
		if n == 0 {
			// Аккаунт успели стереть, пока шёл вход
			return Auth{}, apperr.New("Пользователь не найден")
		}
		s.log.Info("удаление аккаунта отменено входом", "user", row.ID)
	}
	auth := Auth{Profile: Profile{ID: row.ID, Avatar: row.Avatar, Email: row.Email, Login: row.Login,
		IsActivated: row.IsActivated, CreatedAt: row.CreatedAt}}
	pair, err := s.startSession(ctx, s.q, auth.ID, auth.Login, auth.Avatar)
	if err != nil {
		return Auth{}, err
	}
	auth.AccessToken, auth.RefreshToken = pair.Access, pair.Refresh
	return auth, nil
}

// Logout завершает текущую сессию и стирает куки.
func (s *Service) Logout(ctx context.Context) (bool, error) {
	req := httpx.FromContext(ctx)
	if token := req.Cookie(cookieRefresh); token != "" {
		if err := s.q.DeleteToken(ctx, token); err != nil {
			return false, err
		}
	}
	req.SetCookie(cookieRefresh, "", 0)
	req.SetCookie(cookieAccess, "", 0)
	req.Forget(memoSession)
	return true, nil
}

// ---------- Профиль ----------

func toProfile(r userdb.ProfileRow) Profile {
	if r.Deleted {
		return Profile{ID: r.ID, Login: DeletedLogin, CreatedAt: r.CreatedAt, Deleted: true}
	}
	return Profile{
		ID: r.ID, Email: r.Email, Login: r.Login, Avatar: r.Avatar, Status: r.Status, City: r.City, Work: r.Work,
		Education: r.Education, About: r.About, Website: r.Website, BirthDate: r.BirthDate,
		BackgroundImage: r.BackgroundImage, IsActivated: r.IsActivated, CreatedAt: r.CreatedAt,
	}
}

// Find — профиль по id. Почту чужого пользователя не отдаём.
func (s *Service) Find(ctx context.Context, id int) (Profile, error) {
	row, err := s.q.Profile(ctx, id)
	if db.IsNoRows(err) {
		return Profile{}, apperr.New("Пользователь не найден")
	}
	if err != nil {
		return Profile{}, err
	}
	p := toProfile(row)
	if s.OptionalID(ctx) != id {
		p.Email = ""
	}
	return p, nil
}

// List — пользователи постранично, с поиском по логину.
func (s *Service) List(ctx context.Context, limit, offset *int, search *string) ([]Profile, error) {
	take := clamp(deref(limit, 50), 1, 100)
	skip := max(deref(offset, 0), 0)
	needle := ""
	if search != nil {
		needle = strings.TrimSpace(*search)
	}
	hits, indexed := s.finder.Hits(ctx, searchindex.Users, needle)
	rows, err := s.q.ListProfiles(ctx, userdb.ListProfilesParams{Search: escapeLike(needle), Indexed: indexed, Hits: hits,
		Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	list := make([]Profile, 0, len(rows))
	for _, row := range rows {
		p := toProfile(userdb.ProfileRow(row))
		p.Email = ""
		list = append(list, p)
	}
	return list, nil
}

// CountByLogin — сколько людей находит поиск по логину.
func (s *Service) CountByLogin(ctx context.Context, search string) (int, error) {
	search = strings.TrimSpace(search)
	hits, indexed := s.finder.Hits(ctx, searchindex.Users, search)
	return s.q.CountByLogin(ctx, userdb.CountByLoginParams{Search: escapeLike(search), Indexed: indexed, Hits: hits})
}

var schemeLike = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:[^\d]`)

// normalizeWebsite: только http(s); адрес без схемы дополняется https://. Пустая строка стирает поле.
func normalizeWebsite(value string) (string, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return "", nil
	}
	lower := strings.ToLower(text)
	isHTTP := strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
	if !isHTTP && schemeLike.MatchString(text) {
		return "", apperr.New("Сайт должен начинаться с http:// или https://")
	}
	if !isHTTP {
		text = "https://" + text
	}
	return truncate(text, limitWebsite), nil
}

// Update меняет текстовые поля профиля текущего пользователя.
func (s *Service) Update(ctx context.Context, u Update) (Profile, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return Profile{}, err
	}
	params := userdb.UpdateProfileParams{ID: sess.ID, Status: trimmed(u.Status), City: trimmed(u.City)}
	// Картинки сохраняются до записи в базу; если запись не удалась, новые файлы удаляются
	var fresh []string
	discard := func() {
		// Такая же картинка может уже стоять у другого пользователя — тогда файл общий и остаётся
		dctx := context.WithoutCancel(ctx)
		for _, f := range fresh {
			avatar, err1 := s.q.AvatarUsedByOthers(dctx, userdb.AvatarUsedByOthersParams{Avatar: f, ID: sess.ID})
			cover, err2 := s.q.CoverUsedByOthers(dctx, userdb.CoverUsedByOthersParams{Cover: f, ID: sess.ID})
			if err1 != nil || err2 != nil || avatar || cover {
				continue
			}
			s.files.Remove(f, ".webp")
		}
	}
	if u.Avatar != nil {
		img, err := s.images.SaveImage(ctx, u.Avatar, "avatars/", true)
		if err != nil {
			return Profile{}, err
		}
		params.Avatar, fresh = &img.Medium, append(fresh, img.Medium)
	}
	if u.Cover != nil {
		// У обложки, как и у аватара, нужен только medium
		img, err := s.images.SaveImage(ctx, u.Cover, "covers/", true)
		if err != nil {
			discard()
			return Profile{}, err
		}
		params.BackgroundImage, fresh = &img.Medium, append(fresh, img.Medium)
	}
	if u.Login != nil && strings.TrimSpace(*u.Login) != "" {
		params.Login = trimmed(u.Login)
	}
	params.Work = limited(u.Work, limitWork)
	params.Education = limited(u.Education, limitEducation)
	params.About = limited(u.About, limitAbout)
	if u.Website != nil {
		website, err := normalizeWebsite(*u.Website)
		if err != nil {
			return Profile{}, err
		}
		params.Website = &website
	}
	if u.SetBirthDate {
		if u.BirthDate != nil {
			utc := u.BirthDate.UTC()
			params.BirthDate = &utc
		} else {
			params.ClearBirthDate = true
		}
	}
	if params.Login == nil && params.Status == nil && params.City == nil && params.Work == nil &&
		params.Education == nil && params.About == nil && params.Website == nil && !u.SetBirthDate &&
		params.Avatar == nil && params.BackgroundImage == nil {
		return Profile{}, apperr.New("Не предоставлены данные для обновления")
	}
	old, err := s.q.ProfileImages(ctx, sess.ID)
	if err != nil {
		discard()
		return Profile{}, err
	}
	row, err := s.q.UpdateProfile(ctx, params)
	if err != nil {
		discard()
		return Profile{}, err
	}
	// Старые файлы удаляются после записи; аватар по умолчанию и одинаковые картинки делят файл
	if params.Avatar != nil && old.Avatar != "" && old.Avatar != *params.Avatar {
		if used, err := s.q.AvatarUsedByOthers(ctx, userdb.AvatarUsedByOthersParams{Avatar: old.Avatar, ID: sess.ID}); err == nil && !used {
			s.files.Remove(old.Avatar, ".webp")
		}
	}
	if params.BackgroundImage != nil && old.BackgroundImage != "" && old.BackgroundImage != *params.BackgroundImage {
		if used, err := s.q.CoverUsedByOthers(ctx, userdb.CoverUsedByOthersParams{Cover: old.BackgroundImage, ID: sess.ID}); err == nil && !used {
			s.files.Remove(old.BackgroundImage, ".webp")
		}
	}
	p := toProfile(userdb.ProfileRow(row))
	httpx.FromContext(ctx).Forget(memoSession)
	return p, nil
}

// RemoveAvatar ставит вместо своей фотографии аватар по умолчанию (по номеру человека, как миграция 00021)
// и удаляет старый файл, если он больше никому не нужен. Возвращает путь нового аватара.
func (s *Service) RemoveAvatar(ctx context.Context) (string, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return "", err
	}
	old, err := s.q.ProfileImages(ctx, sess.ID)
	if err != nil {
		return "", err
	}
	avatar := defaultAvatars[sess.ID%len(defaultAvatars)]
	if old.Avatar == avatar {
		return avatar, nil
	}
	if _, err := s.q.UpdateProfile(ctx, userdb.UpdateProfileParams{ID: sess.ID, Avatar: &avatar}); err != nil {
		return "", err
	}
	if old.Avatar != "" && !strings.HasPrefix(old.Avatar, "/avatars/") {
		if used, err := s.q.AvatarUsedByOthers(ctx, userdb.AvatarUsedByOthersParams{Avatar: old.Avatar, ID: sess.ID}); err == nil && !used {
			s.files.Remove(old.Avatar, ".webp")
		}
	}
	httpx.FromContext(ctx).Forget(memoSession)
	return avatar, nil
}

// ---------- Почта и пароли ----------

var tokenTTL = map[string]time.Duration{"verify": 24 * time.Hour, "reset": time.Hour}

// issueEmailToken создаёт ссылку и гасит прежние неиспользованные того же типа.
func (s *Service) issueEmailToken(ctx context.Context, userID int, kind string) (string, error) {
	token, hash, err := newEmailToken()
	if err != nil {
		return "", err
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeleteUnusedEmailTokens(ctx, userdb.DeleteUnusedEmailTokensParams{UserId: userID, Type: kind}); err != nil {
			return err
		}
		return q.InsertEmailToken(ctx, userdb.InsertEmailTokenParams{UserId: userID, Type: kind, TokenHash: hash, ExpiresAt: time.Now().UTC().Add(tokenTTL[kind])})
	})
	if err != nil {
		return "", err
	}
	// Просроченные ссылки убираем, чтобы таблица не росла
	go func() {
		_ = s.q.DeleteExpiredEmailTokens(context.Background(), time.Now().UTC().Add(-24*time.Hour))
	}()
	return token, nil
}

type emailToken struct {
	id     int
	userID int
	email  string
	login  string
}

var errBadLink = apperr.New("Ссылка недействительна или устарела")

// findEmailToken — действующая ссылка нужного типа (не расходует её).
func (s *Service) findEmailToken(ctx context.Context, token, kind string) (emailToken, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return emailToken{}, errBadLink
	}
	row, err := s.q.ValidEmailToken(ctx, userdb.ValidEmailTokenParams{TokenHash: hashEmailToken(token), Type: kind, ExpiresAt: time.Now().UTC()})
	if db.IsNoRows(err) {
		return emailToken{}, errBadLink
	}
	return emailToken{id: row.ID, userID: row.UserID, email: row.Email, login: row.Login}, err
}

// consumeEmailToken атомарно гасит ссылку: два одновременных перехода не сработают оба.
func consumeEmailToken(ctx context.Context, q *userdb.Queries, id, userID int, kind string) error {
	now := time.Now().UTC()
	affected, err := q.ConsumeEmailToken(ctx, userdb.ConsumeEmailTokenParams{ID: id, UsedAt: &now})
	if err != nil {
		return err
	}
	if affected == 0 {
		return errBadLink
	}
	return q.ConsumeUserEmailTokens(ctx, userdb.ConsumeUserEmailTokensParams{UserId: userID, Type: kind, UsedAt: &now})
}

func (s *Service) sendVerification(ctx context.Context, userID int, email, login string) error {
	token, err := s.issueEmailToken(ctx, userID, "verify")
	if err != nil {
		return err
	}
	return s.mailer.SendVerification(ctx, email, login, token)
}

// ResendVerification — письмо «подтвердите почту» ещё раз (с лимитом).
func (s *Service) ResendVerification(ctx context.Context) (bool, error) {
	if err := s.limiter.Throttle(ctx, "emailSend", ratelimit.EmailSend, httpx.FromContext(ctx).IP()); err != nil {
		return false, err
	}
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	if err := s.limiter.Throttle(ctx, "emailResend", ratelimit.EmailResend, sess.ID); err != nil {
		return false, err
	}
	if sess.IsActivated {
		return false, apperr.New("Почта уже подтверждена")
	}
	if err := s.sendVerification(ctx, sess.ID, sess.Email, sess.Login); err != nil {
		return false, err
	}
	return true, nil
}

// VerifyEmail — переход по ссылке из письма.
func (s *Service) VerifyEmail(ctx context.Context, token string) (bool, error) {
	t, err := s.findEmailToken(ctx, token, "verify")
	if err != nil {
		return false, err
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := consumeEmailToken(ctx, q, t.id, t.userID, "verify"); err != nil {
			return err
		}
		return q.ActivateUser(ctx, t.userID)
	})
	return err == nil, err
}

// RequestPasswordReset всегда отвечает успехом: нельзя узнать, зарегистрирована ли почта.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) (bool, error) {
	email = strings.TrimSpace(email)
	if err := s.limiter.Throttle(ctx, "emailSend", ratelimit.EmailSend, httpx.FromContext(ctx).IP()); err != nil {
		return false, err
	}
	if err := s.limiter.Throttle(ctx, "passwordReset", ratelimit.PasswordReset, strings.ToLower(email)); err != nil {
		return false, err
	}
	if email == "" {
		return false, apperr.New("Укажите адрес почты")
	}
	if err := ValidateEmail(ctx, email, true); err != nil {
		return false, err
	}
	found, err := s.q.IDAndLoginByEmail(ctx, email)
	if db.IsNoRows(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	token, err := s.issueEmailToken(ctx, found.ID, "reset")
	if err != nil {
		return false, err
	}
	if err := s.mailer.SendPasswordReset(ctx, email, found.Login, token); err != nil {
		return false, err
	}
	return true, nil
}

// ResetPassword — новый пароль по ссылке из письма. Все сессии завершаются.
func (s *Service) ResetPassword(ctx context.Context, token, pass, pass2 string) (bool, error) {
	if err := s.limiter.Throttle(ctx, "passwordReset", ratelimit.PasswordReset, httpx.FromContext(ctx).IP()); err != nil {
		return false, err
	}
	if pass == "" || pass2 == "" {
		return false, apperr.New("У вас пустые поля")
	}
	if pass != pass2 {
		return false, apperr.New("Пароли не совпадают")
	}
	t, err := s.findEmailToken(ctx, token, "reset")
	if err != nil {
		return false, err
	}
	if err := AssertStrong(pass, t.email, t.login); err != nil {
		return false, err
	}
	hash, err := s.pw.Hash(pass)
	if err != nil {
		return false, err
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := consumeEmailToken(ctx, q, t.id, t.userID, "reset"); err != nil {
			return err
		}
		// Письмо пришло на почту — значит, адрес принадлежит человеку
		if err := q.SetPasswordAndActivate(ctx, userdb.SetPasswordAndActivateParams{ID: t.userID, Pass: hash}); err != nil {
			return err
		}
		return q.DeleteUserTokens(ctx, t.userID)
	})
	return err == nil, err
}

// ChangePassword — смена пароля из настроек (или первый пароль у аккаунта из соцсети, тогда oldPass не нужен):
// остальные устройства выходят, текущее получает новую сессию.
func (s *Service) ChangePassword(ctx context.Context, oldPass, pass, pass2 string) (bool, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	if err := s.limiter.Throttle(ctx, "passwordChange", ratelimit.PasswordChange, sess.ID); err != nil {
		return false, err
	}
	stored, err := s.q.PasswordHash(ctx, sess.ID)
	if err != nil {
		return false, err
	}
	// Аккаунт из соцсети без пароля: пароль задаётся впервые, текущего нет
	hasPassword := stored != ""
	if (hasPassword && oldPass == "") || pass == "" || pass2 == "" {
		return false, apperr.New("У вас пустые поля")
	}
	if pass != pass2 {
		return false, apperr.New("Пароли не совпадают")
	}
	if hasPassword && !s.pw.Verify(oldPass, stored) {
		return false, apperr.New("Текущий пароль указан неверно")
	}
	if s.pw.Verify(pass, stored) {
		return false, apperr.New("Новый пароль должен отличаться от текущего")
	}
	if err := AssertStrong(pass, sess.Email, sess.Login); err != nil {
		return false, err
	}
	hash, err := s.pw.Hash(pass)
	if err != nil {
		return false, err
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.SetPassword(ctx, userdb.SetPasswordParams{ID: sess.ID, Pass: hash}); err != nil {
			return err
		}
		if err := q.DeleteUserTokens(ctx, sess.ID); err != nil {
			return err
		}
		_, err := s.startSession(ctx, q, sess.ID, sess.Login, sess.Avatar)
		return err
	})
	return err == nil, err
}

// ---------- Мелочи ----------

func deref(v *int, fallback int) int {
	if v == nil {
		return fallback
	}
	return *v
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

func trimmed(v *string) *string {
	if v == nil {
		return nil
	}
	t := strings.TrimSpace(*v)
	return &t
}

func limited(v *string, n int) *string {
	if v == nil {
		return nil
	}
	t := truncate(strings.TrimSpace(*v), n)
	return &t
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// escapeLike экранирует % и _ в поиске: они должны искаться как обычные символы.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// AssertExists — ошибка «Пользователь не найден», если такого нет.
func (s *Service) AssertExists(ctx context.Context, id int) error {
	ok, err := s.q.UserExists(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.New("Пользователь не найден")
	}
	return nil
}

// ProfilesByIDs — публичные профили в порядке ids (без почты).
func (s *Service) ProfilesByIDs(ctx context.Context, ids []int) ([]Profile, error) {
	if len(ids) == 0 {
		return []Profile{}, nil
	}
	rows, err := s.q.ProfilesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]Profile, len(rows))
	for _, row := range rows {
		p := toProfile(userdb.ProfileRow(row))
		p.Email = ""
		byID[p.ID] = p
	}
	list := make([]Profile, 0, len(ids))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			list = append(list, p)
		}
	}
	return list, nil
}

// RequireVerified — вошедший пользователь с подтверждённой почтой: без этого нельзя публиковать
// записи, комментарии, фото, видео и музыку.
func (s *Service) RequireVerified(ctx context.Context) (Session, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return sess, err
	}
	if !sess.IsActivated {
		return sess, apperr.New("Подтвердите адрес почты, чтобы публиковать записи, комментарии и сообщения")
	}
	return sess, nil
}

// SetLastSeen — когда пользователь последний раз был в сети (пишет реалтайм при отключении).
func (s *Service) SetLastSeen(ctx context.Context, id int, at time.Time) error {
	at = at.UTC()
	return s.q.SetLastSeen(ctx, userdb.SetLastSeenParams{ID: id, LastSeenAt: &at})
}

// LastSeen — когда пользователь последний раз был в сети; ошибка, если его нет.
func (s *Service) LastSeen(ctx context.Context, id int) (*time.Time, error) {
	at, err := s.q.LastSeen(ctx, id)
	if db.IsNoRows(err) {
		return nil, apperr.New("Пользователь не найден")
	}
	return at, err
}

// SetSearch подключает полнотекстовый поиск.
func (s *Service) SetSearch(finder *searchindex.Service) { s.finder = finder }
