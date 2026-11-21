// anidale — сервер сайта.
//
//	anidale                  запустить сервер (миграции применяются при старте)
//	anidale migrate          только применить миграции
//	anidale migrate status   показать, какие миграции применены
//	anidale admin <логин>     выдать роль администратора (см. tools.go: backup, storage report|prune)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"anidale/graph"
	"anidale/internal/anime"
	"anidale/internal/article"
	"anidale/internal/community"
	"anidale/internal/config"
	"anidale/internal/fileaccess"
	"anidale/internal/friend"
	"anidale/internal/message"
	"anidale/internal/music"
	"anidale/internal/notify"
	"anidale/internal/photo"
	"anidale/internal/platform/db"
	"anidale/internal/platform/mail"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/redisx"
	"anidale/internal/platform/storage"
	"anidale/internal/post"
	"anidale/internal/realtime"
	"anidale/internal/search"
	"anidale/internal/server"
	"anidale/internal/story"
	"anidale/internal/transcode"
	"anidale/internal/user"
	"anidale/internal/video"
)

func main() {
	if err := run(); err != nil {
		slog.Error("завершено с ошибкой", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := newLogger(cfg.Production)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBPoolSize)
	if err != nil {
		return err
	}
	defer pool.Close()

	args := os.Args[1:]
	if len(args) > 0 && args[0] == "migrate" {
		if len(args) > 1 && args[1] == "status" {
			statuses, err := db.Status(ctx, pool, log)
			if err != nil {
				return err
			}
			for _, s := range statuses {
				applied := "не применена"
				if !s.AppliedAt.IsZero() {
					applied = s.AppliedAt.Format(time.DateTime)
				}
				fmt.Printf("%5d  %-40s %s\n", s.Source.Version, s.Source.Path, applied)
			}
			return nil
		}
		return db.Migrate(ctx, pool, log)
	}

	if handled, err := runTool(ctx, pool, cfg, args); handled {
		return err
	}

	if err := db.Migrate(ctx, pool, log); err != nil {
		return err
	}

	rdb, err := redisx.Open(ctx, cfg.RedisURL)
	if err != nil {
		return err
	}
	if rdb != nil {
		defer rdb.Close()
		if redisx.Ping(ctx, rdb) {
			log.Info("Redis готов: кэш и лимиты общие")
		} else {
			log.Warn("Redis недоступен: лимиты считаются в базе")
		}
	}

	limiter := ratelimit.New(pool, rdb, log)
	// Сервис media (Rust, gRPC): картинки и сжатие видео. Соединение ленивое: media может стартовать позже
	// Файлы: рабочий каталог на диске и, если настроен, бакет S3, где готовые файлы живут постоянно
	files := storage.New(cfg.StorageDir, log)
	if err := files.UseS3(cfg.S3); err != nil {
		return err
	}
	if files.Remote() {
		log.Info("файлы хранятся в бакете S3", "bucket", cfg.S3.Bucket)
	}
	images, err := media.Dial(cfg.MediaAddr, files, log)
	if err != nil {
		return err
	}
	defer images.Close()
	mailer := mail.New(cfg.SMTP, cfg.ClientURL, log)
	users := user.NewService(cfg, pool, limiter, mailer, log)
	users.SetImages(images, files)
	animeService := anime.NewService(pool, rdb, users, cfg.StorageDir, images, log)
	animeService.SetFiles(files)
	animeService.SetImages(images)
	// Сжатие видео в AV1: очередь здесь, кодирование — в сервисе media
	transcoder := transcode.New(pool, images, files, log)
	animeService.SetTranscoder(transcoder)
	transcoder.OnEpisodeDone(animeService.DetectMarks)
	// Сколько видео сжимать одновременно: 2 — когда media нарезает часть серий на видеоядре (HLS_GPU=amf)
	if n, err := strconv.Atoi(os.Getenv("TRANSCODE_WORKERS")); err == nil {
		transcoder.SetParallel(n)
	}
	go transcoder.Run(ctx)
	communities := community.NewAccess(pool)
	// События в реальном времени: между процессами — через Redis
	hub := realtime.NewHub(rdb, log)
	go hub.Run(ctx)
	notifications := notify.NewService(pool, hub, users, log)
	animeService.SetNotifier(notifications)
	animeService.SetRealtime(hub)
	videos := video.NewService(pool, users, communities, limiter, files)
	videos.SetTranscoder(transcoder)
	tracks := music.NewService(pool, rdb, users, communities, notifications, files, log)
	photos := photo.NewService(pool, users, communities, files, images, limiter)
	posts := post.NewService(pool, users, communities, notifications, limiter, files,
		post.Attachments{Videos: videos, Music: tracks, Images: images}, log)
	// Фото, видео и музыке нужна проверка видимости записей; модуль записей создаётся после них
	posts.SetRealtime(hub)
	tracks.SetRealtime(hub)
	videos.SetPosts(posts)
	tracks.SetPosts(posts)
	photos.SetPosts(posts)
	access := fileaccess.NewService(pool, users, communities, posts)
	communityService := community.NewService(pool, communities, users, notifications, limiter, files, log)
	communityService.SetImages(images)
	// Полнотекстовый поиск: индекс в сервисе search, обновляется по уведомлениям базы.
	// Пока search недоступен, модули ищут по подстроке
	finder, err := search.Dial(cfg.SearchAddr, pool, log)
	if err != nil {
		return err
	}
	defer finder.Close()
	go finder.Run(ctx)
	users.SetSearch(finder)
	posts.SetSearch(finder)
	tracks.SetSearch(finder)
	communityService.SetSearch(finder)
	animeService.SetSearch(finder)
	communityService.SetCleanup(community.Cleanup{Posts: posts, Tracks: tracks, Videos: videos})
	resolver := &graph.Resolver{
		Users:         users,
		Anime:         animeService,
		Friends:       friend.NewService(pool, rdb, users),
		Posts:         posts,
		Photos:        photos,
		Videos:        videos,
		Music:         tracks,
		Messages:      message.NewService(pool, users, hub, limiter, files, images, log),
		Notifications: notifications,
		Communities:   communityService,
		Articles:      article.NewService(pool, users, communities, posts, limiter, files, images, log),
		Stories:       story.NewService(pool, users, communities, hub, files, images, limiter, log),
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(server.Deps{
			Config:      cfg,
			DB:          pool,
			Redis:       rdb,
			Log:         log,
			GraphQL:     graph.NewHandler(resolver, cfg.Production, log),
			Upload:      animeService.UploadHandler(),
			StorageAuth: access.AuthHandler(),
			Realtime:    hub.Handler(users, cfg.AllowedOrigins()),
			Storage:     access.FileHandler(files),
			Started:     time.Now(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("сервер запущен", "addr", cfg.Addr, "production", cfg.Production, "storage", cfg.StorageDir)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("останавливаемся: дожидаемся текущих запросов")
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
	return nil
}

// На проде — JSON-строки (удобно собирать journald), при разработке — читаемый текст.
func newLogger(production bool) *slog.Logger {
	if production {
		return slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
