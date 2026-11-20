package httpx

import (
	"log/slog"
	"net/http"
	"slices"
	"time"
)

// Chain оборачивает обработчик слоями: первый в списке — внешний.
func Chain(h http.Handler, layers ...func(http.Handler) http.Handler) http.Handler {
	for i := len(layers) - 1; i >= 0; i-- {
		h = layers[i](h)
	}
	return h
}

// CORS отвечает браузеру только для разрешённых адресов сайта и сам обрабатывает preflight.
func CORS(allowed []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Add("Vary", "Origin")
			if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(allowed, origin) {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
				h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, X-File-Name")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders — браузер не угадывает тип файла и не встраивает сайт во фреймы; HSTS на проде.
func SecurityHeaders(production bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			if production {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap нужен http.ResponseController (например, для отключения таймаутов на долгих загрузках).
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Logging пишет медленные и неудачные запросы; паника в обработчике превращается в 500, а не в падение.
func Logging(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				if p := recover(); p != nil {
					log.Error("паника в обработчике", "method", r.Method, "path", r.URL.Path, "panic", p)
					http.Error(sw, "Внутренняя ошибка сервера", http.StatusInternalServerError)
					return
				}
				took := time.Since(started)
				// WebSocket (101) живёт долго по своей природе: это не медленный запрос
				if sw.status >= 500 || (took > time.Second && sw.status != http.StatusSwitchingProtocols) {
					log.Warn("запрос", "method", r.Method, "path", r.URL.Path, "status", sw.status, "took", took)
				}
			}()
			next.ServeHTTP(sw, r)
		})
	}
}
