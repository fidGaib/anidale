package user

import (
	"testing"

	"anidale/internal/testenv"
)

// Аккаунт из соцсети без пароля: первый пароль задаётся без текущего, удаление — словом «удалить».
func TestAccountWithoutPassword(t *testing.T) {
	s, _ := newService(t)
	id, email := registered(t, s)
	pc := signIn(t, s, email, uaChrome, "93.184.216.34")
	if _, err := testenv.DB(t).Exec(t.Context(), `UPDATE "User" SET pass = '' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}

	if _, err := s.DeleteAccount(at(t, pc), ""); message(err) != "Введите слово «удалить»" {
		t.Errorf("удаление без подтверждения: %v", err)
	}
	ctx, _ := device(t, uaChrome, "93.184.216.34", pc)
	if ok, err := s.ChangePassword(ctx, "", strongPass+"x", strongPass+"x"); !ok || err != nil {
		t.Fatalf("первый пароль: %v", err)
	}
	// Теперь пароль есть — без текущего не сменить, удаление требует пароль
	ctx2, _ := testenv.Request(t, nil)
	auth, err := s.Login(ctx2, email, strongPass+"x")
	if err != nil {
		t.Fatalf("вход с новым паролем: %v", err)
	}
	_ = auth
	if _, err := s.ChangePassword(ctx, "", strongPass, strongPass); err == nil {
		t.Error("пароль сменён без текущего")
	}

	// Ещё один аккаунт без пароля удаляется словом
	id2, email2 := registered(t, s)
	pc2 := signIn(t, s, email2, uaChrome, "93.184.216.34")
	if _, err := testenv.DB(t).Exec(t.Context(), `UPDATE "User" SET pass = '' WHERE id = $1`, id2); err != nil {
		t.Fatal(err)
	}
	dctx, _ := device(t, uaChrome, "93.184.216.34", pc2)
	if _, err := s.DeleteAccount(dctx, " Удалить "); err != nil {
		t.Fatalf("удаление словом: %v", err)
	}
}
