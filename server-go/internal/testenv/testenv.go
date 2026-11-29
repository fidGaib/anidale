// Package testenv — окружение для тестов сервисов на настоящей базе.
//
// Каждый тестовый пакет получает свою временную базу PostgreSQL с применёнными миграциями
// (создаётся в TestMain, удаляется после тестов), поэтому пакеты, которые go test гоняет
// параллельно, не мешают друг другу. Redis — встроенный miniredis, свой на каждый тест.
//
// Базу берёт из TEST_DB_LINK, иначе из DB_LINK (в CI — сервис postgres). Нет ни того ни
// другого — тесты, которым нужна база, пропускаются, остальные идут как обычно.
//
//	func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }
package testenv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"anidale/internal/config"
	"anidale/internal/platform/db"
	"anidale/internal/platform/httpx"
)

var (
	pool    *pgxpool.Pool
	skipWhy = "база для тестов не задана (TEST_DB_LINK или DB_LINK)"
	seq     atomic.Int64
)

// Секреты только для тестов.
const (
	AccessSecret  = "test-access-secret-0123456789abcdef0123456789abcdef"
	RefreshSecret = "test-refresh-secret-0123456789abcdef0123456789abcdef"
	Pepper        = "test-pepper-0123456789abcdef"
	// MessageKey — 32 байта в base64.
	MessageKey = "dGVzdC1vbmx5LW1lc3NhZ2Uta2V5LTAxMjM0NTY3ODk="
)

// Main создаёт временную базу, запускает тесты пакета и удаляет базу.
func Main(m *testing.M) int {
	link := os.Getenv("TEST_DB_LINK")
	if link == "" {
		link = os.Getenv("DB_LINK")
	}
	if link == "" {
		return m.Run()
	}
	drop, err := createDB(link)
	if err != nil {
		// База указана, но недоступна: в CI это ошибка, а не повод молча пропустить тесты
		fmt.Fprintln(os.Stderr, "testenv:", err)
		return 1
	}
	code := m.Run()
	drop()
	return code
}

func createDB(link string) (func(), error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, fmt.Errorf("адрес базы: %w", err)
	}
	// Параметр Prisma ?schema=public pgx передал бы в Postgres как настройку сессии
	q := u.Query()
	q.Del("schema")
	u.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return nil, fmt.Errorf("подключение к базе: %w", err)
	}
	defer admin.Close(context.Background())

	name := fmt.Sprintf("anidale_test_%s_%d_%d", packageName(), os.Getpid(), rand.IntN(1_000_000))
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()); err != nil {
		return nil, fmt.Errorf("создание базы %s: %w", name, err)
	}
	u.Path = "/" + name
	testLink := u.String()

	drop := func() {
		if pool != nil {
			pool.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := pgx.Connect(ctx, link0(link))
		if err != nil {
			fmt.Fprintln(os.Stderr, "testenv: база", name, "не удалена:", err)
			return
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(ctx, `DROP DATABASE IF EXISTS `+pgx.Identifier{name}.Sanitize()+` WITH (FORCE)`); err != nil {
			fmt.Fprintln(os.Stderr, "testenv: база", name, "не удалена:", err)
		}
	}

	pool, err = db.Open(ctx, testLink, 10)
	if err != nil {
		drop()
		return nil, err
	}
	if err := db.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		drop()
		return nil, err
	}
	skipWhy = ""
	return drop, nil
}

// link0 — исходный адрес без параметра Prisma.
func link0(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	q := u.Query()
	q.Del("schema")
	u.RawQuery = q.Encode()
	return u.String()
}

// packageName — имя тестируемого пакета (для имени базы: видно, чья она, если осталась).
func packageName() string {
	dir, err := os.Getwd()
	if err != nil {
		return "pkg"
	}
	name := strings.ToLower(filepath.Base(dir))
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, name)
	if clean == "" {
		return "pkg"
	}
	return clean
}

// Unique — строка, которой ещё не было в базе: тесты не зависят от данных прошлых прогонов (-count=2).
func Unique(prefix string) string {
	return fmt.Sprintf("%s %d-%d", prefix, seq.Add(1), rand.IntN(1_000_000_000))
}

// DB — пул временной базы пакета. Без базы тест пропускается.
func DB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if pool == nil {
		t.Skip(skipWhy)
	}
	return pool
}

// Redis — пустой Redis в памяти на время теста.
func Redis(t testing.TB) (*redis.Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	return rdb, mr
}

// Log — журнал, который ничего не пишет.
func Log() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// Config — настройки сервера для тестов.
func Config() *config.Config {
	return &config.Config{
		JWTAccessSecret:  AccessSecret,
		JWTRefreshSecret: RefreshSecret,
		PassPepper:       Pepper,
		MessageKey:       MessageKey,
		ClientURL:        "http://localhost:5173",
	}
}

// User — новый пользователь с уникальными почтой и логином.
type User struct {
	ID    int
	Login string
	Email string
}

// UserOpt меняет создаваемого пользователя.
type UserOpt func(*userRow)

type userRow struct {
	activated bool
	role      string
	login     string
}

// Unverified — почта не подтверждена.
func Unverified() UserOpt { return func(u *userRow) { u.activated = false } }

// Admin — администратор сайта.
func Admin() UserOpt { return func(u *userRow) { u.role = "admin" } }

// Login — свой логин вместо сгенерированного.
func Login(login string) UserOpt { return func(u *userRow) { u.login = login } }

// NewUser добавляет пользователя прямо в базу (без регистрации: та проверяет MX почты по сети).
// По умолчанию почта подтверждена. Пароль — заглушка: войти по нему нельзя, вход — через Ctx.
func NewUser(t testing.TB, opts ...UserOpt) User {
	t.Helper()
	p := DB(t)
	n := seq.Add(1)
	row := userRow{activated: true, role: "user", login: fmt.Sprintf("user%d_%d", n, rand.IntN(1_000_000))}
	for _, o := range opts {
		o(&row)
	}
	u := User{Login: row.login, Email: row.login + "@example.com"}
	err := p.QueryRow(context.Background(), `
		INSERT INTO "User" (email, pass, "isActivated", login, avatar, role)
		VALUES ($1, 'x', $2, $3, '', $4) RETURNING id`, u.Email, row.activated, u.Login, row.role).Scan(&u.ID)
	if err != nil {
		t.Fatalf("пользователь: %v", err)
	}
	return u
}

// Guest — контекст запроса без входа.
func Guest(t testing.TB) context.Context {
	t.Helper()
	ctx, _ := request(t, "")
	return ctx
}

// Ctx — контекст запроса от имени пользователя: подписанный refresh-токен в куке и сессия в базе,
// как после входа. Ответ (куки, которые поставил сервис) — во втором значении.
func Ctx(t testing.TB, u User) context.Context {
	t.Helper()
	ctx, _ := CtxRec(t, u)
	return ctx
}

// CtxRec — как Ctx, но отдаёт и запись ответа: в ней куки, которые поставил сервис.
func CtxRec(t testing.TB, u User) (context.Context, *httptest.ResponseRecorder) {
	t.Helper()
	token := RefreshToken(t, u)
	return request(t, token)
}

// RefreshToken выдаёт и сохраняет refresh-токен пользователя.
func RefreshToken(t testing.TB, u User) string {
	t.Helper()
	now := time.Now()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id": u.ID, "login": u.Login, "avatar": "",
		"jti": uuid.NewString(), "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}).SignedString([]byte(RefreshSecret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DB(t).Exec(context.Background(),
		`INSERT INTO "Token" ("userId", "refreshToken") VALUES ($1, $2)`, u.ID, token); err != nil {
		t.Fatalf("сессия: %v", err)
	}
	return token
}

// Request — контекст HTTP-запроса с заданными куками (имя → значение).
func Request(t testing.TB, cookies map[string]string) (context.Context, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/graphql", nil)
	r.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:1234", rand.IntN(255), rand.IntN(255), rand.IntN(255))
	for name, value := range cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	rec := httptest.NewRecorder()
	var ctx context.Context
	httpx.WithRequest(false, false)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	})).ServeHTTP(rec, r)
	return ctx, rec
}

func request(t testing.TB, refresh string) (context.Context, *httptest.ResponseRecorder) {
	t.Helper()
	cookies := map[string]string{}
	if refresh != "" {
		cookies["refreshToken"] = refresh
	}
	return Request(t, cookies)
}
