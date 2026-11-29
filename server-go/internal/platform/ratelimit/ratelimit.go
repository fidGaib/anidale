// Package ratelimit — ограничение частоты действий: подбор паролей, спам, заливка файлов в цикле.
//
// Счётчик живёт в Redis (общий для всех процессов, окно истекает само), а без Redis — в таблице
// "RateLimit". Окно фиксированное: первое обращение открывает его, по истечении счёт начинается заново.
package ratelimit

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"anidale/internal/platform/apperr"
)

type Policy struct {
	Max     int
	Window  time.Duration
	Message string
}

// Политики те же, что были у Node-сервера.
var (
	Login           = Policy{8, 15 * time.Minute, "Слишком много неудачных попыток входа"}
	LoginIP         = Policy{40, 15 * time.Minute, "Слишком много попыток входа с вашего адреса"}
	Registration    = Policy{10, time.Hour, "Слишком много регистраций с вашего адреса"}
	CreateCommunity = Policy{5, time.Hour, "Слишком много новых сообществ"}
	Post            = Policy{20, 10 * time.Minute, "Вы публикуете слишком часто"}
	Comment         = Policy{30, time.Minute, "Вы комментируете слишком часто"}
	Message         = Policy{60, time.Minute, "Вы отправляете сообщения слишком часто"}
	Upload          = Policy{40, 10 * time.Minute, "Вы загружаете файлы слишком часто"}
	Reaction        = Policy{120, time.Minute, "Слишком много оценок подряд"}
	Discussion      = Policy{30, 5 * time.Minute, "Вы пишете в обсуждениях слишком часто"}
	Join            = Policy{30, 10 * time.Minute, "Слишком много подписок подряд"}
	EmailSend       = Policy{5, time.Hour, "Слишком много писем с вашего адреса"}
	EmailResend     = Policy{3, time.Hour, "Письмо можно запросить не больше трёх раз в час"}
	PasswordReset   = Policy{3, time.Hour, "Слишком много запросов на восстановление пароля"}
	PasswordChange  = Policy{5, 15 * time.Minute, "Слишком много попыток смены пароля"}
	// UploadVolume — объём загрузок в мегабайтах за сутки (ThrottleN с весом = размер запроса):
	// 40 загрузок за 10 минут по 2 ГБ — это до 80 ГБ, без квоты один аккаунт забивал бы диск и бакет.
	UploadVolume = Policy{20 << 10, 24 * time.Hour, "Превышен суточный объём загрузок (20 ГБ)"}
)

const redisPrefix = "anidale:limit:"

// INCR и установка окна одним скриптом: одновременные обращения не обгоняют друг друга.
var hitScript = redis.NewScript(`
local count = redis.call('INCRBY', KEYS[1], ARGV[2])
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  ttl = tonumber(ARGV[1])
end
return {count, ttl}`)

type Limiter struct {
	db    *pgxpool.Pool
	redis *redis.Client
	log   *slog.Logger
}

func New(db *pgxpool.Pool, rdb *redis.Client, log *slog.Logger) *Limiter {
	return &Limiter{db: db, redis: rdb, log: log}
}

type result struct {
	allowed    bool
	retryAfter time.Duration
}

// Throttle считает действие и возвращает понятную ошибку, если лимит исчерпан.
// Сбой счётчиков действие не блокирует: лимиты не должны ронять сайт.
// key — имя политики, subject — кто действует (адрес, id, почта).
func (l *Limiter) Throttle(ctx context.Context, key string, p Policy, subject any) error {
	return l.ThrottleN(ctx, key, p, subject, 1)
}

// ThrottleN — как Throttle, но действие весит n (например, мегабайты загрузки), а не 1.
func (l *Limiter) ThrottleN(ctx context.Context, key string, p Policy, subject any, n int) error {
	full := fmt.Sprintf("%s:%v", key, subject)
	res, err := l.hit(ctx, full, p, max(n, 1))
	if err != nil {
		l.log.Error("не удалось проверить лимит", "key", full, "err", err)
		return nil
	}
	if res.allowed {
		return nil
	}
	// До секунды округляем, а не вверх: база хранит время с точностью до микросекунд, и окно в 10 минут
	// выходило 600,0000005 с — человеку писали «через 11 мин.»
	seconds := int(math.Max(1, res.retryAfter.Round(time.Second).Seconds()))
	wait := fmt.Sprintf("%d с.", seconds)
	if seconds >= 60 {
		wait = fmt.Sprintf("%d мин.", int(math.Ceil(float64(seconds)/60)))
	}
	return apperr.New(fmt.Sprintf("%s. Попробуйте через %s", p.Message, wait))
}

// Reset сбрасывает счётчик (например, после успешного входа).
func (l *Limiter) Reset(ctx context.Context, key string, subject any) {
	full := fmt.Sprintf("%s:%v", key, subject)
	if l.redis != nil {
		_ = l.redis.Del(ctx, redisPrefix+full).Err()
	}
	_, _ = l.db.Exec(ctx, `DELETE FROM "RateLimit" WHERE "key" = $1`, full)
}

func (l *Limiter) hit(ctx context.Context, key string, p Policy, n int) (result, error) {
	if l.redis != nil {
		values, err := hitScript.Run(ctx, l.redis, []string{redisPrefix + key}, p.Window.Milliseconds(), n).Int64Slice()
		if err == nil && len(values) == 2 {
			return result{allowed: values[0] <= int64(p.Max), retryAfter: time.Duration(values[1]) * time.Millisecond}, nil
		}
		l.log.Error("Redis: не удалось проверить лимит, считаем в базе", "key", key, "err", err)
	}
	return l.databaseHit(ctx, key, p, n)
}

// databaseHit — запасной путь: один INSERT … ON CONFLICT, время в UTC, как хранила Prisma.
func (l *Limiter) databaseHit(ctx context.Context, key string, p Policy, n int) (result, error) {
	now := time.Now().UTC()
	reset := now.Add(p.Window)
	var count int
	var resetAt time.Time
	err := l.db.QueryRow(ctx, `
		INSERT INTO "RateLimit" ("key", "count", "resetAt") VALUES ($1, $4, $3)
		ON CONFLICT ("key") DO UPDATE SET
		  "count"   = CASE WHEN "RateLimit"."resetAt" <= $2 THEN $4 ELSE "RateLimit"."count" + $4 END,
		  "resetAt" = CASE WHEN "RateLimit"."resetAt" <= $2 THEN $3 ELSE "RateLimit"."resetAt" END
		RETURNING "count", "resetAt"`, key, now, reset, n).Scan(&count, &resetAt)
	if err != nil {
		return result{}, err
	}
	// Изредка убираем давно закончившиеся окна, чтобы таблица не росла
	if rand.Float64() < 0.01 {
		go func() {
			_, _ = l.db.Exec(context.Background(), `DELETE FROM "RateLimit" WHERE "resetAt" < $1`, now.Add(-24*time.Hour))
		}()
	}
	return result{allowed: count <= p.Max, retryAfter: resetAt.Sub(now)}, nil
}
