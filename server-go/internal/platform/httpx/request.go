// Package httpx — общее для HTTP: сведения о запросе в контексте, куки, CORS, заголовки безопасности.
package httpx

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type ctxKey struct{}

// Request — то, что резолверам нужно от HTTP: куки, адрес клиента и способ поставить куку в ответ.
type Request struct {
	r          *http.Request
	w          http.ResponseWriter
	secure     bool
	trustProxy bool

	// Кэш на время запроса: GraphQL разрешает поля параллельно, и каждому может понадобиться,
	// например, текущий пользователь. Считаем его один раз.
	memoMu sync.Mutex
	memo   map[string]*memoEntry
}

type memoEntry struct {
	once  sync.Once
	value any
	err   error
}

// Memo вычисляет значение один раз за запрос. Вне HTTP просто вызывает fn.
func Memo[T any](q *Request, key string, fn func() (T, error)) (T, error) {
	if q == nil {
		return fn()
	}
	q.memoMu.Lock()
	if q.memo == nil {
		q.memo = map[string]*memoEntry{}
	}
	entry, ok := q.memo[key]
	if !ok {
		entry = &memoEntry{}
		q.memo[key] = entry
	}
	q.memoMu.Unlock()
	entry.once.Do(func() { entry.value, entry.err = fn() })
	value, _ := entry.value.(T)
	return value, entry.err
}

// Forget убирает значение из кэша запроса: например, после входа текущий пользователь сменился.
func (q *Request) Forget(key string) {
	if q == nil {
		return
	}
	q.memoMu.Lock()
	delete(q.memo, key)
	q.memoMu.Unlock()
}

// WithRequest кладёт сведения о запросе в контекст: дальше их достаёт FromContext.
func WithRequest(secure, trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			info := &Request{r: r, w: w, secure: secure, trustProxy: trustProxy}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, info)))
		})
	}
}

// FromContext — сведения о текущем запросе; nil вне HTTP (например, в фоновой задаче).
func FromContext(ctx context.Context) *Request {
	info, _ := ctx.Value(ctxKey{}).(*Request)
	return info
}

// Cookie — значение куки или пустая строка.
func (q *Request) Cookie(name string) string {
	if q == nil {
		return ""
	}
	c, err := q.r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// SetCookie ставит httpOnly-куку. SameSite=Lax защищает от CSRF, Secure — на проде (HTTPS).
// maxAge <= 0 удаляет куку.
func (q *Request) SetCookie(name, value string, maxAge time.Duration) {
	if q == nil {
		return
	}
	seconds := int(maxAge.Seconds())
	if maxAge <= 0 {
		seconds = -1
		value = ""
	}
	http.SetCookie(q.w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   seconds,
		HttpOnly: true,
		Secure:   q.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// UserAgent — заголовок User-Agent (пустая строка вне HTTP).
func (q *Request) UserAgent() string {
	if q == nil {
		return ""
	}
	return q.r.UserAgent()
}

// IP — адрес клиента. Заголовки прокси учитываем, только если сервер за своим nginx (TRUST_PROXY=1).
// Первый адрес X-Forwarded-For присылает сам клиент — ему верить нельзя: подставляя каждый раз новый,
// он обходил бы лимиты по адресу (вход, регистрация, сброс пароля). Поэтому — X-Real-IP, который nginx
// ставит из адреса соединения, а без него последний адрес X-Forwarded-For (его дописал наш прокси).
func (q *Request) IP() string {
	if q == nil {
		return "unknown"
	}
	if q.trustProxy {
		if real := strings.TrimSpace(q.r.Header.Get("X-Real-IP")); real != "" {
			return real
		}
		if forwarded := q.r.Header.Get("X-Forwarded-For"); forwarded != "" {
			parts := strings.Split(forwarded, ",")
			if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
				return last
			}
		}
	}
	host, _, err := net.SplitHostPort(q.r.RemoteAddr)
	if err != nil {
		return q.r.RemoteAddr
	}
	return host
}
