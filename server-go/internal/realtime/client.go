package realtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
)

// heartbeat — как часто сервер пингует браузер и продлевает присутствие.
const heartbeat = 30 * time.Second

// Users — что хабу нужно от модуля пользователей.
type Users interface {
	OptionalID(ctx context.Context) int
	SetLastSeen(ctx context.Context, id int, at time.Time) error
}

type client struct {
	id      string
	userID  int
	watched int
	send    chan []byte
}

// push кладёт событие в очередь отправки. Медленный клиент, у которого очередь забита,
// событие пропускает: один зависший браузер не должен тормозить остальных.
func (c *client) push(data []byte) {
	select {
	case c.send <- data:
	default:
	}
}

// Presence — событие о входе и выходе собеседника из сети.
type Presence struct {
	UserID     int        `json:"userId"`
	Online     bool       `json:"online"`
	LastSeenAt *time.Time `json:"lastSeenAt"`
}

// Handler — /ws. Вошедший пользователь узнаётся по куке входа, как при обычном запросе;
// гость тоже может подключиться и получать общие события (новые записи, счётчики).
func (h *Hub) Handler(users Users, allowedOrigins []string) http.Handler {
	patterns := make([]string, 0, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		if u, err := url.Parse(origin); err == nil && u.Host != "" {
			patterns = append(patterns, u.Host)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: patterns})
		if err != nil {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		raw := make([]byte, 8)
		_, _ = rand.Read(raw)
		c := &client{id: hex.EncodeToString(raw), userID: users.OptionalID(r.Context()), send: make(chan []byte, 64)}
		h.add(c)
		if c.userID != 0 && h.presence.connected(ctx, c.userID, c.id) {
			h.toWatchers(ctx, c.userID, "presence", Presence{UserID: c.userID, Online: true})
		}
		defer func() {
			h.remove(c)
			if c.userID != 0 && h.presence.disconnected(ctx, c.userID, c.id) {
				now := time.Now().UTC()
				h.toWatchers(ctx, c.userID, "presence", Presence{UserID: c.userID, Online: false, LastSeenAt: &now})
				if err := users.SetLastSeen(ctx, c.userID, now); err != nil {
					h.log.Error("не удалось записать время последнего визита", "user", c.userID, "err", err)
				}
			}
			conn.CloseNow()
		}()

		go h.writeLoop(ctx, cancel, conn, c)
		h.readLoop(ctx, conn, c)
	})
}

// writeLoop отправляет события и раз в 30 секунд пингует браузер, продлевая присутствие.
func (h *Hub) writeLoop(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, c *client) {
	defer cancel()
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-c.send:
			writeCtx, done := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, data)
			done()
			if err != nil {
				return
			}
		case <-ticker.C:
			pingCtx, done := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pingCtx)
			done()
			if err != nil {
				return
			}
			if c.userID != 0 {
				h.presence.touch(ctx, c.userID, c.id)
			}
		}
	}
}

// readLoop принимает от браузера «watch» (следить за присутствием собеседника) и «typing» («печатает…»).
func (h *Hub) readLoop(ctx context.Context, conn *websocket.Conn, c *client) {
	conn.SetReadLimit(4096)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			Type string `json:"type"`
			Data struct {
				UserID *int `json:"userId"`
				To     *int `json:"to"`
			} `json:"data"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "watch":
			target := 0
			if msg.Data.UserID != nil {
				target = *msg.Data.UserID
			}
			// Скрытое «в сети» и чёрный список: за присутствием не следим, событий не будет
			if target != 0 && h.policy != nil && !h.policy.CanWatch(ctx, c.userID, target) {
				target = 0
			}
			h.watch(c, target)
		case "typing":
			// Пересылаем собеседнику только от вошедшего отправителя
			if c.userID == 0 || msg.Data.To == nil || *msg.Data.To == c.userID {
				continue
			}
			if h.policy != nil && !h.policy.CanType(ctx, c.userID, *msg.Data.To) {
				continue
			}
			h.ToUsers(ctx, "typing", map[string]int{"from": c.userID}, *msg.Data.To)
		}
	}
}
