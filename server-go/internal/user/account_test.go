package user

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/storage"
	"anidale/internal/testenv"
)

const (
	uaChrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	uaIPhone = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Mobile/15E148 Safari/604.1"
)

// device — запрос с другого устройства: свой User-Agent, адрес и (если есть) кука сеанса.
func device(t *testing.T, ua, ip, refresh string) (context.Context, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/graphql", nil)
	r.RemoteAddr = ip + ":4444"
	r.Header.Set("User-Agent", ua)
	if refresh != "" {
		r.AddCookie(&http.Cookie{Name: cookieRefresh, Value: refresh})
	}
	rec := httptest.NewRecorder()
	var ctx context.Context
	httpx.WithRequest(false, false)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	})).ServeHTTP(rec, r)
	return ctx, rec
}

// signIn входит с устройства и возвращает куку сеанса.
func signIn(t *testing.T, s *Service, email, ua, ip string) string {
	t.Helper()
	ctx, rec := device(t, ua, ip, "")
	if _, err := s.Login(ctx, email, strongPass); err != nil {
		t.Fatalf("вход: %v", err)
	}
	refresh, ok := cookie(rec, cookieRefresh)
	if !ok {
		t.Fatal("нет refreshToken")
	}
	return refresh
}

// registered — пользователь с настоящим паролем (через регистрацию).
func registered(t *testing.T, s *Service) (int, string) {
	t.Helper()
	allowDomain("anidale-test.ru")
	email := uniqueEmail(t)
	ctx, _ := testenv.Request(t, nil)
	auth, err := s.Register(ctx, email, strongPass, strongPass, true)
	if err != nil {
		t.Fatal(err)
	}
	return auth.ID, email
}

// at — запрос с компьютера с этим сеансом.
func at(t *testing.T, refresh string) context.Context {
	t.Helper()
	c, _ := device(t, uaChrome, "93.184.216.34", refresh)
	return c
}

func TestSessionsList(t *testing.T) {
	s, _ := newService(t)
	_, email := registered(t, s)
	pc := signIn(t, s, email, uaChrome, "93.184.216.34")
	phone := signIn(t, s, email, uaIPhone, "2a02:6b8:a::a")

	list, err := s.Sessions(at(t, pc))
	if err != nil {
		t.Fatal(err)
	}
	// Регистрация тоже сеанс: всего три, текущий первым
	if len(list) != 3 || !list[0].Current || list[1].Current || list[2].Current {
		t.Fatalf("сеансы: %+v", list)
	}
	cur := list[0]
	if cur.Browser != "Chrome 120" || cur.OS != "Windows" || cur.Mobile || cur.IP != "93.184.*.*" {
		t.Errorf("текущий сеанс: %+v", cur)
	}
	var phoneSession SessionInfo
	for _, x := range list {
		if x.Mobile {
			phoneSession = x
		}
	}
	if phoneSession.Browser != "Safari 17" || phoneSession.OS != "iPhone, iOS 17" || phoneSession.IP != "2a02:6b8:*" {
		t.Errorf("телефон: %+v", phoneSession)
	}

	// Свой текущий так не завершить, чужой (другого пользователя) — тоже
	pcCtx := at(t, pc)
	if _, err := s.EndSession(pcCtx, cur.ID); err == nil {
		t.Error("завершён текущий сеанс")
	}
	other := testenv.NewUser(t)
	if _, err := s.EndSession(testenv.Ctx(t, other), phoneSession.ID); err == nil {
		t.Error("чужой пользователь завершил сеанс")
	}
	if ok, err := s.EndSession(pcCtx, phoneSession.ID); !ok || err != nil {
		t.Fatalf("завершить телефон: %v", err)
	}
	phoneCtx, _ := device(t, uaIPhone, "2a02:6b8:a::a", phone)
	if _, err := s.Current(phoneCtx); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("телефон не вышел: %v", err)
	}

	// «Завершить все, кроме текущего»: остаётся только этот
	signIn(t, s, email, uaIPhone, "10.0.0.7")
	n, err := s.EndOtherSessions(at(t, pc))
	if err != nil || n != 2 {
		t.Fatalf("завершены: %d, %v", n, err)
	}
	list, _ = s.Sessions(at(t, pc))
	if len(list) != 1 || !list[0].Current {
		t.Errorf("после «завершить все»: %+v", list)
	}
	if _, err := s.Sessions(testenv.Guest(t)); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("гость видит сеансы: %v", err)
	}
}

func TestSessionActivity(t *testing.T) {
	s, _ := newService(t)
	_, email := registered(t, s)
	pc := signIn(t, s, email, uaChrome, "93.184.216.34")
	old := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	if _, err := s.db.Exec(context.Background(), `UPDATE "Token" SET "lastUsedAt" = $1 WHERE "refreshToken" = $2`, old, pc); err != nil {
		t.Fatal(err)
	}
	ctx, _ := device(t, uaChrome, "93.185.1.1", pc)
	if _, err := s.Current(ctx); err != nil {
		t.Fatal(err)
	}
	var last time.Time
	var ip string
	if err := s.db.QueryRow(context.Background(), `SELECT "lastUsedAt", ip FROM "Token" WHERE "refreshToken" = $1`, pc).Scan(&last, &ip); err != nil {
		t.Fatal(err)
	}
	if !last.After(old.Add(50*time.Minute)) || ip != "93.185.1.1" {
		t.Errorf("активность не обновилась: %v %s", last, ip)
	}
}

func TestParseUserAgent(t *testing.T) {
	cases := []struct {
		ua      string
		browser string
		os      string
		mobile  bool
	}{
		{uaChrome, "Chrome 120", "Windows", false},
		{uaIPhone, "Safari 17", "iPhone, iOS 17", true},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 YaBrowser/24.4.0.0 Safari/537.36", "Яндекс Браузер 24", "Windows", false},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36 Edg/120.0.0.0", "Edge 120", "Windows", false},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0", "Firefox 121", "Linux", false},
		{"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36", "Chrome 120", "Android 14", true},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_2) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Safari/605.1.15", "Safari 17", "macOS", false},
		{"", "Неизвестный браузер", "Неизвестное устройство", false},
	}
	for _, c := range cases {
		got := ParseUserAgent(c.ua)
		if got.Browser != c.browser || got.OS != c.os || got.Mobile != c.mobile {
			t.Errorf("%q: %+v", c.ua, got)
		}
	}
	for ip, want := range map[string]string{"93.184.216.34": "93.184.*.*", "2a02:6b8::1": "2a02:6b8:*", "мусор": "Неизвестно"} {
		if got := MaskIP(ip); got != want {
			t.Errorf("MaskIP(%s) = %s, ждали %s", ip, got, want)
		}
	}
}

func TestDeleteAccountAndRestore(t *testing.T) {
	s, _ := newService(t)
	id, email := registered(t, s)
	pc := signIn(t, s, email, uaChrome, "93.184.216.34")
	phone := signIn(t, s, email, uaIPhone, "10.1.1.1")
	viewer := testenv.Ctx(t, testenv.NewUser(t))

	if _, err := s.DeleteAccount(at(t, pc), "неверный"); message(err) != "Пароль указан неверно" {
		t.Fatalf("неверный пароль: %v", err)
	}
	if _, err := s.DeleteAccount(testenv.Guest(t), strongPass); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("гость удалил аккаунт: %v", err)
	}
	ctx, rec := device(t, uaChrome, "93.184.216.34", pc)
	until, err := s.DeleteAccount(ctx, strongPass)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(until) - DeletionGrace; d > time.Minute || d < -time.Minute {
		t.Errorf("удалится %v, ждали через 7 дней", until)
	}
	if v, ok := cookie(rec, cookieRefresh); !ok || v != "" {
		t.Error("кука сеанса не стёрта")
	}
	// Все сеансы завершены
	for _, refresh := range []string{pc, phone} {
		c, _ := device(t, uaChrome, "93.184.216.34", refresh)
		if _, err := s.Current(c); !errors.Is(err, apperr.Unauthorized) {
			t.Errorf("сеанс пережил удаление: %v", err)
		}
	}
	// Страница сразу скрыта
	p, err := s.Find(viewer, id)
	if err != nil || !p.Deleted || p.Login != DeletedLogin || p.Avatar != "" || p.Email != "" {
		t.Errorf("страница ждущего удаления: %+v, %v", p, err)
	}
	if err := s.AssertExists(viewer, id); err == nil {
		t.Error("ждущий удаления «существует»: ему можно написать")
	}
	if got, _ := s.ProfilesByIDs(viewer, []int{id}); len(got) != 1 || got[0].Login != DeletedLogin {
		t.Errorf("ProfilesByIDs: %+v", got)
	}

	// Вход в течение 7 дней отменяет удаление
	signIn(t, s, email, uaChrome, "93.184.216.34")
	if p, _ := s.Find(viewer, id); p.Deleted || p.Login == DeletedLogin {
		t.Errorf("после входа страница всё ещё удалена: %+v", p)
	}
	// И очередь его не тронет
	if n, err := s.PurgeDue(context.Background(), time.Now().Add(30*24*time.Hour)); err != nil || countUser(t, s, id, `"deletedAt" IS NOT NULL`) {
		t.Errorf("стёрт аккаунт с отменённым удалением: %d, %v", n, err)
	}
}

func countUser(t *testing.T, s *Service, id int, cond string) bool {
	t.Helper()
	var ok bool
	if err := s.db.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM "User" WHERE id = $1 AND `+cond+`)`, id).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func exists(t *testing.T, s *Service, query string, args ...any) bool {
	t.Helper()
	var ok bool
	if err := s.db.QueryRow(context.Background(), `SELECT EXISTS (`+query+`)`, args...).Scan(&ok); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return ok
}

func TestPurgeAnonymizesAndCleansFiles(t *testing.T) {
	s, _ := newService(t)
	dir := t.TempDir()
	files := storage.New(dir, testenv.Log())
	s.SetImages(nil, files)
	bg := context.Background()

	id, email := registered(t, s)
	friend := testenv.NewUser(t)
	exec := func(q string, args ...any) int {
		t.Helper()
		var out int
		if err := s.db.QueryRow(bg, q, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return out
	}
	// Файлы: свой (удалится) и такой же, как у друга (общий — останется)
	own := fmt.Sprintf("photos/own-%d", id)
	shared := fmt.Sprintf("photos/shared-%d", id)
	for _, f := range []string{own, shared} {
		full := files.Full(f + ".webp")
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("webp"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO "Photo" ("userId", medium) VALUES ($1, $2) RETURNING id`, id, own)
	exec(`INSERT INTO "Photo" ("userId", medium) VALUES ($1, $2) RETURNING id`, id, shared)
	exec(`INSERT INTO "Photo" ("userId", medium) VALUES ($1, $2) RETURNING id`, friend.ID, shared)

	// Своя запись с чужим комментарием, свой комментарий у друга, переписка, подписка
	wall := exec(`INSERT INTO "Post" (description, owner) VALUES ('моя запись', $1) RETURNING id`, id)
	exec(`INSERT INTO "Comment" (text, "userId", "postId") VALUES ('друг пишет', $1, $2) RETURNING id`, friend.ID, wall)
	friendPost := exec(`INSERT INTO "Post" (description, owner) VALUES ('запись друга', $1) RETURNING id`, friend.ID)
	myComment := exec(`INSERT INTO "Comment" (text, "userId", "postId") VALUES ('мой комментарий', $1, $2) RETURNING id`, id, friendPost)
	repost := exec(`INSERT INTO "Post" (description, owner, "repostOfId") VALUES ('', $1, $2) RETURNING id`, friend.ID, wall)
	conv := exec(`INSERT INTO "Conversation" ("userAId", "userBId") VALUES ($1, $2) RETURNING id`, min(id, friend.ID), max(id, friend.ID))
	msg := exec(`INSERT INTO "Message" (text, "conversationId", "senderId") VALUES ('привет', $1, $2) RETURNING id`, conv, id)
	exec(`INSERT INTO "Subscription" ("followerId", "followingId") VALUES ($1, $2) RETURNING id`, id, friend.ID)
	exec(`INSERT INTO "Like" ("userId", "postId") VALUES ($1, $2) RETURNING id`, id, friendPost)

	pc := signIn(t, s, email, uaChrome, "93.184.216.34")
	ctx, _ := device(t, uaChrome, "93.184.216.34", pc)
	if _, err := s.DeleteAccount(ctx, strongPass); err != nil {
		t.Fatal(err)
	}
	// До срока ничего не стирается
	if n, err := s.PurgeDue(bg, time.Now()); err != nil || n != 0 {
		t.Fatalf("стёрто до срока: %d, %v", n, err)
	}
	n, err := s.PurgeDue(bg, time.Now().Add(DeletionGrace+time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("очередь: %d, %v", n, err)
	}

	// Строка осталась обезличенной
	var login, mail, pass string
	if err := s.db.QueryRow(bg, `SELECT login, email, pass FROM "User" WHERE id = $1`, id).Scan(&login, &mail, &pass); err != nil {
		t.Fatal(err)
	}
	if login != DeletedLogin || mail == email || pass != "" {
		t.Errorf("не обезличен: %s %s %q", login, mail, pass)
	}
	if _, err := s.Login(testenv.Guest(t), email, strongPass); message(err) != "Пользователь не найден" {
		t.Errorf("вход в стёртый аккаунт: %v", err)
	}
	// Почта свободна: можно зарегистрироваться заново
	if _, err := s.Register(testenv.Guest(t), email, strongPass, strongPass, true); err != nil {
		t.Errorf("повторная регистрация: %v", err)
	}

	// Чужое цело: сообщение в диалоге, комментарий у друга; своё — стёрто
	if !exists(t, s, `SELECT 1 FROM "Message" WHERE id = $1`, msg) {
		t.Error("пропало сообщение в чужом диалоге")
	}
	if !exists(t, s, `SELECT 1 FROM "Comment" WHERE id = $1`, myComment) {
		t.Error("пропал комментарий под чужой записью")
	}
	if exists(t, s, `SELECT 1 FROM "Post" WHERE id = $1`, wall) {
		t.Error("своя запись осталась")
	}
	if !exists(t, s, `SELECT 1 FROM "Post" WHERE id = $1 AND "repostDeleted" AND "repostOfId" IS NULL`, repost) {
		t.Error("репост друга не помечен «запись удалена»")
	}
	for _, q := range []string{
		`SELECT 1 FROM "Subscription" WHERE "followerId" = $1`,
		`SELECT 1 FROM "Like" WHERE "userId" = $1`,
		`SELECT 1 FROM "Photo" WHERE "userId" = $1`,
		`SELECT 1 FROM "Token" WHERE "userId" = $1`,
	} {
		if exists(t, s, q, id) {
			t.Errorf("осталось: %s", q)
		}
	}
	if _, err := os.Stat(files.Full(own + ".webp")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("свой файл не удалён: %v", err)
	}
	if _, err := os.Stat(files.Full(shared + ".webp")); err != nil {
		t.Errorf("общий файл удалён: %v", err)
	}
	// Повторный проход ничего не делает
	if n, err := s.PurgeDue(bg, time.Now().Add(DeletionGrace+time.Minute)); err != nil || n != 0 {
		t.Errorf("повторный проход: %d, %v", n, err)
	}
}
