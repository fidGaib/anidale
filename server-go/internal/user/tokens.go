package user

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"anidale/internal/config"
)

// Поля токена те же, что ставил Node-сервер: сессии, выданные им, продолжают работать.
type claims struct {
	Avatar string `json:"avatar"`
	ID     int    `json:"id"`
	Login  string `json:"login"`
	jwt.RegisteredClaims
}

type tokens struct {
	accessSecret  []byte
	refreshSecret []byte
}

type tokenPair struct {
	Access  string
	Refresh string
}

func (t tokens) issue(id int, login, avatar string) (tokenPair, error) {
	sign := func(secret []byte, ttl time.Duration) (string, error) {
		now := time.Now()
		return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
			Avatar: avatar,
			ID:     id,
			Login:  login,
			RegisteredClaims: jwt.RegisteredClaims{
				// jti делает каждый токен уникальным: два входа в одну секунду не совпадут
				ID:        uuid.NewString(),
				IssuedAt:  jwt.NewNumericDate(now),
				ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			},
		}).SignedString(secret)
	}
	access, err := sign(t.accessSecret, config.AccessTTL)
	if err != nil {
		return tokenPair{}, err
	}
	refresh, err := sign(t.refreshSecret, config.RefreshTTL)
	if err != nil {
		return tokenPair{}, err
	}
	return tokenPair{Access: access, Refresh: refresh}, nil
}

// emailToken — одноразовая ссылка из письма. В базе хранится только её SHA-256.
func newEmailToken() (token, hash string, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashEmailToken(token), nil
}

func hashEmailToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
