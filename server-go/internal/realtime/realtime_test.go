package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"anidale/internal/testenv"
)

// users — кто подключился: id из заголовка X-User (0 — гость).
type users struct {
	mu   sync.Mutex
	seen map[int]time.Time
}

func (u *users) OptionalID(ctx context.Context) int {
	r, _ := ctx.Value(reqKey{}).(*http.Request)
	if r == nil {
		return 0
	}
	id, _ := strconv.Atoi(r.Header.Get("X-User"))
	return id
}

func (u *users) SetLastSeen(_ context.Context, id int, at time.Time) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.seen[id] = at
	return nil
}

func (u *users) lastSeen(id int) (time.Time, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	at, ok := u.seen[id]
	return at, ok
}

type reqKey struct{}

// server — процесс сайта: свой Hub на общем Redis.
func server(t *testing.T, hub *Hub, u *users) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go hub.Run(ctx)
	h := hub.Handler(u, []string{"http://localhost:5173"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), reqKey{}, r)))
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

type socket struct {
	t    *testing.T
	conn *websocket.Conn
	in   chan message
}

func dial(t *testing.T, url string, userID int) *socket {
	t.Helper()
	h := http.Header{}
	if userID != 0 {
		h.Set("X-User", strconv.Itoa(userID))
	}
	conn, _, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	s := &socket{t: t, conn: conn, in: make(chan message, 32)}
	go func() {
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				close(s.in)
				return
			}
			var m message
			if json.Unmarshal(data, &m) == nil {
				s.in <- m
			}
		}
	}()
	t.Cleanup(func() { conn.CloseNow() })
	return s
}

func (s *socket) send(v any) {
	s.t.Helper()
	data, _ := json.Marshal(v)
	if err := s.conn.Write(context.Background(), websocket.MessageText, data); err != nil {
		s.t.Fatal(err)
	}
}

// expect ждёт событие type; другие события пропускаются.
func (s *socket) expect(event string) json.RawMessage {
	s.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case m, ok := <-s.in:
			if !ok {
				s.t.Fatalf("сокет закрыт, ждали %s", event)
			}
			if m.Type == event {
				return m.Data
			}
		case <-timeout:
			s.t.Fatalf("не дождались %s", event)
		}
	}
}

// silent — за короткое время событие type не пришло.
func (s *socket) silent(event string) {
	s.t.Helper()
	timeout := time.After(300 * time.Millisecond)
	for {
		select {
		case m, ok := <-s.in:
			if ok && m.Type == event {
				s.t.Errorf("пришло лишнее событие %s: %s", event, m.Data)
				return
			}
			if !ok {
				return
			}
		case <-timeout:
			return
		}
	}
}

// waitFor ждёт условия (подключение регистрируется асинхронно).
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("не дождались: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// События доходят через Redis до подключений в другом процессе, адресно и всем.
func TestDeliveryAcrossProcesses(t *testing.T) {
	rdb, _ := testenv.Redis(t)
	u := &users{seen: map[int]time.Time{}}
	hubA, hubB := NewHub(rdb, testenv.Log()), NewHub(rdb, testenv.Log())
	urlA, urlB := server(t, hubA, u), server(t, hubB, u)

	alice := dial(t, urlA, 1)
	bob := dial(t, urlB, 2)
	guest := dial(t, urlB, 0)
	waitFor(t, "подключения", func() bool { return hubA.IsOnline(context.Background(), 1) && hubB.IsOnline(context.Background(), 2) })
	// Подписка Run на Redis асинхронна: ждём, пока событие из A дойдёт до B
	waitFor(t, "подписки", func() bool {
		hubA.ToUsers(context.Background(), "ping", map[string]int{}, 2)
		select {
		case m := <-bob.in:
			return m.Type == "ping"
		case <-time.After(50 * time.Millisecond):
			return false
		}
	})

	hubA.ToUsers(context.Background(), "notification", map[string]string{"text": "привет"}, 2)
	if data := bob.expect("notification"); !strings.Contains(string(data), "привет") {
		t.Errorf("данные: %s", data)
	}
	alice.silent("notification")

	hubB.ToAll(context.Background(), "newPost", map[string]int{"id": 7})
	for _, s := range []*socket{alice, bob, guest} {
		s.expect("newPost")
	}
	if online := hubA.Online(context.Background(), []int{1, 2, 3}); !online[1] || !online[2] || online[3] {
		t.Errorf("в сети: %v", online)
	}
}

func TestPresenceAndTyping(t *testing.T) {
	rdb, _ := testenv.Redis(t)
	u := &users{seen: map[int]time.Time{}}
	hub := NewHub(rdb, testenv.Log())
	url := server(t, hub, u)

	watcher := dial(t, url, 1)
	waitFor(t, "наблюдатель", func() bool { return hub.IsOnline(context.Background(), 1) })
	watcher.send(map[string]any{"type": "watch", "data": map[string]int{"userId": 2}})
	waitFor(t, "подписка на присутствие", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.watchers[2]) == 1
	})

	peer := dial(t, url, 2)
	if data := watcher.expect("presence"); !strings.Contains(string(data), `"online":true`) {
		t.Errorf("в сети: %s", data)
	}

	// «Печатает…» уходит адресату; гостю и самому себе — нет
	peer.send(map[string]any{"type": "typing", "data": map[string]int{"to": 1}})
	if data := watcher.expect("typing"); !strings.Contains(string(data), `"from":2`) {
		t.Errorf("typing: %s", data)
	}
	peer.send(map[string]any{"type": "typing", "data": map[string]int{"to": 2}})
	peer.silent("typing")
	peer.send("не json")

	// Отключение: наблюдатель видит «не в сети», время визита записано
	peer.conn.Close(websocket.StatusNormalClosure, "")
	if data := watcher.expect("presence"); !strings.Contains(string(data), `"online":false`) {
		t.Errorf("не в сети: %s", data)
	}
	waitFor(t, "время визита", func() bool { _, ok := u.lastSeen(2); return ok })
	if hub.IsOnline(context.Background(), 2) {
		t.Error("отключённый в сети")
	}
}

// Без Redis события и присутствие — в пределах своего процесса.
func TestWithoutRedis(t *testing.T) {
	u := &users{seen: map[int]time.Time{}}
	hub := NewHub(nil, testenv.Log())
	url := server(t, hub, u)
	s := dial(t, url, 5)
	waitFor(t, "подключение", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.byUser[5]) == 1
	})
	hub.ToUsers(context.Background(), "hello", 1, 5)
	s.expect("hello")
	if !hub.IsOnline(context.Background(), 5) {
		t.Error("без Redis подключённый не в сети")
	}
	s.conn.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "отключение", func() bool { return !hub.IsOnline(context.Background(), 5) })
}

// policy — 2 скрыл «в сети», 3 в чёрном списке у 1.
type policy struct{}

func (policy) CanWatch(_ context.Context, _, target int) bool { return target != 2 }
func (policy) CanType(_ context.Context, from, to int) bool   { return !(from == 3 && to == 1) }

// Приватность на сервере: за скрытым присутствием не следят, «печатает…» от заблокированного
// не доходит, событие «всем, кроме» обходит перечисленных.
func TestPolicy(t *testing.T) {
	rdb, _ := testenv.Redis(t)
	u := &users{seen: map[int]time.Time{}}
	hub := NewHub(rdb, testenv.Log())
	hub.SetPolicy(policy{})
	url := server(t, hub, u)

	watcher := dial(t, url, 1)
	waitFor(t, "наблюдатель", func() bool { return hub.IsOnline(context.Background(), 1) })
	watcher.send(map[string]any{"type": "watch", "data": map[string]int{"userId": 2}})
	hidden := dial(t, url, 2)
	blocked := dial(t, url, 3)
	waitFor(t, "подключения", func() bool { return hub.IsOnline(context.Background(), 2) && hub.IsOnline(context.Background(), 3) })
	watcher.silent("presence")
	hub.mu.RLock()
	watching := len(hub.watchers[2])
	hub.mu.RUnlock()
	if watching != 0 {
		t.Error("слежение за скрытым присутствием принято")
	}

	blocked.send(map[string]any{"type": "typing", "data": map[string]int{"to": 1}})
	watcher.silent("typing")
	hidden.send(map[string]any{"type": "typing", "data": map[string]int{"to": 1}})
	watcher.expect("typing")

	// Подписка Run на Redis асинхронна: ждём первое событие
	waitFor(t, "подписки", func() bool {
		hub.ToUsers(context.Background(), "ping", map[string]int{}, 1)
		select {
		case m := <-watcher.in:
			return m.Type == "ping"
		case <-time.After(50 * time.Millisecond):
			return false
		}
	})
	hub.ToAllExcept(context.Background(), "newPost", map[string]int{"id": 1}, 3)
	watcher.expect("newPost")
	hidden.expect("newPost")
	blocked.silent("newPost")
}
