package user

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"anidale/internal/config"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/mail"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

const strongPass = "Фиолетовый-кит-плывёт-77"

// mailbox собирает ссылки из писем: без SMTP почтовик пишет их в журнал.
type mailbox struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *mailbox) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

var linkToken = regexp.MustCompile(`token=([A-Za-z0-9_%\-.~]+)`)

// last — токен из последнего письма.
func (b *mailbox) last(t *testing.T) string {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	all := linkToken.FindAllStringSubmatch(b.buf.String(), -1)
	if len(all) == 0 {
		t.Fatal("писем нет")
	}
	token, err := url.QueryUnescape(all[len(all)-1][1])
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func newService(t *testing.T) (*Service, *mailbox) {
	t.Helper()
	pool := testenv.DB(t)
	rdb, _ := testenv.Redis(t)
	box := &mailbox{}
	mailer := mail.New(config.SMTP{}, "http://localhost:5173", slog.New(slog.NewTextHandler(box, nil)))
	return NewService(testenv.Config(), pool, ratelimit.New(pool, rdb, testenv.Log()), mailer, testenv.Log()), box
}

// Регистрация проверяет MX почты по сети — в тестах домен считается рабочим.
func allowDomain(domain string) {
	mxCache.Lock()
	mxCache.m[domain] = mxEntry{ok: true, expires: time.Now().Add(time.Hour)}
	mxCache.Unlock()
}

func message(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Message
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// cookie — значение куки, поставленной в ответе.
func cookie(rec *httptest.ResponseRecorder, name string) (string, bool) {
	for _, c := range (&http.Response{Header: rec.Header()}).Cookies() {
		if c.Name == name {
			return c.Value, true
		}
	}
	return "", false
}

func uniqueEmail(t *testing.T) string {
	return strings.ToLower(strings.NewReplacer("/", "", " ", "").Replace(t.Name())) +
		time.Now().Format("150405.000000000") + "@anidale-test.ru"
}

// withSession — контекст запроса с куками, которые поставил прошлый ответ.
func withSession(t *testing.T, rec *httptest.ResponseRecorder) (context.Context, *httptest.ResponseRecorder) {
	t.Helper()
	refresh, ok := cookie(rec, cookieRefresh)
	if !ok || refresh == "" {
		t.Fatal("сервис не поставил refreshToken")
	}
	return testenv.Request(t, map[string]string{cookieRefresh: refresh})
}

func TestRegisterAndLogin(t *testing.T) {
	s, box := newService(t)
	allowDomain("anidale-test.ru")
	email := uniqueEmail(t)

	ctx, rec := testenv.Request(t, nil)
	auth, err := s.Register(ctx, email, strongPass, strongPass, true)
	if err != nil {
		t.Fatal(err)
	}
	if auth.ID == 0 || !strings.HasPrefix(auth.Login, "bot#") || auth.Avatar == "" {
		t.Errorf("регистрация: %+v", auth.Profile)
	}
	if _, ok := cookie(rec, cookieAccess); !ok {
		t.Error("нет accessToken")
	}

	// Кука из ответа — уже вход
	sessCtx, _ := withSession(t, rec)
	sess, err := s.Current(sessCtx)
	if err != nil || sess.ID != auth.ID || sess.IsActivated {
		t.Fatalf("сессия после регистрации: %+v, %v", sess, err)
	}
	if _, err := s.RequireVerified(sessCtx); err == nil {
		t.Error("неподтверждённая почта прошла RequireVerified")
	}

	// Письмо с подтверждением: по ссылке почта подтверждается один раз
	token := box.last(t)
	if ok, err := s.VerifyEmail(testenv.Guest(t), token); !ok || err != nil {
		t.Fatalf("подтверждение: %v", err)
	}
	if _, err := s.VerifyEmail(testenv.Guest(t), token); message(err) != message(errBadLink) {
		t.Errorf("ссылка сработала дважды: %v", err)
	}
	sessCtx, _ = withSession(t, rec)
	if _, err := s.RequireVerified(sessCtx); err != nil {
		t.Errorf("после подтверждения: %v", err)
	}

	// Та же почта второй раз не регистрируется
	if _, err := s.Register(testenv.Guest(t), email, strongPass, strongPass, true); message(err) != "E-mail занят" {
		t.Errorf("повторная регистрация: %v", err)
	}

	// Вход: неверный пароль, неизвестная почта, верный пароль
	if _, err := s.Login(testenv.Guest(t), email, strongPass+"!"); message(err) != "Не верный пароль." {
		t.Errorf("неверный пароль: %v", err)
	}
	if _, err := s.Login(testenv.Guest(t), "nobody-"+email, strongPass); message(err) != "Пользователь не найден" {
		t.Errorf("неизвестная почта: %v", err)
	}
	loginCtx, loginRec := testenv.Request(t, nil)
	got, err := s.Login(loginCtx, "  "+email+" ", strongPass)
	if err != nil || got.ID != auth.ID {
		t.Fatalf("вход: %+v, %v", got, err)
	}

	// Выход гасит сессию
	outCtx, _ := withSession(t, loginRec)
	if ok, err := s.Logout(outCtx); !ok || err != nil {
		t.Fatal(err)
	}
	afterCtx, _ := withSession(t, loginRec)
	if _, err := s.Current(afterCtx); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("после выхода сессия жива: %v", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	s, _ := newService(t)
	allowDomain("anidale-test.ru")
	email := uniqueEmail(t)
	cases := []struct {
		name, email, pass, pass2 string
		consent                  bool
		want                     string
	}{
		{"пустые поля", "", strongPass, strongPass, true, "У вас пустые поля"},
		{"пароли разные", email, strongPass, strongPass + "x", true, "Пароли не совпадают"},
		{"без согласия", email, strongPass, strongPass, false, "Нужно согласие на обработку персональных данных"},
		{"кривая почта", "not-an-email", strongPass, strongPass, true, "Некорректный формат email"},
		{"короткий пароль", email, "abc", "abc", true, "Пароль должен быть не короче"},
		{"популярный пароль", email, "password123", "password123", true, "популярен"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.Register(testenv.Guest(t), c.email, c.pass, c.pass2, c.consent)
			if !strings.Contains(message(err), c.want) {
				t.Errorf("ждали %q, получили %v", c.want, err)
			}
		})
	}
}

func TestCurrentRejectsBadTokens(t *testing.T) {
	s, _ := newService(t)
	u := testenv.NewUser(t)
	for name, token := range map[string]string{
		"пусто":         "",
		"мусор":         "abc.def.ghi",
		"чужая подпись": forged(t, u.ID),
		"нет в базе":    signed(t, u.ID),
	} {
		ctx, _ := testenv.Request(t, map[string]string{cookieRefresh: token})
		if _, err := s.Current(ctx); !errors.Is(err, apperr.Unauthorized) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.OptionalID(testenv.Guest(t)) != 0 {
		t.Error("у гостя есть id")
	}
	if s.OptionalID(testenv.Ctx(t, u)) != u.ID {
		t.Error("OptionalID не узнал пользователя")
	}
}

func forged(t *testing.T, id int) string {
	t.Helper()
	tok := tokens{refreshSecret: []byte("чужой-секрет-0123456789"), accessSecret: []byte("x")}
	pair, err := tok.issue(id, "x", "")
	if err != nil {
		t.Fatal(err)
	}
	return pair.Refresh
}

func signed(t *testing.T, id int) string {
	t.Helper()
	tok := tokens{refreshSecret: []byte(testenv.RefreshSecret), accessSecret: []byte(testenv.AccessSecret)}
	pair, err := tok.issue(id, "x", "")
	if err != nil {
		t.Fatal(err)
	}
	return pair.Refresh
}

func TestPasswordResetAndChange(t *testing.T) {
	s, box := newService(t)
	allowDomain("anidale-test.ru")
	email := uniqueEmail(t)
	ctx, rec := testenv.Request(t, nil)
	auth, err := s.Register(ctx, email, strongPass, strongPass, true)
	if err != nil {
		t.Fatal(err)
	}

	// Неизвестная почта: ответ тот же, письма нет
	before := strings.Count(box.buf.String(), "token=")
	if ok, err := s.RequestPasswordReset(testenv.Guest(t), "ghost-"+email); !ok || err != nil {
		t.Fatalf("сброс для неизвестной почты: %v, %v", ok, err)
	}
	if strings.Count(box.buf.String(), "token=") != before {
		t.Error("письмо ушло на незарегистрированную почту")
	}

	if ok, err := s.RequestPasswordReset(testenv.Guest(t), email); !ok || err != nil {
		t.Fatal(err)
	}
	token := box.last(t)
	const newPass = "Зелёный-утёс-над-рекой-42"
	if _, err := s.ResetPassword(testenv.Guest(t), token, newPass, newPass+"x"); message(err) != "Пароли не совпадают" {
		t.Errorf("разные пароли: %v", err)
	}
	if _, err := s.ResetPassword(testenv.Guest(t), "не-тот-токен", newPass, newPass); message(err) != message(errBadLink) {
		t.Errorf("чужой токен: %v", err)
	}
	if ok, err := s.ResetPassword(testenv.Guest(t), token, newPass, newPass); !ok || err != nil {
		t.Fatalf("сброс: %v", err)
	}
	// Все сессии завершены, почта считается подтверждённой
	old, _ := withSession(t, rec)
	if _, err := s.Current(old); !errors.Is(err, apperr.Unauthorized) {
		t.Error("сессия пережила сброс пароля")
	}
	if _, err := s.Login(testenv.Guest(t), email, strongPass); err == nil {
		t.Error("старый пароль подошёл")
	}
	loginCtx, loginRec := testenv.Request(t, nil)
	if _, err := s.Login(loginCtx, email, newPass); err != nil {
		t.Fatalf("вход с новым паролем: %v", err)
	}
	cur, _ := withSession(t, loginRec)
	if sess, _ := s.Current(cur); !sess.IsActivated || sess.ID != auth.ID {
		t.Errorf("после сброса: %+v", sess)
	}

	// Смена пароля: проверка текущего, новый должен отличаться, текущее устройство остаётся в сети
	cur, curRec := withSession(t, loginRec)
	if _, err := s.ChangePassword(cur, "неверный", strongPass, strongPass); message(err) != "Текущий пароль указан неверно" {
		t.Errorf("неверный текущий: %v", err)
	}
	if _, err := s.ChangePassword(cur, newPass, newPass, newPass); message(err) != "Новый пароль должен отличаться от текущего" {
		t.Errorf("тот же пароль: %v", err)
	}
	other, _ := withSession(t, loginRec) // «другое устройство» с той же сессией до смены
	if ok, err := s.ChangePassword(cur, newPass, strongPass, strongPass); !ok || err != nil {
		t.Fatalf("смена: %v", err)
	}
	if _, err := s.Current(other); !errors.Is(err, apperr.Unauthorized) {
		t.Error("старая сессия пережила смену пароля")
	}
	fresh, _ := withSession(t, curRec)
	if sess, err := s.Current(fresh); err != nil || sess.ID != auth.ID {
		t.Errorf("новая сессия после смены: %v", err)
	}
}

func TestProfile(t *testing.T) {
	s, _ := newService(t)
	me := testenv.NewUser(t)
	other := testenv.NewUser(t)
	ctx := testenv.Ctx(t, me)

	// Свою почту видно, чужую — нет
	if p, err := s.Find(ctx, me.ID); err != nil || p.Email != me.Email {
		t.Errorf("свой профиль: %+v, %v", p, err)
	}
	if p, err := s.Find(ctx, other.ID); err != nil || p.Email != "" {
		t.Errorf("чужой профиль: почта %q, %v", p.Email, err)
	}
	if _, err := s.Find(ctx, -1); message(err) != "Пользователь не найден" {
		t.Errorf("нет такого: %v", err)
	}

	str := func(v string) *string { return &v }
	if _, err := s.Update(ctx, Update{}); message(err) != "Не предоставлены данные для обновления" {
		t.Errorf("пустое обновление: %v", err)
	}
	if _, err := s.Update(ctx, Update{Website: str("javascript:alert(1)")}); err == nil {
		t.Error("принят сайт со схемой javascript:")
	}
	birth := time.Date(2000, 5, 17, 0, 0, 0, 0, time.UTC)
	p, err := s.Update(ctx, Update{Status: str("  привет  "), Website: str("anidale.ru"), About: str(strings.Repeat("я", 5000)),
		SetBirthDate: true, BirthDate: &birth})
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "привет" || p.Website != "https://anidale.ru" || p.BirthDate == nil || !p.BirthDate.Equal(birth) {
		t.Errorf("обновлённый профиль: %+v", p)
	}
	if n := len([]rune(p.About)); n != limitAbout {
		t.Errorf("о себе: %d символов, ждали обрезку до %d", n, limitAbout)
	}
	// Дата рождения стирается явно
	p, err = s.Update(ctx, Update{SetBirthDate: true})
	if err != nil || p.BirthDate != nil {
		t.Errorf("стирание даты: %v, %v", p.BirthDate, err)
	}

	// Списки и поиск по логину (без сервиса search — по подстроке)
	search := me.Login
	list, err := s.List(ctx, nil, nil, &search)
	if err != nil || len(list) != 1 || list[0].ID != me.ID || list[0].Email != "" {
		t.Errorf("поиск: %+v, %v", list, err)
	}
	if n, err := s.CountByLogin(ctx, me.Login); err != nil || n != 1 {
		t.Errorf("счёт: %d, %v", n, err)
	}
	// % в поиске — обычный символ, а не «что угодно»
	pct := "%"
	if list, _ := s.List(ctx, nil, nil, &pct); len(list) != 0 {
		t.Errorf("поиск по %%: %d", len(list))
	}

	got, err := s.ProfilesByIDs(ctx, []int{other.ID, -5, me.ID})
	if err != nil || len(got) != 2 || got[0].ID != other.ID || got[1].ID != me.ID {
		t.Errorf("ProfilesByIDs: %+v, %v", got, err)
	}
	if err := s.AssertExists(ctx, other.ID); err != nil {
		t.Error(err)
	}
	if err := s.AssertExists(ctx, -1); err == nil {
		t.Error("AssertExists принял несуществующего")
	}

	at := time.Now().Add(-time.Minute).Truncate(time.Millisecond)
	if err := s.SetLastSeen(ctx, me.ID, at); err != nil {
		t.Fatal(err)
	}
	if seen, err := s.LastSeen(ctx, me.ID); err != nil || seen == nil || seen.Sub(at).Abs() > time.Millisecond {
		t.Errorf("был в сети: %v, %v", seen, err)
	}
}

func TestRemoveAccount(t *testing.T) {
	s, _ := newService(t)
	u := testenv.NewUser(t)
	ctx := testenv.Ctx(t, u)
	if ok, err := s.Remove(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	if err := s.AssertExists(testenv.Guest(t), u.ID); err == nil {
		t.Error("аккаунт не удалён")
	}
	if _, err := s.Remove(testenv.Guest(t)); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("гость удалил аккаунт: %v", err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	s, _ := newService(t)
	u := testenv.NewUser(t)
	ctx := testenv.Guest(t) // один адрес на все попытки
	var err error
	for range ratelimit.Login.Max + 1 {
		_, err = s.Login(ctx, u.Email, "неверный-пароль")
	}
	if !strings.Contains(message(err), "Слишком много") {
		t.Errorf("после %d попыток: %v", ratelimit.Login.Max+1, err)
	}
}
