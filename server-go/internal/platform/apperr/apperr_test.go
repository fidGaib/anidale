package apperr

import (
	"errors"
	"fmt"
	"testing"
)

// Наружу уходит только текст ошибок apperr, даже обёрнутых; внутренние ошибки скрыты.
func TestPublic(t *testing.T) {
	if msg, ok := Public(fmt.Errorf("резолвер: %w", New("Пост не найден"))); !ok || msg != "Пост не найден" {
		t.Errorf("обёрнутая: %q %v", msg, ok)
	}
	if msg, ok := Public(Newf("Не больше %d", 5)); !ok || msg != "Не больше 5" {
		t.Errorf("Newf: %q %v", msg, ok)
	}
	if msg, ok := Public(errors.New("pq: password authentication failed")); ok || msg != "" {
		t.Errorf("внутренняя ошибка ушла наружу: %q", msg)
	}
	if _, ok := Public(nil); ok {
		t.Error("nil — публичная ошибка")
	}
	if !errors.Is(fmt.Errorf("x: %w", Unauthorized), Unauthorized) {
		t.Error("Unauthorized не распознаётся через errors.Is")
	}
}
