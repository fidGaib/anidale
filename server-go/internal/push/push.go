// Package push — push-уведомления на телефоны через Firebase Cloud Messaging (HTTP v1).
//
// Приложение после входа присылает токен устройства (registerPushToken), сервер хранит его в "PushToken".
// Когда появляется уведомление или личное сообщение, адресату уходит push — даже если приложение закрыто.
// Без файла сервисного аккаунта Firebase (FCM_CREDENTIALS) пакет ничего не отправляет: сайт работает как прежде.
package push

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/platform/apperr"
	"anidale/internal/user"
)

const (
	scopeFCM  = "https://www.googleapis.com/auth/firebase.messaging"
	maxTokens = 10 // устройств на человека: старые вытесняются
	maxToken  = 4096
)

// Message — что показать в шторке телефона. Data уходит приложению (куда вести по нажатию).
type Message struct {
	Title string
	Body  string
	// Tag — уведомления с одним тегом заменяют друг друга (например, сообщения одного собеседника).
	Tag  string
	Data map[string]string
}

type Service struct {
	db    *pgxpool.Pool
	users *user.Service
	log   *slog.Logger
	http  *http.Client

	// Из файла сервисного аккаунта; nil — push выключен
	creds *credentials

	mu      sync.Mutex
	token   string
	expires time.Time

	// Web push: ключи VAPID; пусто — выключен
	vapidPublic, vapidPrivate, subscriber string
}

type credentials struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
	key         *rsa.PrivateKey
}

// NewService читает файл сервисного аккаунта Firebase; пустой путь — push выключен.
func NewService(pool *pgxpool.Pool, users *user.Service, credentialsPath string, log *slog.Logger) (*Service, error) {
	s := &Service{db: pool, users: users, log: log, http: &http.Client{Timeout: 15 * time.Second}}
	if credentialsPath == "" {
		return s, nil
	}
	raw, err := os.ReadFile(credentialsPath)
	if err != nil {
		return nil, fmt.Errorf("файл Firebase: %w", err)
	}
	var c credentials
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("файл Firebase: %w", err)
	}
	if c.ProjectID == "" || c.ClientEmail == "" || c.PrivateKey == "" {
		return nil, errors.New("файл Firebase: нет project_id, client_email или private_key")
	}
	if c.TokenURI == "" {
		c.TokenURI = "https://oauth2.googleapis.com/token"
	}
	c.key, err = jwt.ParseRSAPrivateKeyFromPEM([]byte(c.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("файл Firebase: ключ: %w", err)
	}
	s.creds = &c
	return s, nil
}

// Enabled — push настроен (Firebase для телефонов или web push для браузеров).
func (s *Service) Enabled() bool { return s != nil && (s.creds != nil || s.vapidPublic != "") }

// Register запоминает токен устройства текущего пользователя (повтор обновляет владельца и время).
func (s *Service) Register(ctx context.Context, token, platform string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > maxToken {
		return false, apperr.New("Неверный токен устройства")
	}
	if platform == "web" {
		if s.vapidPublic == "" {
			return false, apperr.New("Уведомления в браузере недоступны")
		}
		if token, err = normalizeSubscription(token); err != nil {
			return false, err
		}
	} else if platform != "android" && platform != "ios" {
		platform = "android"
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Тот же телефон мог принадлежать другому аккаунту — токен переходит к вошедшему
		if _, err := tx.Exec(ctx, `
			INSERT INTO "PushToken" (token, "userId", platform) VALUES ($1, $2, $3)
			ON CONFLICT (token) DO UPDATE SET "userId" = $2, platform = $3, "updatedAt" = (now() AT TIME ZONE 'utc')`,
			token, sess.ID, platform); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			DELETE FROM "PushToken" WHERE "userId" = $1 AND token NOT IN (
				SELECT token FROM "PushToken" WHERE "userId" = $1 ORDER BY "updatedAt" DESC LIMIT $2)`,
			sess.ID, maxTokens)
		return err
	})
	return err == nil, err
}

// Unregister забывает токен (выход из аккаунта на телефоне). Гостю тоже можно: токен и так ничей.
func (s *Service) Unregister(ctx context.Context, token string) (bool, error) {
	token = strings.TrimSpace(token)
	if norm, err := normalizeSubscription(token); err == nil {
		token = norm
	}
	_, err := s.db.Exec(ctx, `DELETE FROM "PushToken" WHERE token = $1`, token)
	return err == nil, err
}

// Send отправляет push всем устройствам userID в фоне: действие пользователя не ждёт Google.
func (s *Service) Send(userID int, m Message) {
	if !s.Enabled() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.deliver(ctx, userID, m)
	}()
}

// deliver — всем устройствам и браузерам пользователя.
func (s *Service) deliver(ctx context.Context, userID int, m Message) {
	rows, err := s.db.Query(ctx, `SELECT token, platform FROM "PushToken" WHERE "userId" = $1`, userID)
	if err != nil {
		s.log.Error("push: не удалось прочитать токены", "err", err)
		return
	}
	type target struct{ token, platform string }
	targets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (target, error) {
		var t target
		return t, r.Scan(&t.token, &t.platform)
	})
	if err != nil {
		return
	}
	access := ""
	for _, t := range targets {
		var gone bool
		var err error
		if t.platform == "web" {
			if s.vapidPublic == "" {
				continue
			}
			gone, err = s.sendWeb(ctx, t.token, m)
		} else {
			if s.creds == nil {
				continue
			}
			if access == "" {
				if access, err = s.accessToken(ctx); err != nil {
					s.log.Error("push: нет доступа к Firebase", "err", err)
					continue
				}
			}
			gone, err = s.sendOne(ctx, access, t.token, m)
		}
		if gone {
			_, _ = s.db.Exec(ctx, `DELETE FROM "PushToken" WHERE token = $1`, t.token)
		} else if err != nil {
			s.log.Warn("push: не отправилось", "user", userID, "platform", t.platform, "err", err)
		}
	}
}

// sendOne — один запрос FCM. gone — токен больше не действует (приложение удалено), его надо забыть.
func (s *Service) sendOne(ctx context.Context, access, token string, m Message) (gone bool, err error) {
	data := map[string]string{}
	for k, v := range m.Data {
		data[k] = v
	}
	body := map[string]any{
		"message": map[string]any{
			"token": token,
			"notification": map[string]string{
				"title": m.Title,
				"body":  m.Body,
			},
			"data": data,
			"android": map[string]any{
				"priority": "high",
				"notification": map[string]any{
					"channel_id": "anidale",
					"tag":        m.Tag,
				},
			},
			"apns": map[string]any{
				"headers": map[string]string{"apns-collapse-id": m.Tag},
			},
		},
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://fcm.googleapis.com/v1/projects/"+url.PathEscape(s.creds.ProjectID)+"/messages:send", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return false, nil
	}
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	// 404 UNREGISTERED / 400 INVALID_ARGUMENT по токену — устройство больше не принимает push
	if resp.StatusCode == http.StatusNotFound || bytes.Contains(text, []byte("UNREGISTERED")) ||
		(resp.StatusCode == http.StatusBadRequest && bytes.Contains(text, []byte("registration token"))) {
		return true, nil
	}
	return false, fmt.Errorf("FCM %d: %s", resp.StatusCode, text)
}

// accessToken — токен OAuth2 сервисного аккаунта (живёт час, берём новый за 5 минут до конца).
func (s *Service) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.expires.Add(-5*time.Minute)) {
		return s.token, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   s.creds.ClientEmail,
		"scope": scopeFCM,
		"aud":   s.creds.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}).SignedString(s.creds.key)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.creds.TokenURI, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("Google OAuth %d: %s", resp.StatusCode, out.Error)
	}
	s.token = out.AccessToken
	s.expires = now.Add(time.Duration(out.ExpiresIn) * time.Second)
	return s.token, nil
}
