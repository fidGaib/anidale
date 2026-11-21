// Package config читает настройки сервера из окружения и файла .env.
//
// Имена переменных те же, что были у Node-сервера (server/.env), поэтому файл можно просто скопировать.
package config

import (
	platformstorage "anidale/internal/platform/storage"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	// TrustProxy — верить X-Forwarded-For (сервер за nginx).
	TrustProxy bool

	SMTP SMTP
	// S3 — бакет для файлов; без него файлы живут в StorageDir.
	S3 platformstorage.S3Config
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
		Production:       env("APP_ENV", env("NODE_ENV", "")) == "production",
		Addr:             ":" + env("PORT", "5000"),
		RedisURL:         env("REDIS_URL", ""),
		JWTAccessSecret:  env("JWT_ACCESS_SECRET", ""),
		JWTRefreshSecret: env("JWT_REFRESH_SECRET", ""),
		PassPepper:       env("PASS_PEPPER", ""),
		ClientURL:        strings.TrimRight(env("CLIENT_URL", "http://localhost:5173"), "/"),
		StorageDir:       env("STORAGE_DIR", "storage"),
		MediaAddr:        env("MEDIA_ADDR", "127.0.0.1:50051"),
		SearchAddr:       env("SEARCH_ADDR", "127.0.0.1:50052"),
		TrustProxy:       env("TRUST_PROXY", "") == "1",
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
func (c *Config) AllowedOrigins() []string {
	origins := []string{c.ClientURL}
	for _, dev := range []string{"http://localhost:5173", "http://127.0.0.1:5173"} {
		if dev != c.ClientURL {
			origins = append(origins, dev)
		}
	}
	return origins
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
