// Package social — вход через ВКонтакте (VK ID, OAuth 2.1 + PKCE) и Telegram (Login, подпись токеном бота).
//
// ВК: /api/auth/vk/start ставит куку с state и code_verifier и уводит на id.vk.com; VK возвращает
// на /api/auth/vk/callback с кодом, сервер меняет его на токен, берёт профиль и входит (user.SocialLogin)
// или привязывает аккаунт (user.LinkIdentity), затем возвращает на сайт.
//
// Telegram: клиент уводит на oauth.telegram.org, тот возвращает на /auth/telegram с данными в #фрагменте;
// клиент отправляет их мутацией telegramAuth, сервер проверяет HMAC (ключ — SHA-256 токена бота) и срок.
package social

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"anidale/internal/platform/apperr"
	"anidale/internal/user"
)

// Config — ключи соцсетей. Пустые — вход через соцсеть выключен.
type Config struct {
	// VKClientID — ID приложения VK ID (id.vk.com → Приложения)
	VKClientID string
	// TelegramBotToken — токен бота для входа (у бота /setdomain anidale.ru)
	TelegramBotToken string
	// SiteURL — адрес сайта: туда возвращаемся и отсюда redirect_uri
	SiteURL string
}

type Service struct {
	cfg     Config
	users   *user.Service
	http    *http.Client
	log     *slog.Logger
	vkAuth  string
	vkAPI   string
	nowFunc func() time.Time
}

func New(cfg Config, users *user.Service, log *slog.Logger) *Service {
	cfg.SiteURL = strings.TrimRight(cfg.SiteURL, "/")
	return &Service{cfg: cfg, users: users, http: &http.Client{Timeout: 15 * time.Second}, log: log,
		vkAuth: "https://id.vk.com/authorize", vkAPI: "https://id.vk.com/oauth2", nowFunc: time.Now}
}

// VKEnabled — вход через ВК настроен.
func (s *Service) VKEnabled() bool { return s.cfg.VKClientID != "" }

// TelegramBotID — числовой id бота (часть токена до двоеточия); пусто — Telegram выключен.
func (s *Service) TelegramBotID() string {
	id, _, ok := strings.Cut(s.cfg.TelegramBotToken, ":")
	if !ok {
		return ""
	}
	return id
}

func (s *Service) vkRedirectURI() string { return s.cfg.SiteURL + "/api/auth/vk/callback" }

const vkCookie = "vk_oauth"

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// VKStart — GET /api/auth/vk/start?mode=login|link&consent=1.
func (s *Service) VKStart() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.VKEnabled() {
			s.back(w, r, "/signin", url.Values{"social_error": {"Вход через ВКонтакте пока не настроен"}})
			return
		}
		mode := "login"
		if r.URL.Query().Get("mode") == "link" {
			mode = "link"
		}
		consent := "0"
		if r.URL.Query().Get("consent") == "1" {
			consent = "1"
		}
		state, verifier := randomString(24), randomString(48)
		http.SetCookie(w, &http.Cookie{Name: vkCookie, Value: strings.Join([]string{state, verifier, mode, consent}, "."),
			Path: "/api/auth/vk/", MaxAge: 600, HttpOnly: true, Secure: strings.HasPrefix(s.cfg.SiteURL, "https://"),
			SameSite: http.SameSiteLaxMode})
		sum := sha256.Sum256([]byte(verifier))
		q := url.Values{
			"response_type":         {"code"},
			"client_id":             {s.cfg.VKClientID},
			"redirect_uri":          {s.vkRedirectURI()},
			"state":                 {state},
			"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
			"code_challenge_method": {"S256"},
			"scope":                 {"email"},
		}
		http.Redirect(w, r, s.vkAuth+"?"+q.Encode(), http.StatusFound)
	})
}

// VKCallback — GET /api/auth/vk/callback?code=&state=&device_id=.
func (s *Service) VKCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(vkCookie)
		http.SetCookie(w, &http.Cookie{Name: vkCookie, Value: "", Path: "/api/auth/vk/", MaxAge: -1})
		parts := []string{}
		if err == nil {
			parts = strings.Split(c.Value, ".")
		}
		q := r.URL.Query()
		if len(parts) != 4 || q.Get("state") == "" || !hmac.Equal([]byte(parts[0]), []byte(q.Get("state"))) {
			s.back(w, r, "/signin", url.Values{"social_error": {"Вход прерван — попробуйте ещё раз"}})
			return
		}
		mode, consent := parts[2], parts[3] == "1"
		fail := func(msg string) {
			if mode == "link" {
				s.back(w, r, "/settings", url.Values{"section": {"security"}, "social_error": {msg}})
			} else {
				s.back(w, r, "/signin", url.Values{"social_error": {msg}})
			}
		}
		if q.Get("error") != "" || q.Get("code") == "" {
			fail("ВКонтакте не подтвердил вход")
			return
		}
		id, err := s.vkIdentity(r.Context(), q.Get("code"), parts[1], q.Get("device_id"), q.Get("state"))
		if err != nil {
			s.log.Warn("VK ID: вход не удался", "err", err)
			fail("Не удалось получить данные ВКонтакте — попробуйте ещё раз")
			return
		}
		s.finish(w, r, id, mode == "link", consent)
	})
}

// finish — вход или привязка и возврат на сайт.
func (s *Service) finish(w http.ResponseWriter, r *http.Request, id user.Identity, link, consent bool) {
	ctx := r.Context()
	if link {
		if err := s.users.LinkIdentity(ctx, id); err != nil {
			s.back(w, r, "/settings", url.Values{"section": {"security"}, "social_error": {message(err)}})
			return
		}
		s.back(w, r, "/settings", url.Values{"section": {"security"}, "linked": {id.Provider}})
		return
	}
	auth, err := s.users.SocialLogin(ctx, id, consent)
	switch {
	case errors.Is(err, user.ErrNeedConsent):
		s.back(w, r, "/signup", url.Values{"social": {id.Provider}})
	case err != nil:
		s.back(w, r, "/signin", url.Values{"social_error": {message(err)}})
	case auth.TotpTicket != "":
		s.back(w, r, "/signin", url.Values{"totp": {auth.TotpTicket}})
	default:
		s.back(w, r, fmt.Sprintf("/profile/%d", auth.ID), nil)
	}
}

func (s *Service) back(w http.ResponseWriter, r *http.Request, path string, q url.Values) {
	target := s.cfg.SiteURL + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func message(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Message
	}
	return "Не получилось войти, попробуйте ещё раз"
}

// vkIdentity — код → токен → профиль.
func (s *Service) vkIdentity(ctx context.Context, code, verifier, deviceID, state string) (user.Identity, error) {
	var tok struct {
		AccessToken string `json:"access_token"`
		UserID      any    `json:"user_id"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	err := s.vkPost(ctx, "/auth", url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"client_id": {s.cfg.VKClientID}, "device_id": {deviceID}, "redirect_uri": {s.vkRedirectURI()}, "state": {state},
	}, &tok)
	if err != nil {
		return user.Identity{}, err
	}
	if tok.AccessToken == "" {
		return user.Identity{}, fmt.Errorf("токен: %s %s", tok.Error, tok.Description)
	}
	var info struct {
		User struct {
			UserID    any    `json:"user_id"`
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Email     string `json:"email"`
		} `json:"user"`
		Error string `json:"error"`
	}
	if err := s.vkPost(ctx, "/user_info", url.Values{"client_id": {s.cfg.VKClientID}, "access_token": {tok.AccessToken}}, &info); err != nil {
		return user.Identity{}, err
	}
	uid := strings.TrimSpace(fmt.Sprint(info.User.UserID))
	if uid == "" || uid == "<nil>" || uid == "0" {
		return user.Identity{}, fmt.Errorf("профиль без user_id: %s", info.Error)
	}
	return user.Identity{
		Provider:   user.ProviderVK,
		ProviderID: uid,
		Name:       strings.TrimSpace(info.User.FirstName + " " + info.User.LastName),
		Email:      info.User.Email,
	}, nil
}

func (s *Service) vkPost(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.vkAPI+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("VK %s: HTTP %d", path, resp.StatusCode)
	}
	return nil
}

// ---------- Telegram ----------

// telegramMaxAge — сколько действительны данные входа Telegram.
const telegramMaxAge = 24 * time.Hour

var errTelegram = apperr.New("Telegram не подтвердил вход — попробуйте ещё раз")

// TelegramIdentity — проверка данных входа (JSON из tgAuthResult или из виджета).
func (s *Service) TelegramIdentity(data string) (user.Identity, error) {
	if s.TelegramBotID() == "" {
		return user.Identity{}, apperr.New("Вход через Telegram пока не настроен")
	}
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	var fields map[string]any
	if err := dec.Decode(&fields); err != nil {
		return user.Identity{}, errTelegram
	}
	hash, _ := fields["hash"].(string)
	if hash == "" {
		return user.Identity{}, errTelegram
	}
	keys := make([]string, 0, len(fields))
	vals := map[string]string{}
	for k, v := range fields {
		if k == "hash" || v == nil {
			continue
		}
		vals[k] = fmt.Sprint(v)
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + vals[k]
	}
	secret := sha256.Sum256([]byte(s.cfg.TelegramBotToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(hash))) {
		return user.Identity{}, errTelegram
	}
	var authDate int64
	fmt.Sscan(vals["auth_date"], &authDate)
	if authDate == 0 || s.nowFunc().Sub(time.Unix(authDate, 0)) > telegramMaxAge {
		return user.Identity{}, apperr.New("Данные входа Telegram устарели — войдите ещё раз")
	}
	id := vals["id"]
	if id == "" {
		return user.Identity{}, errTelegram
	}
	name := strings.TrimSpace(vals["first_name"] + " " + vals["last_name"])
	if u := vals["username"]; u != "" {
		name = strings.TrimSpace(name + " (@" + u + ")")
	}
	return user.Identity{Provider: user.ProviderTelegram, ProviderID: id, Name: name, Login: vals["username"]}, nil
}

// Telegram — вход или привязка по данным Telegram.
func (s *Service) Telegram(ctx context.Context, data string, link, consent bool) (user.Auth, error) {
	id, err := s.TelegramIdentity(data)
	if err != nil {
		return user.Auth{}, err
	}
	if link {
		if err := s.users.LinkIdentity(ctx, id); err != nil {
			return user.Auth{}, err
		}
		sess, err := s.users.Current(ctx)
		if err != nil {
			return user.Auth{}, err
		}
		return user.Auth{Profile: user.Profile{ID: sess.ID, Login: sess.Login}}, nil
	}
	return s.users.SocialLogin(ctx, id, consent)
}
