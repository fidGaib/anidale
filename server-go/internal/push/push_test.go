package push_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"anidale/internal/push"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

func tokens(t *testing.T, userID int) []string {
	t.Helper()
	rows, err := testenv.DB(t).Query(context.Background(), `SELECT token FROM "PushToken" WHERE "userId" = $1 ORDER BY token`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestRegisterMovesTokenBetweenAccounts(t *testing.T) {
	d := testsvc.New(t)
	s, err := push.NewService(testenv.DB(t), d.Users, "", testenv.Log())
	if err != nil {
		t.Fatal(err)
	}
	if s.Enabled() {
		t.Fatal("без файла Firebase push должен быть выключен")
	}
	a, b := testenv.NewUser(t), testenv.NewUser(t)

	if _, err := s.Register(testenv.Ctx(t, a), "tok-1", "android"); err != nil {
		t.Fatal(err)
	}
	if got := tokens(t, a.ID); len(got) != 1 || got[0] != "tok-1" {
		t.Fatalf("токены a: %v", got)
	}
	// Тот же телефон, вошёл другой человек — токен переходит к нему
	if _, err := s.Register(testenv.Ctx(t, b), "tok-1", "android"); err != nil {
		t.Fatal(err)
	}
	if got := tokens(t, a.ID); len(got) != 0 {
		t.Fatalf("у a остались токены: %v", got)
	}
	if got := tokens(t, b.ID); len(got) != 1 {
		t.Fatalf("токены b: %v", got)
	}
	if _, err := s.Unregister(testenv.Guest(t), "tok-1"); err != nil {
		t.Fatal(err)
	}
	if got := tokens(t, b.ID); len(got) != 0 {
		t.Fatalf("токен не удалён: %v", got)
	}
	// Отправка при выключенном push ничего не делает и не падает
	s.Send(b.ID, push.Message{Title: "x", Body: "y"})
}

func TestRegisterRejectsGuestsAndEmpty(t *testing.T) {
	d := testsvc.New(t)
	s, _ := push.NewService(testenv.DB(t), d.Users, "", testenv.Log())
	if _, err := s.Register(testenv.Guest(t), "tok-guest", "android"); err == nil {
		t.Fatal("гость не должен регистрировать токен")
	}
	if _, err := s.Register(testenv.Ctx(t, testenv.NewUser(t)), "  ", "android"); err == nil {
		t.Fatal("пустой токен должен отклоняться")
	}
}

func TestKeepsOnlyRecentDevices(t *testing.T) {
	d := testsvc.New(t)
	s, _ := push.NewService(testenv.DB(t), d.Users, "", testenv.Log())
	u := testenv.NewUser(t)
	ctx := testenv.Ctx(t, u)
	for i := 0; i < 12; i++ {
		if _, err := s.Register(ctx, "dev-"+string(rune('a'+i)), "android"); err != nil {
			t.Fatal(err)
		}
	}
	if got := tokens(t, u.ID); len(got) != 10 {
		t.Fatalf("ждали 10 устройств, есть %d", len(got))
	}
}

func TestBadCredentialsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fcm.json")
	_ = os.WriteFile(path, []byte(`{"project_id":"p"}`), 0o600)
	if _, err := push.NewService(nil, nil, path, testenv.Log()); err == nil {
		t.Fatal("неполный файл Firebase должен давать ошибку при запуске")
	}
	if _, err := push.NewService(nil, nil, filepath.Join(t.TempDir(), "нет.json"), testenv.Log()); err == nil {
		t.Fatal("отсутствующий файл должен давать ошибку")
	}
}
