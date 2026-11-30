// Package realtime — события в реальном времени: новые сообщения, уведомления, «печатает…»,
// присутствие «в сети». Вместо Socket.IO — обычный WebSocket на /ws с сообщениями {type, data}.
//
// Событие адресуется пользователю (всем его вкладкам), всем подключённым или тем, кто следит
// за присутствием человека. Между процессами сервера события идут через Redis pub/sub,
// без Redis — внутри одного процесса.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"

	"github.com/redis/go-redis/v9"
)

const channel = "anidale:go:events"

// envelope — событие с адресатами, как оно идёт через Redis.
type envelope struct {
	Users    []int           `json:"users,omitempty"`
	All      bool            `json:"all,omitempty"`
	Except   []int           `json:"except,omitempty"`
	Presence int             `json:"presence,omitempty"`
	Type     string          `json:"type"`
	Data     json.RawMessage `json:"data"`
}

// message — то, что получает браузер.
type message struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type Hub struct {
	rdb *redis.Client
	log *slog.Logger

	mu       sync.RWMutex
	clients  map[*client]struct{}
	byUser   map[int]map[*client]struct{}
	watchers map[int]map[*client]struct{}

	presence *presence
	policy   Policy
}

// Policy — чёрный список и приватность: за чьим присутствием можно следить и кому слать «печатает…».
type Policy interface {
	CanWatch(ctx context.Context, viewer, target int) bool
	CanType(ctx context.Context, from, to int) bool
}

// SetPolicy подключает правила приватности; без них ограничений нет.
func (h *Hub) SetPolicy(p Policy) { h.policy = p }

func NewHub(rdb *redis.Client, log *slog.Logger) *Hub {
	return &Hub{
		rdb: rdb, log: log,
		clients:  map[*client]struct{}{},
		byUser:   map[int]map[*client]struct{}{},
		watchers: map[int]map[*client]struct{}{},
		presence: newPresence(rdb, log),
	}
}

// Run слушает события других процессов через Redis. Без Redis ничего не делает.
func (h *Hub) Run(ctx context.Context) {
	if h.rdb == nil {
		return
	}
	sub := h.rdb.Subscribe(ctx, channel)
	defer sub.Close()
	for {
		msg, err := sub.ReceiveMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			h.log.Error("realtime: обрыв подписки Redis", "err", err)
			continue
		}
		var env envelope
		if json.Unmarshal([]byte(msg.Payload), &env) == nil {
			h.deliver(env)
		}
	}
}

// ToUsers — событие пользователям (всем их вкладкам).
func (h *Hub) ToUsers(ctx context.Context, event string, data any, users ...int) {
	h.publish(ctx, envelope{Users: users, Type: event}, data)
}

// ToAll — событие всем подключённым (новые записи, счётчики лайков).
func (h *Hub) ToAll(ctx context.Context, event string, data any) {
	h.publish(ctx, envelope{All: true, Type: event}, data)
}

// ToAllExcept — событие всем подключённым, кроме вкладок перечисленных пользователей
// (запись не рассылается тем, кто в чёрном списке у автора или занёс туда автора).
func (h *Hub) ToAllExcept(ctx context.Context, event string, data any, except ...int) {
	h.publish(ctx, envelope{All: true, Except: except, Type: event}, data)
}

// toWatchers — событие тем, кто открыл чат с userID и следит за его присутствием.
func (h *Hub) toWatchers(ctx context.Context, userID int, event string, data any) {
	h.publish(ctx, envelope{Presence: userID, Type: event}, data)
}

func (h *Hub) publish(ctx context.Context, env envelope, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		h.log.Error("realtime: не удалось упаковать событие", "type", env.Type, "err", err)
		return
	}
	env.Data = raw
	if h.rdb != nil {
		payload, _ := json.Marshal(env)
		if err := h.rdb.Publish(ctx, channel, payload).Err(); err == nil {
			return // доставит Run, в том числе этому процессу
		}
		h.log.Error("realtime: Redis недоступен, доставляем только в этом процессе", "type", env.Type)
	}
	h.deliver(env)
}

// deliver раздаёт событие подключениям этого процесса.
func (h *Hub) deliver(env envelope) {
	out, err := json.Marshal(message{Type: env.Type, Data: env.Data})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	targets := map[*client]struct{}{}
	switch {
	case env.All:
		targets = h.clients
	case env.Presence != 0:
		targets = h.watchers[env.Presence]
	default:
		for _, id := range env.Users {
			for c := range h.byUser[id] {
				targets[c] = struct{}{}
			}
		}
	}
	for c := range targets {
		if c.userID != 0 && slices.Contains(env.Except, c.userID) {
			continue
		}
		c.push(out)
	}
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = struct{}{}
	if c.userID != 0 {
		if h.byUser[c.userID] == nil {
			h.byUser[c.userID] = map[*client]struct{}{}
		}
		h.byUser[c.userID][c] = struct{}{}
	}
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
	if set := h.byUser[c.userID]; set != nil {
		delete(set, c)
		if len(set) == 0 {
			delete(h.byUser, c.userID)
		}
	}
	h.unwatchLocked(c)
}

// watch — подписка на присутствие собеседника открытого чата: одна за раз.
func (h *Hub) watch(c *client, target int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.unwatchLocked(c)
	if target == 0 {
		return
	}
	c.watched = target
	if h.watchers[target] == nil {
		h.watchers[target] = map[*client]struct{}{}
	}
	h.watchers[target][c] = struct{}{}
}

func (h *Hub) unwatchLocked(c *client) {
	if c.watched == 0 {
		return
	}
	if set := h.watchers[c.watched]; set != nil {
		delete(set, c)
		if len(set) == 0 {
			delete(h.watchers, c.watched)
		}
	}
	c.watched = 0
}

// IsOnline — есть ли у пользователя открытые подключения (в любом процессе).
func (h *Hub) IsOnline(ctx context.Context, userID int) bool { return h.presence.isOnline(ctx, userID) }

// Online — кто из списка сейчас в сети.
func (h *Hub) Online(ctx context.Context, ids []int) map[int]bool { return h.presence.online(ctx, ids) }
