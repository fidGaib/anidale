// Package testsvc собирает сервисы для тестов поверх testenv: временная база, Redis в памяти,
// почта без SMTP, файлы во временном каталоге. Отдельно от testenv, чтобы тесты самого user
// не импортировали user по кругу.
package testsvc

import (
	"testing"

	"github.com/redis/go-redis/v9"

	"anidale/internal/community"
	"anidale/internal/config"
	"anidale/internal/notify"
	"anidale/internal/platform/mail"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/storage"
	"anidale/internal/realtime"
	"anidale/internal/testenv"
	"anidale/internal/user"
)

// Deps — общие зависимости сервисов в одном тесте.
type Deps struct {
	Redis   *redis.Client
	Limiter *ratelimit.Limiter
	Users   *user.Service
	Hub     *realtime.Hub
	Notify  *notify.Service
	Files   *storage.Root
	Access  *community.Access
}

// New — пользователи, лимиты, уведомления и хранилище на одну базу и один Redis.
func New(t testing.TB) Deps {
	t.Helper()
	pool := testenv.DB(t)
	rdb, _ := testenv.Redis(t)
	limiter := ratelimit.New(pool, rdb, testenv.Log())
	mailer := mail.New(config.SMTP{}, "http://localhost:5173", testenv.Log())
	users := user.NewService(testenv.Config(), pool, limiter, mailer, testenv.Log())
	hub := realtime.NewHub(rdb, testenv.Log())
	files := storage.New(t.TempDir(), testenv.Log())
	users.SetImages(nil, files)
	return Deps{Redis: rdb, Limiter: limiter, Users: users, Hub: hub, Files: files,
		Notify: notify.NewService(pool, hub, users, testenv.Log()), Access: community.NewAccess(pool)}
}

// Communities — сервис сообществ на тех же зависимостях.
func (d Deps) Communities(t testing.TB) *community.Service {
	t.Helper()
	return community.NewService(testenv.DB(t), d.Access, d.Users, d.Notify, d.Limiter, d.Files, testenv.Log())
}
