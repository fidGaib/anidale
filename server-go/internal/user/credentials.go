package user

import "anidale/internal/config"

// Credentials — хеш пароля и refresh-токен ровно так, как их делает вход на сайт.
// Нужны служебным утилитам вне сервиса пользователей (тестовые данные для нагрузочных тестов).
type Credentials struct {
	pw  passwords
	tok tokens
}

func NewCredentials(cfg *config.Config) Credentials {
	return Credentials{
		pw:  passwords{pepper: cfg.PassPepper},
		tok: tokens{accessSecret: []byte(cfg.JWTAccessSecret), refreshSecret: []byte(cfg.JWTRefreshSecret)},
	}
}

// HashPassword — Argon2id с перцем из настроек, как у настоящих пользователей.
func (c Credentials) HashPassword(password string) (string, error) { return c.pw.Hash(password) }

// RefreshToken выдаёт refresh-токен сессии; чтобы сервер его принял, его нужно записать в "Token".
func (c Credentials) RefreshToken(id int, login, avatar string) (string, error) {
	pair, err := c.tok.issue(id, login, avatar)
	return pair.Refresh, err
}
