package ratelimit

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"anidale/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

var small = Policy{Max: 3, Window: time.Minute, Message: "Слишком часто"}

// Лимит одинаково работает в Redis и в запасном счётчике в базе.
func TestThrottle(t *testing.T) {
	pool := testenv.DB(t)
	rdb, mr := testenv.Redis(t)
	for name, l := range map[string]*Limiter{
		"redis": New(pool, rdb, testenv.Log()),
		"база":  New(pool, nil, testenv.Log()),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			subject := testenv.Unique(name)
			for i := range small.Max {
				if err := l.Throttle(ctx, "test", small, subject); err != nil {
					t.Fatalf("попытка %d: %v", i+1, err)
				}
			}
			err := l.Throttle(ctx, "test", small, subject)
			if err == nil || !strings.HasPrefix(err.Error(), "Слишком часто. Попробуйте через") {
				t.Fatalf("сверх лимита: %v", err)
			}
			// Другой субъект считается отдельно
			if err := l.Throttle(ctx, "test", small, subject+"-другой"); err != nil {
				t.Errorf("другой субъект: %v", err)
			}
			// Сброс открывает снова
			l.Reset(ctx, "test", subject)
			if err := l.Throttle(ctx, "test", small, subject); err != nil {
				t.Errorf("после сброса: %v", err)
			}
			// Вес действия: одно действие на весь лимит сразу
			if err := l.ThrottleN(ctx, "volume", small, subject, 3); err != nil {
				t.Errorf("вес 3 из 3: %v", err)
			}
			if err := l.ThrottleN(ctx, "volume", small, subject, 1); err == nil {
				t.Error("вес сверх лимита прошёл")
			}
		})
	}

	// Окно истекло — счёт заново
	l := New(pool, rdb, testenv.Log())
	ctx := context.Background()
	w := testenv.Unique("w")
	for range small.Max + 1 {
		_ = l.Throttle(ctx, "window", small, w)
	}
	mr.FastForward(small.Window + time.Second)
	if err := l.Throttle(ctx, "window", small, w); err != nil {
		t.Errorf("после окна: %v", err)
	}

	// Redis упал — считаем в базе, действие не блокируется сбоем
	mr.Close()
	if err := l.Throttle(ctx, "fallback", small, testenv.Unique("f")); err != nil {
		t.Errorf("без Redis: %v", err)
	}
}

func TestWaitMessage(t *testing.T) {
	l := New(testenv.DB(t), nil, testenv.Log())
	ctx := context.Background()
	long := Policy{Max: 1, Window: 10 * time.Minute, Message: "Подождите"}
	who := testenv.Unique("wait")
	_ = l.Throttle(ctx, "wait", long, who)
	err := l.Throttle(ctx, "wait", long, who)
	if err == nil || !strings.HasSuffix(err.Error(), "10 мин.") {
		t.Errorf("сообщение: %v", err)
	}
}
