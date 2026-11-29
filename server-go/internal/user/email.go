package user

import (
	"context"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"anidale/internal/platform/apperr"
)

// Синтаксис почты: латинская локальная часть, домен с TLD из букв. Достаточно строго для формы входа,
// окончательную проверку делает письмо со ссылкой.
var emailPattern = regexp.MustCompile(`^[a-zA-Z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*\.[a-zA-Z]{2,}$`)

// Одноразовые почтовые ящики.
var blockedDomains = map[string]bool{
	"mailinator.com":    true,
	"10minutemail.com":  true,
	"guerrillamail.com": true,
	"tempmail.com":      true,
	"yopmail.com":       true,
}

type mxEntry struct {
	ok      bool
	expires time.Time
}

// mxCache — у домена есть почтовые серверы? Положительный ответ помним 5 минут, отрицательный — минуту.
var mxCache = struct {
	sync.Mutex
	m map[string]mxEntry
}{m: map[string]mxEntry{}}

// ValidateEmail проверяет формат адреса. checkMX — ещё и что домен принимает почту:
// нужно при регистрации и восстановлении пароля, но не при входе (сбой DNS не должен мешать войти).
func ValidateEmail(ctx context.Context, email string, checkMX bool) error {
	if email == "" {
		return apperr.New("Email не является строкой или пуст")
	}
	if len(email) > 254 {
		return apperr.New("Email превышает 254 символа")
	}
	if !emailPattern.MatchString(email) {
		return apperr.New("Некорректный формат email")
	}
	_, domain, _ := strings.Cut(email, "@")
	domain = strings.ToLower(domain)
	if blockedDomains[domain] {
		return apperr.New("Запрещённый домен (временная почта)")
	}
	if checkMX && !hasMX(ctx, domain) {
		return apperr.New("Домен не поддерживает почту (нет MX-записей)")
	}
	return nil
}

func hasMX(ctx context.Context, domain string) bool {
	now := time.Now()
	mxCache.Lock()
	if e, ok := mxCache.m[domain]; ok && e.expires.After(now) {
		mxCache.Unlock()
		return e.ok
	}
	if len(mxCache.m) > 10000 {
		mxCache.m = map[string]mxEntry{}
	}
	mxCache.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	records, err := net.DefaultResolver.LookupMX(ctx, domain)
	ok := err == nil && len(records) > 0
	ttl := 5 * time.Minute
	if !ok {
		ttl = time.Minute
	}
	mxCache.Lock()
	mxCache.m[domain] = mxEntry{ok: ok, expires: now.Add(ttl)}
	mxCache.Unlock()
	return ok
}
