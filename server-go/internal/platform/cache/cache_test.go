package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"anidale/internal/testenv"
)

func TestLoadAndInvalidate(t *testing.T) {
	rdb, mr := testenv.Redis(t)
	v := NewVersioned(rdb, "test", time.Minute, testenv.Log())
	ctx := context.Background()
	calls := 0
	load := func() ([]int, error) { calls++; return []int{calls}, nil }

	first, _ := Load(ctx, v, "list", load)
	second, _ := Load(ctx, v, "list", load)
	if calls != 1 || first[0] != 1 || second[0] != 1 {
		t.Errorf("второе чтение не из кэша: %d вызовов, %v %v", calls, first, second)
	}
	v.Invalidate(ctx)
	if got, _ := Load(ctx, v, "list", load); calls != 2 || got[0] != 2 {
		t.Errorf("после сброса: %d вызовов, %v", calls, got)
	}
	// Ошибка загрузки не кэшируется
	boom := errors.New("база недоступна")
	if _, err := Load(ctx, v, "broken", func() (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Errorf("ошибка: %v", err)
	}
	if got, err := Load(ctx, v, "broken", func() (int, error) { return 7, nil }); err != nil || got != 7 {
		t.Errorf("после ошибки: %v, %v", got, err)
	}
	// Срок жизни
	mr.FastForward(2 * time.Minute)
	if _, _ = Load(ctx, v, "list", load); calls != 3 {
		t.Errorf("после истечения срока: %d вызовов", calls)
	}
}

// Без Redis кэша нет, но всё работает.
func TestWithoutRedis(t *testing.T) {
	ctx := context.Background()
	for _, v := range []*Versioned{nil, NewVersioned(nil, "x", time.Minute, testenv.Log())} {
		calls := 0
		for range 2 {
			if _, err := Load(ctx, v, "k", func() (int, error) { calls++; return calls, nil }); err != nil {
				t.Fatal(err)
			}
		}
		if calls != 2 {
			t.Errorf("без Redis: %d вызовов", calls)
		}
		v.Invalidate(ctx)
	}
	// Redis упал — грузим напрямую
	rdb, mr := testenv.Redis(t)
	v := NewVersioned(rdb, "down", time.Minute, testenv.Log())
	mr.Close()
	if got, err := Load(ctx, v, "k", func() (string, error) { return "ок", nil }); err != nil || got != "ок" {
		t.Errorf("Redis упал: %q, %v", got, err)
	}
}
