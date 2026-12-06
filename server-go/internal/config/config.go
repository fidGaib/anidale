// Package config читает настройки сервера из окружения и файла .env.
//
// Имена переменных те же, что были у Node-сервера (server/.env), поэтому файл можно просто скопировать.
package config

import (
	"anidale/internal/platform/gigachat"
	platformstorage "anidale/internal/platform/storage"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joho/godotenv"
)

type Config struct {
	// Production включает Secure-куки, HSTS и выключает интроспекцию GraphQL.
	Production bool
	Addr       string

	// DatabaseURL — адрес PostgreSQL для pgx (без Prisma-параметра schema).
	DatabaseURL string
	// DBPoolSize — соединений в пуле; 0 — значение pgx по умолчанию.
	DBPoolSize int32
	// RedisURL — пусто, если Redis не нужен: кэш и лимиты тогда работают через базу.
	RedisURL string

	JWTAccessSecret  string
	JWTRefreshSecret string
	// PassPepper добавляется к паролю перед хешированием (как в Node).
	PassPepper string

	// ClientURL — адрес сайта: для CORS и ссылок в письмах.
	ClientURL string
	// StorageDir — где лежат загруженные файлы.
	StorageDir string
	// MediaAddr — адрес сервиса media (Rust, gRPC): картинки и сжатие видео.
	MediaAddr string
	// SearchAddr — адрес сервиса search (Rust, tantivy, gRPC): полнотекстовый поиск.
	SearchAddr string
	// RenderAddr — адрес сервиса render (Rust, Dioxus, gRPC): серверная отрисовка поста по ссылке.
	RenderAddr string
	// ClientDist — сборка клиента (index.html), в которую вставляется отрисованный пост.
	ClientDist string
	// TrustProxy — верить X-Forwarded-For (сервер за nginx).
	TrustProxy bool

	SMTP SMTP
	// S3 — бакет для файлов; без него файлы живут в StorageDir.
	S3 platformstorage.S3Config
	// MessageKey — мастер-ключ шифрования личных сообщений (32 байта в base64), MessageKeysOld — прежние
	// ключи через запятую (только чтение, на время смены ключа). Потеря ключа = потеря всех переписок.
	MessageKey     string
	MessageKeysOld []string
	// AnimePlayback — серии аниме можно смотреть на сайте (ANIME_PLAYBACK=on). По умолчанию выключено:
	// без прав на серии каталог работает со ссылками «Где смотреть», а видео не отдаётся.
	AnimePlayback bool
	// VideoUpload — пользователи могут загружать видео (VIDEO_UPLOAD=on). По умолчанию выключено:
	// на маленьком сервере без отдельной машины для видео загрузки не принимаются, старые ролики смотрятся.
	VideoUpload bool
	// FCMCredentials — путь к файлу сервисного аккаунта Firebase (JSON) для push-уведомлений
	// в приложение. Пусто — push выключен.
	FCMCredentials string

	// GigaChat — ключ авторизации GigaChat (Сбер) для ИИ-модерации и «Похожего». Пусто — выключено.
	GigaChat gigachat.Config
	// TelegramBotToken и TelegramChatID — бот уведомлений администратору (тот же, что о сбоях).
	TelegramBotToken string
	TelegramChatID   string

	// VKClientID — приложение VK ID для входа через ВКонтакте; пусто — выключено.
	VKClientID string
	// TelegramLoginBotToken — бот для входа через Telegram (у бота /setdomain); пусто — выключено.
	TelegramLoginBotToken string
}

type SMTP struct {
	Host   string
	Port   int
	User   string
	Pass   string
	From   string
	Secure bool
}

// AccessTTL и RefreshTTL — время жизни токенов, как у Node-сервера.
const (
	AccessTTL  = 15 * time.Minute
	RefreshTTL = 14 * 24 * time.Hour
)

// Load читает .env (если есть) и окружение. Переменные окружения важнее файла.
func Load() (*Config, error) {
	_ = godotenv.Load()

	cfg := &Config{
		Production: env("APP_ENV", env("NODE_ENV", "")) == "production",
		// LISTEN_HOST — по умолчанию только эта машина; 0.0.0.0 — открыть сервер в сеть (без nginx перед ним).
		Addr:             env("LISTEN_HOST", "127.0.0.1") + ":" + env("PORT", "5000"),
		RedisURL:         env("REDIS_URL", ""),
		JWTAccessSecret:  env("JWT_ACCESS_SECRET", ""),
		JWTRefreshSecret: env("JWT_REFRESH_SECRET", ""),
		PassPepper:       env("PASS_PEPPER", ""),
		ClientURL:        strings.TrimRight(env("CLIENT_URL", "http://localhost:5173"), "/"),
		StorageDir:       env("STORAGE_DIR", "storage"),
		MediaAddr:        env("MEDIA_ADDR", "127.0.0.1:50051"),
		SearchAddr:       env("SEARCH_ADDR", "127.0.0.1:50052"),
		RenderAddr:       env("RENDER_ADDR", "127.0.0.1:50053"),
		ClientDist:       env("CLIENT_DIST", "../client/dist"),
		TrustProxy:       env("TRUST_PROXY", "") == "1",
		AnimePlayback:    on(env("ANIME_PLAYBACK", "")),
		FCMCredentials:   env("FCM_CREDENTIALS", ""),
		VideoUpload:      on(env("VIDEO_UPLOAD", "")),
	}

	dsn, err := databaseURL(env("DB_LINK", ""))
	if err != nil {
		return nil, err
	}
	cfg.DatabaseURL = dsn
	if size, err := strconv.Atoi(env("DB_POOL_SIZE", "0")); err == nil && size > 0 {
		cfg.DBPoolSize = int32(size)
	}

	if cfg.JWTAccessSecret == "" || cfg.JWTRefreshSecret == "" {
		return nil, fmt.Errorf("не заданы JWT_ACCESS_SECRET и JWT_REFRESH_SECRET")
	}
	if cfg.Production {
		if err := checkSecrets(cfg); err != nil {
			return nil, err
		}
	}

	storage, err := filepath.Abs(cfg.StorageDir)
	if err != nil {
		return nil, fmt.Errorf("STORAGE_DIR: %w", err)
	}
	cfg.StorageDir = storage

	cfg.S3 = platformstorage.S3Config{
		Endpoint:  env("S3_ENDPOINT", ""),
		Region:    env("S3_REGION", ""),
		Bucket:    env("S3_BUCKET", ""),
		AccessKey: env("S3_ACCESS_KEY", ""),
		SecretKey: os.Getenv("S3_SECRET_KEY"),
		PublicURL: env("S3_PUBLIC_URL", ""),
		// Закрытый бакет для вложений сообщений (зашифрованных)
		PrivateBucket: env("S3_PRIVATE_BUCKET", ""),
	}
	cfg.GigaChat = gigachat.Config{
		AuthKey: os.Getenv("GIGACHAT_AUTH_KEY"),
		Scope:   env("GIGACHAT_SCOPE", ""),
		CAFile:  env("GIGACHAT_CA_FILE", ""),
		Model:   env("GIGACHAT_MODEL", ""),
	}
	cfg.TelegramBotToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	cfg.TelegramChatID = env("TELEGRAM_CHAT_ID", "")
	cfg.VKClientID = env("VK_CLIENT_ID", "")
	cfg.TelegramLoginBotToken = os.Getenv("TELEGRAM_LOGIN_BOT_TOKEN")
	cfg.MessageKey = os.Getenv("MESSAGE_KEY")
	for _, k := range strings.Split(os.Getenv("MESSAGE_KEYS_OLD"), ",") {
		if k = strings.TrimSpace(k); k != "" {
			cfg.MessageKeysOld = append(cfg.MessageKeysOld, k)
		}
	}
	port, _ := strconv.Atoi(env("SMTP_PORT", "465"))
	cfg.SMTP = SMTP{
		Host: env("SMTP_HOST", ""),
		Port: port,
		User: env("SMTP_USER", ""),
		Pass: os.Getenv("SMTP_PASS"),
		From: env("SMTP_FROM", ""),
	}
	// 465 — сразу TLS, 587 — STARTTLS. SMTP_SECURE=1/0 переопределяет.
	cfg.SMTP.Secure = port == 465
	if v := env("SMTP_SECURE", ""); v != "" {
		cfg.SMTP.Secure = v == "1"
	}
	return cfg, nil
}

// AllowedOrigins — откуда браузеру можно обращаться к API с куками.
// Адреса dev-сервера Vite — только при разработке: на проде любая страница на localhost:5173 у посетителя
// (чужой dev-сервер, вредная локальная программа) могла бы читать его данные с куками входа.
func (c *Config) AllowedOrigins() []string {
	origins := []string{c.ClientURL}
	if c.Production {
		return origins
	}
	for _, dev := range []string{"http://localhost:5173", "http://127.0.0.1:5173"} {
		if dev != c.ClientURL {
			origins = append(origins, dev)
		}
	}
	return origins
}

// on — значение флага окружения «включено»: on, 1, true, yes.
func on(v string) bool {
	switch strings.ToLower(v) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}

func env(key, fallback string) string {
	// В .env Node-сервера встречается «PASS_PEPPER =…» с пробелом: godotenv такие ключи читает как есть
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv(key + " "); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

// databaseURL убирает параметр schema от Prisma: pgx его не знает, вместо него search_path.
func databaseURL(raw string) (string, error) {
	raw = strings.Trim(strings.TrimSpace(raw), `"`)
	if raw == "" {
		return "", fmt.Errorf("не задан DB_LINK")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("DB_LINK: %w", err)
	}
	q := u.Query()
	if schema := q.Get("schema"); schema != "" {
		q.Del("schema")
		if schema != "public" {
			q.Set("search_path", schema)
		}
	}
	// connection_limit — тоже параметр Prisma; размер пула задаёт DB_POOL_SIZE
	q.Del("connection_limit")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// minSecret — короче секрет можно подобрать перебором: тогда подпись JWT подделывается и вход под чужим именем
// не требует пароля. 32 символа — нижняя граница; DEPLOY.md советует 64.
const minSecret = 32

// checkSecrets — на проде сервер не стартует со слабыми или одинаковыми секретами.
func checkSecrets(cfg *Config) error {
	for _, s := range []struct{ name, value string }{
		{"JWT_ACCESS_SECRET", cfg.JWTAccessSecret},
		{"JWT_REFRESH_SECRET", cfg.JWTRefreshSecret},
		{"PASS_PEPPER", cfg.PassPepper},
	} {
		if utf8.RuneCountInString(s.value) < minSecret {
			return fmt.Errorf("%s короче %d символов: на проде нужен длинный случайный секрет (openssl rand -base64 48)", s.name, minSecret)
		}
	}
	if cfg.JWTAccessSecret == cfg.JWTRefreshSecret {
		return fmt.Errorf("JWT_ACCESS_SECRET и JWT_REFRESH_SECRET совпадают: нужны разные")
	}
	return nil
}
