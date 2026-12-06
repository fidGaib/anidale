package user

import (
	"strings"
	"testing"
	"time"

	"anidale/internal/platform/seal"
	"anidale/internal/testenv"
)

func TestTotpCodeRFC6238(t *testing.T) {
	// Вектор из RFC 6238 (SHA-1, 59 с) — последние 6 цифр 94287082
	if got := totpCode([]byte("12345678901234567890"), 59/totpStep); got != "287082" {
		t.Errorf("код %s", got)
	}
}

func TestTotpLogin(t *testing.T) {
	s, box := newService(t)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	s.SetSealer(keys)
	allowDomain("anidale-test.ru")
	email := uniqueEmail(t)
	regCtx, rec := testenv.Request(t, nil)
	if _, err := s.Register(regCtx, email, strongPass, strongPass, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyEmail(testenv.Guest(t), box.last(t)); err != nil {
		t.Fatal(err)
	}
	me, _ := withSession(t, rec)

	setup, err := s.StartTotp(me)
	if err != nil || !strings.HasPrefix(setup.URI, "otpauth://totp/AniDale") {
		t.Fatalf("setup: %+v, %v", setup, err)
	}
	secret, _ := b32.DecodeString(setup.Secret)
	if _, err := s.EnableTotp(me, "000000"); err == nil && totpCode(secret, time.Now().Unix()/totpStep) != "000000" {
		t.Error("неверный код включил 2FA")
	}
	codes, err := s.EnableTotp(me, totpCode(secret, time.Now().Unix()/totpStep))
	if err != nil || len(codes) != recoveryCount {
		t.Fatalf("включение: %v, %v", codes, err)
	}
	if on, left, err := s.TotpStatus(me); !on || left != recoveryCount || err != nil {
		t.Errorf("статус: %v %d %v", on, left, err)
	}

	// Пароль верный — сеанса нет, только билет
	loginCtx, loginRec := testenv.Request(t, nil)
	auth, err := s.Login(loginCtx, email, strongPass)
	if err != nil || auth.TotpTicket == "" || auth.AccessToken != "" {
		t.Fatalf("первый шаг: %+v, %v", auth, err)
	}
	if _, ok := cookie(loginRec, cookieRefresh); ok {
		t.Error("кука сеанса до ввода кода")
	}
	if _, err := s.LoginTotp(testenv.Guest(t), auth.TotpTicket+"x", codes[0]); err == nil {
		t.Error("поддельный билет принят")
	}
	// Код текущего шага уже использован при включении
	if _, err := s.LoginTotp(testenv.Guest(t), auth.TotpTicket, totpCode(secret, time.Now().Unix()/totpStep)); err == nil {
		t.Error("код принят повторно")
	}
	// Код восстановления — один раз
	got, err := s.LoginTotp(testenv.Guest(t), auth.TotpTicket, strings.ToUpper(codes[0]))
	if err != nil || got.ID == 0 || got.AccessToken == "" {
		t.Fatalf("вход по коду восстановления: %+v, %v", got, err)
	}
	if _, err := s.LoginTotp(testenv.Guest(t), auth.TotpTicket, codes[0]); err == nil {
		t.Error("код восстановления сработал дважды")
	}
	if _, ok := s.parseTicket(s.ticket(1, time.Now().Add(-ticketTTL-time.Second)), time.Now()); ok {
		t.Error("просроченный билет принят")
	}

	// Выключение: нужен пароль
	if _, err := s.DisableTotp(me, "неверный", codes[1]); err == nil {
		t.Error("выключено без пароля")
	}
	if ok, err := s.DisableTotp(me, strongPass, codes[1]); !ok || err != nil {
		t.Fatalf("выключение: %v", err)
	}
	if auth, err := s.Login(testenv.Guest(t), email, strongPass); err != nil || auth.TotpTicket != "" || auth.AccessToken == "" {
		t.Errorf("вход после выключения: %+v, %v", auth, err)
	}
}
