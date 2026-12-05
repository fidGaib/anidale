// Package clientlog — ошибки JavaScript из браузеров пользователей. Клиент присылает их мутацией
// reportClientError, сервер пишет в журнал (journalctl -u anidale | grep "ошибка в браузере").
// Базу не трогаем: это сигнал «что-то сломалось», а не хранилище.
package clientlog

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"anidale/internal/platform/httpx"
	"anidale/internal/platform/ratelimit"
)

// perIP — сколько ошибок принимаем с одного адреса: сломанная страница в цикле не должна забить журнал.
var perIP = ratelimit.Policy{Max: 20, Window: 10 * time.Minute, Message: "Слишком много отчётов об ошибках"}

type Service struct {
	limiter *ratelimit.Limiter
	log     *slog.Logger
}

func New(limiter *ratelimit.Limiter, log *slog.Logger) *Service {
	return &Service{limiter: limiter, log: log}
}

// Report — записать ошибку. Сверх лимита отчёт молча отбрасывается: клиенту об этом знать незачем.
func (s *Service) Report(ctx context.Context, message, stack, url string) {
	req := httpx.FromContext(ctx)
	ip := req.IP()
	if s.limiter.Throttle(ctx, "clientError", perIP, ip) != nil {
		return
	}
	s.log.Warn("ошибка в браузере",
		"message", clip(message, 500), "url", clip(url, 300), "stack", clip(stack, 2000),
		"ua", clip(req.UserAgent(), 200), "ip", ip)
}

// clip — обрезать текст до n символов (переводы строк slog экранирует сам).
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
