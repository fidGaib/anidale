package user

import (
	"errors"
	"strings"
	"testing"

	"anidale/internal/platform/apperr"
	"anidale/internal/testenv"
)

func TestBanUser(t *testing.T) {
	s, _ := newService(t)
	allowDomain("anidale-test.ru")
	email := uniqueEmail(t)
	regCtx, rec := testenv.Request(t, nil)
	auth, err := s.Register(regCtx, email, strongPass, strongPass, true)
	if err != nil {
		t.Fatal(err)
	}
	admin := testenv.Ctx(t, testenv.NewUser(t, testenv.Admin()))

	// Не администратор блокировать не может; администратора заблокировать нельзя
	if _, err := s.BanUser(testenv.Ctx(t, testenv.NewUser(t)), auth.ID, 1, "спам"); message(err) != "Нет доступа" {
		t.Errorf("бан от обычного пользователя: %v", err)
	}
	if _, err := s.BanUser(admin, testenv.NewUser(t, testenv.Admin()).ID, 1, ""); err == nil {
		t.Error("заблокирован администратор")
	}

	sessCtx, _ := withSession(t, rec)
	if ok, err := s.BanUser(admin, auth.ID, 7, "спам"); !ok || err != nil {
		t.Fatalf("бан: %v", err)
	}
	// Сеанс закрыт, войти нельзя — с причиной и сроком
	if _, err := s.Current(sessCtx); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("сеанс жив после бана: %v", err)
	}
	if _, err := s.Login(testenv.Guest(t), email, strongPass); !strings.Contains(message(err), "заблокирован до") ||
		!strings.Contains(message(err), "спам") {
		t.Errorf("вход заблокированного: %v", err)
	}
	list, err := s.BannedUsers(admin)
	if err != nil || !containsBanned(list, auth.ID) {
		t.Errorf("список блокировок: %+v, %v", list, err)
	}

	if ok, err := s.UnbanUser(admin, auth.ID); !ok || err != nil {
		t.Fatalf("разбан: %v", err)
	}
	if _, err := s.Login(testenv.Guest(t), email, strongPass); err != nil {
		t.Errorf("вход после разбана: %v", err)
	}
}

func containsBanned(list []BannedUser, id int) bool {
	for _, b := range list {
		if b.ID == id {
			return true
		}
	}
	return false
}
