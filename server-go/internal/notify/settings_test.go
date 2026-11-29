package notify_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"anidale/internal/notify"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

// events слушает канал Redis, через который Hub рассылает события по сокетам всех процессов:
// что сюда не попало, ни одна вкладка не получит.
func events(t *testing.T, rdb *redis.Client) <-chan string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	sub := rdb.Subscribe(ctx, "anidale:go:events")
	if _, err := sub.Receive(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = sub.Close() })
	out := make(chan string, 16)
	go func() {
		for msg := range sub.Channel() {
			var env struct {
				Users []int `json:"users"`
				Type  string
				Data  struct {
					Notification notify.Notification `json:"notification"`
				}
			}
			if json.Unmarshal([]byte(msg.Payload), &env) == nil && env.Type == "notification" {
				out <- env.Data.Notification.Type
			}
		}
	}()
	return out
}

// next — тип следующего уведомления в сокете; "" — за полсекунды ничего не пришло.
func next(ch <-chan string) string {
	select {
	case kind := <-ch:
		return kind
	case <-time.After(500 * time.Millisecond):
		return ""
	}
}

func types(t *testing.T, s *notify.Service, ctx context.Context) []string {
	t.Helper()
	list, err := s.List(ctx, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, n := range list {
		out = append(out, n.Type)
	}
	return out
}

func TestSettingsDefaultAllEnabled(t *testing.T) {
	d := testsvc.New(t)
	ctx := testenv.Ctx(t, testenv.NewUser(t))
	list, err := d.Notify.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(notify.Kinds) {
		t.Fatalf("настроек %d, видов %d", len(list), len(notify.Kinds))
	}
	for _, s := range list {
		if !s.Enabled {
			t.Errorf("%s выключен по умолчанию", s.Type)
		}
	}
	if _, err := d.Notify.SetSetting(ctx, "nonsense", false); err == nil {
		t.Error("неизвестный вид принят")
	}
	if _, err := d.Notify.Settings(testenv.Guest(t)); err == nil {
		t.Error("гость читает настройки")
	}
}

func TestMutedKindIsNotCreatedNorDelivered(t *testing.T) {
	d := testsvc.New(t)
	ws := events(t, d.Redis)
	owner, fan := testenv.NewUser(t), testenv.NewUser(t)
	octx, fctx := testenv.Ctx(t, owner), testenv.Ctx(t, fan)

	// Включённый вид приходит и по сокету, и в список
	d.Notify.Notify(fctx, owner.ID, fan.ID, "comment", notify.Data{Text: "привет"})
	if got := next(ws); got != "comment" {
		t.Fatalf("в сокет пришло %q, ждали comment", got)
	}

	// Выключили комментарии: новые не пишутся и не рассылаются, лайки по-прежнему приходят
	if s, err := d.Notify.SetSetting(octx, "comment", false); err != nil || s.Enabled {
		t.Fatalf("выключение: %+v, %v", s, err)
	}
	d.Notify.Notify(fctx, owner.ID, fan.ID, "comment", notify.Data{Text: "ещё"})
	d.Notify.Notify(fctx, owner.ID, fan.ID, "like", notify.Data{})
	if got := next(ws); got != "like" {
		t.Fatalf("в сокет пришло %q, ждали like (comment выключен)", got)
	}
	if got := next(ws); got != "" {
		t.Errorf("лишнее событие в сокете: %q", got)
	}
	if got := types(t, d.Notify, octx); !slices.Equal(got, []string{"like", "comment"}) {
		t.Errorf("уведомления: %v", got)
	}
	settings, _ := d.Notify.Settings(octx)
	for _, s := range settings {
		if s.Enabled != (s.Type != "comment") {
			t.Errorf("настройка %s = %v", s.Type, s.Enabled)
		}
	}

	// Настройка своя у каждого: у фаната комментарии включены
	d.Notify.Notify(octx, fan.ID, owner.ID, "comment", notify.Data{Text: "ответ"})
	if got := next(ws); got != "comment" {
		t.Errorf("фанату пришло %q", got)
	}

	// Включили обратно — снова приходят
	if _, err := d.Notify.SetSetting(octx, "comment", true); err != nil {
		t.Fatal(err)
	}
	d.Notify.Notify(fctx, owner.ID, fan.ID, "comment", notify.Data{Text: "снова"})
	if got := next(ws); got != "comment" {
		t.Errorf("после включения пришло %q", got)
	}
}

func TestMutedEpisodeSkipsOnlyThatUser(t *testing.T) {
	d := testsvc.New(t)
	ws := events(t, d.Redis)
	admin, watcher, muted := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	mctx := testenv.Ctx(t, muted)
	if _, err := d.Notify.SetSetting(mctx, "episode", false); err != nil {
		t.Fatal(err)
	}
	var releaseID, episodeID int
	pool := testenv.DB(t)
	if err := pool.QueryRow(context.Background(), `INSERT INTO "AnimeRelease" (title, year, season, type, "ageRating", poster, "updatedAt")
		VALUES ('Релиз', 2024, 'Осень', 'ТВ', '16+', '', now()) RETURNING id`).Scan(&releaseID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `INSERT INTO "AnimeEpisode" ("releaseId", number) VALUES ($1, 1) RETURNING id`,
		releaseID).Scan(&episodeID); err != nil {
		t.Fatal(err)
	}
	d.Notify.NotifyEpisode(testenv.Ctx(t, admin), admin.ID, releaseID, episodeID, "Серия 1", []int{watcher.ID, muted.ID})
	if got := next(ws); got != "episode" {
		t.Fatalf("зрителю пришло %q", got)
	}
	if got := next(ws); got != "" {
		t.Errorf("выключившему пришло %q", got)
	}
	if got := types(t, d.Notify, mctx); len(got) != 0 {
		t.Errorf("у выключившего уведомления: %v", got)
	}
	if got := types(t, d.Notify, testenv.Ctx(t, watcher)); !slices.Equal(got, []string{"episode"}) {
		t.Errorf("у зрителя: %v", got)
	}
}
