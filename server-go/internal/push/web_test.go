package push

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"

	"anidale/internal/testenv"
)

func TestNormalizeSubscription(t *testing.T) {
	ok := `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","expirationTime":null,"keys":{"auth":"a","p256dh":"p"}}`
	got, err := normalizeSubscription(ok)
	if err != nil || got != `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","keys":{"p256dh":"p","auth":"a"}}` {
		t.Fatalf("%s, %v", got, err)
	}
	for _, bad := range []string{
		`{"endpoint":"https://evil.example/x","keys":{"auth":"a","p256dh":"p"}}`,
		`{"endpoint":"http://fcm.googleapis.com/x","keys":{"auth":"a","p256dh":"p"}}`,
		`{"endpoint":"https://127.0.0.1/x","keys":{"auth":"a","p256dh":"p"}}`,
		`{"endpoint":"https://fcm.googleapis.com.evil.example/x","keys":{"auth":"a","p256dh":"p"}}`,
		`{"endpoint":"https://fcm.googleapis.com/x","keys":{}}`,
		`не json`,
	} {
		if _, err := normalizeSubscription(bad); err == nil {
			t.Errorf("принята подписка %s", bad)
		}
	}
	if !allowedHost("web.push.apple.com") || !allowedHost("wns2-db5p.notify.windows.com") || allowedHost("push.apple.com.evil.io") {
		t.Error("allowedHost")
	}
}

func TestWebURL(t *testing.T) {
	cases := map[string]Message{
		"/messages/5":  {Data: map[string]string{"kind": "message", "peerId": "5"}},
		"/feed?post=7": {Data: map[string]string{"kind": "notification", "postId": "7", "actorId": "3"}},
		"/anime/9":     {Data: map[string]string{"releaseId": "9"}},
		"/profile/3":   {Data: map[string]string{"actorId": "3"}},
		"/feed":        {},
	}
	for want, m := range cases {
		if got := webURL(m); got != want {
			t.Errorf("%v: %s, ждали %s", m.Data, got, want)
		}
	}
}

func TestSendWeb(t *testing.T) {
	// Ключи «браузера»
	browser, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	status := http.StatusCreated
	var gotAuth string
	var gotLen int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotLen = r.ContentLength
		w.WriteHeader(status)
	}))
	defer srv.Close()

	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{http: srv.Client(), log: testenv.Log(), vapidPublic: pub, vapidPrivate: priv, subscriber: "https://anidale.ru"}
	sub, _ := json.Marshal(map[string]any{"endpoint": srv.URL + "/push/1", "keys": map[string]string{
		"p256dh": base64.RawURLEncoding.EncodeToString(browser.PublicKey().Bytes()),
		"auth":   base64.RawURLEncoding.EncodeToString(auth),
	}})
	m := Message{Title: "anya", Body: "Новое сообщение", Tag: "m1", Data: map[string]string{"kind": "message", "peerId": "1"}}
	gone, err := s.sendWeb(t.Context(), string(sub), m)
	if err != nil || gone {
		t.Fatalf("отправка: gone=%v, %v", gone, err)
	}
	if !strings.HasPrefix(gotAuth, "vapid t=") || !strings.Contains(gotAuth, pub) || gotLen <= 0 {
		t.Errorf("заголовок VAPID %q, тело %d", gotAuth, gotLen)
	}
	status = http.StatusGone
	if gone, _ := s.sendWeb(t.Context(), string(sub), m); !gone {
		t.Error("410 — подписку надо забыть")
	}
}
