// Package cache — кэш в Redis с общей версией.
//
// Любая правка данных увеличивает версию, и старые ключи просто перестают читаться
// (их добирает TTL) — не нужно перечислять и удалять ключи вручную.
// Без Redis кэш прозрачно выключен: значения каждый раз считаются заново.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

type Versioned struct {
	rdb    *redis.Client
	prefix string
	ttl    time.Duration
	log    *slog.Logger
}

func NewVersioned(rdb *redis.Client, prefix string, ttl time.Duration, log *slog.Logger) *Versioned {
	return &Versioned{rdb: rdb, prefix: prefix, ttl: ttl, log: log}
}

func (v *Versioned) version(ctx context.Context) (string, bool) {
	if v == nil || v.rdb == nil {
		return "", false
	}
	value, err := v.rdb.Get(ctx, v.prefix+":version").Result()
	if errors.Is(err, redis.Nil) {
		return "0", true
	}
	if err != nil {
		v.log.Error("Redis: не удалось прочитать версию кэша", "prefix", v.prefix, "err", err)
		return "", false
	}
	return value, true
}

// Load отдаёт значение из кэша, а при промахе вызывает load и запоминает результат.
func Load[T any](ctx context.Context, v *Versioned, name string, load func() (T, error)) (T, error) {
	current, ok := v.version(ctx)
	if !ok {
		return load()
	}
	key := fmt.Sprintf("%s:%s:%s", v.prefix, current, name)
	if raw, err := v.rdb.Get(ctx, key).Bytes(); err == nil {
		var value T
		if json.Unmarshal(raw, &value) == nil {
			return value, nil
		}
	}
	value, err := load()
	if err != nil {
		return value, err
	}
	if raw, err := json.Marshal(value); err == nil {
		if err := v.rdb.Set(ctx, key, raw, v.ttl).Err(); err != nil {
			v.log.Error("Redis: не удалось записать в кэш", "key", key, "err", err)
		}
	}
	return value, nil
}

// Invalidate помечает весь кэш устаревшим.
func (v *Versioned) Invalidate(ctx context.Context) {
	if v == nil || v.rdb == nil {
		return
	}
	if err := v.rdb.Incr(ctx, v.prefix+":version").Err(); err != nil {
		v.log.Error("Redis: не удалось сбросить кэш", "prefix", v.prefix, "err", err)
	}
}
