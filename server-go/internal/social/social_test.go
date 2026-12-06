package social

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"anidale/internal/platform/httpx"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

const botToken = "123456:TEST-token-for-anidale-tests-0000000"

// signed — данные входа Telegram, подписанные как это делает Telegram.
func signed(fields map[string]any) string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = fmt.Sprintf("%s=%v", k, fields[k])
	}
	secret := sha256.Sum256([]byte(botToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	fields["hash"] = hex.EncodeToString(mac.Sum(nil))
	b, _ := json.Marshal(fields)
	return string(b)
}

func TestTelegram(t *testing.T) {
	d := testsvc.New(t)
	s := New(Config{TelegramBotToken: botToken, SiteURL: "https://anidale.ru"}, d.Users, testenv.Log())
	if s.TelegramBotID() != "123456" {
		t.Fatalf("bot id %q", s.TelegramBotID())
	}
	tgID := time.Now().UnixNano() % 1_000_000_000
	data := signed(map[string]any{"id": tgID, "first_name": "Аня", "username": "anya_tg", "auth_date": time.Now().Unix()})

	// Подделка и просрочка
	if _, err := s.TelegramIdentity(strings.Replace(data, "Аня", "Боб", 1)); err == nil {
		t.Error("подделанные данные приняты")
	}
	old := signed(map[string]any{"id": tgID, "first_name": "Аня", "auth_date": time.Now().Add(-48 * time.Hour).Unix()})
	if _, err := s.TelegramIdentity(old); err == nil {
		t.Error("устаревшие данные приняты")
	}

	// Без согласия новый аккаунт не создаётся
	if _, err := s.Telegram(testenv.Guest(t), data, false, false); err == nil {
		t.Error("аккаунт создан без согласия")
	}
	ctx, rec := testenv.Request(t, nil)
	auth, err := s.Telegram(ctx, data, false, true)
	if err != nil || auth.ID == 0 || auth.AccessToken == "" {
		t.Fatalf("регистрация через Telegram: %+v, %v", auth, err)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "refreshToken") {
		t.Error("нет куки сеанса")
	}
	// Второй вход — тот же аккаунт
	again, err := s.Telegram(testenv.Guest(t), data, false, false)
	if err != nil || again.ID != auth.ID {
		t.Fatalf("повторный вход: %+v, %v", again, err)
	}
	// Единственный способ входа отвязать нельзя
	me := testenv.Ctx(t, testenv.User{ID: auth.ID, Login: auth.Login})
	if _, err := d.Users.UnlinkIdentity(me, "telegram"); err == nil {
		t.Error("отвязан последний способ входа")
	}
	// Чужой аккаунт с этим Telegram привязать нельзя
	other := testenv.Ctx(t, testenv.NewUser(t))
	if _, err := s.Telegram(other, data, true, false); err == nil {
		t.Error("Telegram привязан ко второму пользователю")
	}
}

func TestVKFlow(t *testing.T) {
	d := testsvc.New(t)
	vkUser := fmt.Sprint(time.Now().UnixNano() % 1_000_000_000)
	var gotVerifier string
	vk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/oauth2/auth":
			gotVerifier = r.FormValue("code_verifier")
			if r.FormValue("code") != "the-code" || r.FormValue("client_id") != "54321" || r.FormValue("device_id") != "dev" {
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "vk-token", "user_id": vkUser})
		case "/oauth2/user_info":
			if r.FormValue("access_token") != "vk-token" {
				http.Error(w, "{}", 401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"user_id": vkUser, "first_name": "Иван", "last_name": "Петров"}})
		}
	}))
	defer vk.Close()
	s := New(Config{VKClientID: "54321", SiteURL: "https://anidale.ru"}, d.Users, testenv.Log())
	s.vkAPI = vk.URL + "/oauth2"
	h := httpx.WithRequest(false, false)

	serve := func(handler http.Handler, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.RemoteAddr = "10.9.8.7:1"
		for _, c := range cookies {
			r.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h(handler).ServeHTTP(rec, r)
		return rec
	}
	start := serve(s.VKStart(), "/api/auth/vk/start?mode=login&consent=1")
	loc, _ := url.Parse(start.Header().Get("Location"))
	if loc.Host != "id.vk.com" || loc.Query().Get("code_challenge_method") != "S256" ||
		loc.Query().Get("redirect_uri") != "https://anidale.ru/api/auth/vk/callback" {
		t.Fatalf("редирект на VK: %s", loc)
	}
	cookie := start.Result().Cookies()[0]
	state := loc.Query().Get("state")

	// Чужой state — отказ
	bad := serve(s.VKCallback(), "/api/auth/vk/callback?code=the-code&device_id=dev&state=evil", cookie)
	if !strings.Contains(bad.Header().Get("Location"), "social_error") {
		t.Errorf("подделанный state: %s", bad.Header().Get("Location"))
	}
	ok := serve(s.VKCallback(), "/api/auth/vk/callback?code=the-code&device_id=dev&state="+url.QueryEscape(state), cookie)
	if !strings.HasPrefix(ok.Header().Get("Location"), "https://anidale.ru/profile/") {
		t.Fatalf("вход через VK: %s", ok.Header().Get("Location"))
	}
	if gotVerifier == "" || !strings.Contains(cookie.Value, gotVerifier) {
		t.Error("code_verifier не из куки")
	}
	var name string
	if err := testenv.DB(t).QueryRow(t.Context(), `SELECT name FROM "UserIdentity" WHERE provider = 'vk' AND "providerId" = $1`, vkUser).Scan(&name); err != nil || name != "Иван Петров" {
		t.Errorf("привязка VK: %q, %v", name, err)
	}

	// Без согласия — на страницу регистрации
	start2 := serve(s.VKStart(), "/api/auth/vk/start")
	vkUser = vkUser + "1"
	loc2, _ := url.Parse(start2.Header().Get("Location"))
	res := serve(s.VKCallback(), "/api/auth/vk/callback?code=the-code&device_id=dev&state="+url.QueryEscape(loc2.Query().Get("state")), start2.Result().Cookies()[0])
	if !strings.HasPrefix(res.Header().Get("Location"), "https://anidale.ru/signup?social=vk") {
		t.Errorf("без согласия: %s", res.Header().Get("Location"))
	}
}
