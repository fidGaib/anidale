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
	"anidale/internal/aimod"
	"anidale/internal/anime"
	"anidale/internal/article"
	"anidale/internal/clientlog"
	"anidale/internal/community"
	"anidale/internal/config"
	"anidale/internal/export"
	"anidale/internal/fileaccess"
	"anidale/internal/friend"
	"anidale/internal/message"
	"anidale/internal/moderation"
	"anidale/internal/music"
	"anidale/internal/notify"
	"anidale/internal/photo"
	"anidale/internal/platform/db"
	"anidale/internal/platform/filehash"
	"anidale/internal/platform/gigachat"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/mail"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/redisx"
	"anidale/internal/platform/seal"
	"anidale/internal/platform/storage"
	"anidale/internal/platform/telegram"
	"anidale/internal/poll"
	"anidale/internal/post"
	"anidale/internal/privacy"
	"anidale/internal/push"
	"anidale/internal/realtime"
	"anidale/internal/search"
	"anidale/internal/server"
	"anidale/internal/social"
	"anidale/internal/ssr"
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
	// Вложения сообщений шифруются (MESSAGE_KEY) и лежат в закрытом бакете
	files, err := openFiles(cfg, log)
	if err != nil {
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
	images.UseCache(pool)
	mailer := mail.New(cfg.SMTP, cfg.ClientURL, log)
	users := user.NewService(cfg, pool, limiter, mailer, log)
	users.SetImages(images, files)
	// Аккаунты, у которых прошёл срок восстановления, стираются в фоне
	go users.RunPurger(ctx)
	animeService := anime.NewService(pool, rdb, users, cfg.StorageDir, images, log)
	animeService.SetFiles(files)
	animeService.SetImages(images)
	animeService.SetPlayback(cfg.AnimePlayback)
	if !cfg.AnimePlayback {
		log.Info("просмотр аниме на сайте выключен: только «Где смотреть» (ANIME_PLAYBACK=on — включить)")
	}
	// Сжатие видео в AV1: очередь здесь, кодирование — в сервисе media
	transcoder := transcode.New(pool, images, files, log)
	animeService.SetTranscoder(transcoder)
	transcoder.OnEpisodeDone(animeService.DetectMarks)
	// Сколько видео сжимать одновременно: 2 — когда media нарезает часть серий на видеоядре (HLS_GPU=amf)
	if n, err := strconv.Atoi(os.Getenv("TRANSCODE_WORKERS")); err == nil {
		transcoder.SetParallel(n)
	}
	// Нарезка в HLS (лестница качеств AV1) — только с TRANSCODE=on: без неё оригиналы сразу уходят в бакет
	transcoder.SetPassthrough(os.Getenv("TRANSCODE") != "on")
	go transcoder.Run(ctx)
	// ИИ (GigaChat): без ключа — выключен, очередь ИИ-проверок просто очищается
	ai, err := gigachat.New(cfg.GigaChat)
	if err != nil {
		log.Warn("GigaChat выключен", "err", err)
		ai = nil
	}
	var classifier aimod.Classifier
	if ai.Enabled() {
		classifier = aimod.NewGigaChat(ai)
		log.Info("ИИ-модерация включена")
		// «Похожее» по смыслу описаний: ANIME_EMBED_DAILY — сколько релизов считать за сутки (расход токенов)
		daily, _ := strconv.Atoi(os.Getenv("ANIME_EMBED_DAILY"))
		animeService.SetEmbedder(ai, daily)
		go animeService.RunEmbeddings(ctx)
	}
	// Вход через ВКонтакте и Telegram: без ключей кнопки не показываются
	socialLogin := social.New(social.Config{VKClientID: cfg.VKClientID, TelegramBotToken: cfg.TelegramLoginBotToken,
		SiteURL: cfg.ClientURL}, users, log)
	adminBot := telegram.New(cfg.TelegramBotToken, cfg.TelegramChatID)
	go aimod.New(pool, classifier, adminBot, cfg.ClientURL, log).Run(ctx)
	communities := community.NewAccess(pool)
	// События в реальном времени: между процессами — через Redis
	hub := realtime.NewHub(rdb, log)
	keys, err := messageKeys(cfg)
	if err != nil {
		return err
	}
	users.SetSealer(keys) // секреты 2FA шифруются тем же мастер-ключом
	messages := message.NewService(pool, users, hub, limiter, files, images, keys, log)
	// Переписки, сохранённые до шифрования, дошифровываются в фоне
	go func() {
		if n, err := messages.SealLegacy(context.WithoutCancel(ctx)); err != nil {
			log.Error("не удалось дошифровать старые сообщения", "err", err)
		} else if n > 0 {
			log.Info("старые сообщения зашифрованы", "rows", n)
		}
	}()
	go hub.Run(ctx)
	notifications := notify.NewService(pool, hub, users, log)
	// Push в приложение: без FCM_CREDENTIALS уведомления идут только по сокету, как раньше
	pusher, err := push.NewService(pool, users, cfg.FCMCredentials, log)
	if err != nil {
		return err
	}
	// Web push в браузеры: ключи VAPID создаются при первом запуске и хранятся в базе
	if err := pusher.EnableWeb(ctx, cfg.ClientURL); err != nil {
		log.Warn("web push выключен", "err", err)
	}
	if pusher.Enabled() {
		notifications.SetPush(pusher)
		messages.SetPush(pusher)
		log.Info("push-уведомления включены")
	}
	animeService.SetNotifier(notifications)
	animeService.SetRealtime(hub)
	videos := video.NewService(pool, users, communities, limiter, files)
	videos.SetTranscoder(transcoder)
	videos.SetUploads(cfg.VideoUpload)
	if !cfg.VideoUpload {
		log.Info("загрузка видео пользователями выключена (VIDEO_UPLOAD=on — включить)")
	}
	tracks := music.NewService(pool, rdb, users, communities, notifications, files, log)
	photos := photo.NewService(pool, users, communities, files, images, limiter)
	posts := post.NewService(pool, users, communities, notifications, limiter, files,
		post.Attachments{Videos: videos, Music: tracks, Images: images}, log)
	// Фото, видео и музыке нужна проверка видимости записей; модуль записей создаётся после них
	posts.SetRealtime(hub)
	polls := poll.NewService(pool, users, limiter)
	polls.SetRealtime(hub)
	polls.SetPosts(posts)
	posts.SetPolls(polls)
	tracks.SetRealtime(hub)
	// Одинаковые загрузки — один файл: трек или ролик, загруженный ещё раз, ссылается на уже лежащий
	hashes := filehash.New(pool, files, log)
	tracks.SetHashes(hashes)
	videos.SetHashes(hashes)
	videos.SetPosts(posts)
	tracks.SetPosts(posts)
	photos.SetPosts(posts)
	access := fileaccess.NewService(pool, users, communities, posts)
	access.SetAnimeVideo(cfg.AnimePlayback)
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
	// Чёрный список и приватность: правила применяют друзья, записи, сообщения и реалтайм
	friends := friend.NewService(pool, rdb, users)
	privacyService := privacy.NewService(pool, users, friends)
	friends.SetGuard(privacyService)
	posts.SetPrivacy(privacyService)
	messages.SetPrivacy(privacyService)
	hub.SetPolicy(privacyService)
	resolver := &graph.Resolver{
		Users:         users,
		Anime:         animeService,
		Friends:       friends,
		Posts:         posts,
		Polls:         polls,
		Photos:        photos,
		Videos:        videos,
		Music:         tracks,
		Messages:      messages,
		Notifications: notifications,
		Communities:   communityService,
		Articles:      article.NewService(pool, users, communities, posts, limiter, files, images, log),
		Stories:       story.NewService(pool, users, communities, hub, files, images, limiter, log),
		Privacy:       privacyService,
		Push:          pusher,
		ClientLog:     clientlog.New(limiter, log),
		Moderation:    moderation.New(pool, users, posts, animeService, messages, limiter, log),
		Social:        socialLogin,
	}

	// Пост, релиз, серия и статья по ссылке: содержимое отрисовывает сервис render (Rust, Dioxus), сервер
	// вставляет его в index.html клиента. Без render или сборки клиента отдаётся обычная страница
	pages, err := ssr.New(cfg.RenderAddr, ssr.Sources{Posts: posts, Anime: animeService, Articles: resolver.Articles,
		Files: files, Users: users, Privacy: privacyService, Communities: communityService}, cfg.ClientDist, cfg.ClientURL, log)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(server.Deps{
			Config:      cfg,
			DB:          pool,
			Redis:       rdb,
			Log:         log,
			GraphQL:     graph.WithLimits(graph.NewHandler(resolver, cfg.Production, log), uploadQuota(users, limiter)),
			Upload:      animeService.UploadHandler(),
			StorageAuth: access.AuthHandler(),
			Realtime:    hub.Handler(users, cfg.AllowedOrigins()),
			Storage:     access.FileHandler(files),
			Pages:       pages.Routes(),
			API: map[string]http.Handler{
				"GET /api/account/export":   export.New(pool, users, messages, limiter, log).Handler(),
				"GET /api/auth/vk/start":    socialLogin.VKStart(),
				"GET /api/auth/vk/callback": socialLogin.VKCallback(),
			},
			Started: time.Now(),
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

// uploadQuota — суточный объём загрузок через /graphql (фото, видео, музыка, вложения): мегабайты считаются
// по Content-Length ещё до чтения тела. Вошедший — по id, гость — по адресу.
func uploadQuota(users *user.Service, limiter *ratelimit.Limiter) graph.QuotaFunc {
	return func(r *http.Request, bytes int64) error {
		ctx := r.Context()
		subject := "ip:" + httpx.FromContext(ctx).IP()
		if id := users.OptionalID(ctx); id != 0 {
			subject = "user:" + strconv.Itoa(id)
		}
		mb := int((bytes + 1<<20 - 1) >> 20)
		return limiter.ThrottleN(ctx, "uploadVolume", ratelimit.UploadVolume, subject, mb)
	}
}

// openFiles — хранилище: диск, бакет S3 (если настроен) и шифрование вложений сообщений.
// Без MESSAGE_KEY сервер не стартует: иначе переписки легли бы в базу и бакет открытыми.
func openFiles(cfg *config.Config, log *slog.Logger) (*storage.Root, error) {
	keys, err := messageKeys(cfg)
	if err != nil {
		return nil, err
	}
	files := storage.New(cfg.StorageDir, log)
	if err := files.UseS3(cfg.S3); err != nil {
		return nil, err
	}
	files.UseSeal(keys, "messages/")
	return files, nil
}

func messageKeys(cfg *config.Config) (*seal.Keys, error) {
	keys, err := seal.New(cfg.MessageKey, cfg.MessageKeysOld...)
	if err != nil {
		return nil, fmt.Errorf("MESSAGE_KEY: %w (создать: openssl rand -base64 32; хранить отдельно от базы — без него переписки не прочитать)", err)
	}
	return keys, nil
}
