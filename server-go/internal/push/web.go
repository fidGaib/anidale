package push

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"anidale/internal/platform/apperr"
)

// Web push: браузер подписывается открытым ключом VAPID сайта и присылает подписку
// (endpoint push-службы браузера и ключи шифрования). Сообщение шифруется для браузера (RFC 8291)
// и подписывается ключом сайта (RFC 8292); push-служба доставляет его в service worker.

// webHosts — push-службы браузеров. Подписка с другим адресом отклоняется: иначе через неё
// можно было бы заставить сервер отправлять запросы на произвольные адреса.
var webHosts = []string{
	"fcm.googleapis.com",                // Chrome, Яндекс Браузер, Edge (часть), Opera
	"updates.push.services.mozilla.com", // Firefox
	".push.apple.com",                   // Safari
	".notify.windows.com",               // Edge
}

type subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// EnableWeb — ключи VAPID из базы (при первом запуске создаются). subscriber — адрес сайта.
func (s *Service) EnableWeb(ctx context.Context, subscriber string) error {
	err := s.db.QueryRow(ctx, `SELECT "publicKey", "privateKey" FROM "WebPushKey" WHERE id = 1`).Scan(&s.vapidPublic, &s.vapidPrivate)
	if err != nil {
		priv, pub, genErr := webpush.GenerateVAPIDKeys()
		if genErr != nil {
			return genErr
		}
		if _, err := s.db.Exec(ctx, `INSERT INTO "WebPushKey" (id, "publicKey", "privateKey") VALUES (1, $1, $2)
			ON CONFLICT (id) DO NOTHING`, pub, priv); err != nil {
			return err
		}
		if err := s.db.QueryRow(ctx, `SELECT "publicKey", "privateKey" FROM "WebPushKey" WHERE id = 1`).Scan(&s.vapidPublic, &s.vapidPrivate); err != nil {
			return err
		}
		s.log.Info("web push: созданы ключи VAPID")
	}
	s.subscriber = subscriber
	return nil
}

// WebKey — открытый ключ VAPID для подписки в браузере; пусто — web push выключен.
func (s *Service) WebKey() string {
	if s == nil {
		return ""
	}
	return s.vapidPublic
}

// normalizeSubscription — проверенная подписка в одинаковом виде (повторная подписка — тот же токен).
func normalizeSubscription(raw string) (string, error) {
	var sub subscription
	if err := json.Unmarshal([]byte(raw), &sub); err != nil || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		return "", apperr.New("Неверная подписка браузера")
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || !allowedHost(u.Hostname()) {
		return "", apperr.New("Этот браузер не поддерживается для уведомлений")
	}
	out, _ := json.Marshal(sub)
	return string(out), nil
}

func allowedHost(host string) bool {
	host = strings.ToLower(host)
	for _, h := range webHosts {
		if strings.HasPrefix(h, ".") {
			if strings.HasSuffix(host, h) {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

// webURL — куда вести по нажатию на уведомление.
func webURL(m Message) string {
	d := m.Data
	switch {
	case d["kind"] == "message" && d["peerId"] != "":
		return "/messages/" + d["peerId"]
	case d["postId"] != "":
		return "/feed?post=" + d["postId"]
	case d["releaseId"] != "":
		return "/anime/" + d["releaseId"]
	case d["communityId"] != "":
		return "/community/" + d["communityId"]
	case d["actorId"] != "" && d["actorId"] != "0":
		return "/profile/" + d["actorId"]
	}
	return "/feed"
}

// sendWeb — одно сообщение в браузер. gone — подписка больше не действует.
func (s *Service) sendWeb(ctx context.Context, token string, m Message) (gone bool, err error) {
	var sub webpush.Subscription
	if err := json.Unmarshal([]byte(token), &sub); err != nil {
		return true, nil
	}
	payload, _ := json.Marshal(map[string]string{"title": m.Title, "body": m.Body, "tag": m.Tag, "url": webURL(m)})
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &sub, &webpush.Options{
		HTTPClient:      s.http,
		Subscriber:      s.subscriber,
		VAPIDPublicKey:  s.vapidPublic,
		VAPIDPrivateKey: s.vapidPrivate,
		TTL:             int((24 * time.Hour).Seconds()),
		Urgency:         webpush.UrgencyHigh,
	})
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return true, nil
	case resp.StatusCode/100 != 2:
		return false, &webError{resp.StatusCode}
	}
	return false, nil
}

type webError struct{ status int }

func (e *webError) Error() string { return "web push: HTTP " + http.StatusText(e.status) }
