// Package server собирает HTTP-маршруты сервера.
package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"anidale/internal/config"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/redisx"
)

type Deps struct {
	Config  *config.Config
	DB      *pgxpool.Pool
	Redis   *redis.Client
	Log     *slog.Logger
	GraphQL http.Handler
	// Upload — потоковая загрузка серий аниме (/uploads/anime/video)
	Upload http.Handler
	// StorageAuth — проверка доступа к файлу для nginx, Storage — раздача файлов при разработке
	StorageAuth http.Handler
	Storage     http.Handler
	// Realtime — WebSocket с событиями (/ws)
	Realtime http.Handler
	// Pages — страницы с серверной отрисовкой (пост, релиз, серия, статья): шаблон маршрута → обработчик
	Pages map[string]http.Handler
	// API — прочие HTTP-обработчики под /api/ (выгрузка данных, вход через соцсети)
	API     map[string]http.Handler
	Started time.Time
}

// New — все маршруты сервера с общими слоями: логи, заголовки безопасности, CORS, сведения о запросе.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/graphql", d.GraphQL)
	mux.Handle("/uploads/anime/video", d.Upload)
	mux.HandleFunc("GET /healthz", health(d))
	mux.Handle("GET /storage/", d.Storage)
	mux.Handle("GET /_storage-auth", d.StorageAuth)
	mux.Handle("GET /ws", d.Realtime)
	for pattern, h := range d.Pages {
		mux.Handle(pattern, h)
	}
	for pattern, h := range d.API {
		mux.Handle(pattern, h)
	}

	return httpx.Chain(mux,
		httpx.Logging(d.Log),
		httpx.SecurityHeaders(d.Config.Production),
		httpx.CORS(d.Config.AllowedOrigins()),
		httpx.WithRequest(d.Config.Production, d.Config.TrustProxy),
	)
}

// health — проверка живости для мониторинга: 200, если база отвечает, 503 — если нет.
// Redis может лежать: без него сервер работает, просто без кэша.
func health(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		database := "ok"
		if err := d.DB.Ping(ctx); err != nil {
			database = "down"
			d.Log.Error("проверка здоровья: база недоступна", "err", err)
		}
		redisState := "disabled"
		if d.Redis != nil {
			redisState = "down"
			if redisx.Ping(ctx, d.Redis) {
				redisState = "ok"
			}
		}
		status := http.StatusOK
		if database != "ok" {
			status = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":   map[bool]string{true: "ok", false: "degraded"}[status == http.StatusOK],
			"database": database,
			"redis":    redisState,
			"uptime":   int(time.Since(d.Started).Seconds()),
		})
	}
}
