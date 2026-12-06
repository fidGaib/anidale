package user

import (
	"testing"

	"anidale/internal/testenv"
)

// Аккаунт из соцсети без пароля: удалить нельзя, пока не задан пароль; первый пароль задаётся без текущего.
func TestAccountWithoutPassword(t *testing.T) {
	s, _ := newService(t)
	id, email := registered(t, s)
	pc := signIn(t, s, email, uaChrome, "93.184.216.34")
	if _, err := testenv.DB(t).Exec(t.Context(), `UPDATE "User" SET pass = '' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}

	if _, err := s.DeleteAccount(at(t, pc), "удалить"); message(err) != "Сначала задайте пароль в настройках безопасности" {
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
}
