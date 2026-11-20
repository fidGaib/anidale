package realtime

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Присутствие: у каждого пользователя в Redis набор подключений с «сроком годности» (те же ключи,
// что у Node-сервера). Подключение продлевается раз в 30 секунд; упавший процесс не оставит
// человека «в сети» навсегда — запись истечёт сама. Без Redis — память процесса.
const presenceTTL = 90 * time.Second

type presence struct {
	rdb *redis.Client
	log *slog.Logger

	mu    sync.Mutex
	local map[int]map[string]struct{}
}

func newPresence(rdb *redis.Client, log *slog.Logger) *presence {
	return &presence{rdb: rdb, log: log, local: map[int]map[string]struct{}{}}
}

func key(userID int) string { return "anidale:presence:" + strconv.Itoa(userID) }

// connected отмечает подключение; true — это первое подключение (человек только что появился в сети).
func (p *presence) connected(ctx context.Context, userID int, conn string) bool {
	if p.rdb != nil {
		now := time.Now()
		pipe := p.rdb.TxPipeline()
		pipe.ZAdd(ctx, key(userID), redis.Z{Score: float64(now.Add(presenceTTL).UnixMilli()), Member: conn})
		pipe.ZRemRangeByScore(ctx, key(userID), "-inf", strconv.FormatInt(now.UnixMilli(), 10))
		count := pipe.ZCard(ctx, key(userID))
		pipe.PExpire(ctx, key(userID), presenceTTL)
		if _, err := pipe.Exec(ctx); err == nil {
			return count.Val() == 1
		}
		p.log.Error("Redis: не удалось отметить подключение")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.local[userID] == nil {
		p.local[userID] = map[string]struct{}{}
	}
	p.local[userID][conn] = struct{}{}
	return len(p.local[userID]) == 1
}

// disconnected убирает подключение; true — это было последнее (человек вышел из сети).
func (p *presence) disconnected(ctx context.Context, userID int, conn string) bool {
	if p.rdb != nil {
		if err := p.rdb.ZRem(ctx, key(userID), conn).Err(); err == nil {
			count, err := p.rdb.ZCard(ctx, key(userID)).Result()
			if err == nil {
				if count > 0 {
					return false
				}
				p.rdb.Del(ctx, key(userID))
				return true
			}
		}
		p.log.Error("Redis: не удалось отметить отключение")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.local[userID], conn)
	if len(p.local[userID]) > 0 {
		return false
	}
	delete(p.local, userID)
	return true
}

// touch продлевает подключение.
func (p *presence) touch(ctx context.Context, userID int, conn string) {
	if p.rdb == nil {
		return
	}
	pipe := p.rdb.TxPipeline()
	pipe.ZAddXX(ctx, key(userID), redis.Z{Score: float64(time.Now().Add(presenceTTL).UnixMilli()), Member: conn})
	pipe.PExpire(ctx, key(userID), presenceTTL)
	_, _ = pipe.Exec(ctx)
}

func (p *presence) isOnline(ctx context.Context, userID int) bool {
	return p.online(ctx, []int{userID})[userID]
}

func (p *presence) online(ctx context.Context, ids []int) map[int]bool {
	result := make(map[int]bool, len(ids))
	if len(ids) == 0 {
		return result
	}
	if p.rdb != nil {
		now := strconv.FormatInt(time.Now().UnixMilli(), 10)
		pipe := p.rdb.Pipeline()
		cards := make([]*redis.IntCmd, len(ids))
		for i, id := range ids {
			pipe.ZRemRangeByScore(ctx, key(id), "-inf", now)
			cards[i] = pipe.ZCard(ctx, key(id))
		}
		if _, err := pipe.Exec(ctx); err == nil || err == redis.Nil {
			for i, id := range ids {
				result[id] = cards[i].Val() > 0
			}
			return result
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range ids {
		result[id] = len(p.local[id]) > 0
	}
	return result
}
