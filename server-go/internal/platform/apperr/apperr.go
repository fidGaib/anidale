// Package apperr — ошибки, которые можно показать человеку.
//
// Сервисы возвращают apperr.New("Пароли не совпадают"): текст уходит клиенту как есть.
// Любая другая ошибка — внутренняя: клиент видит общее сообщение, подробности уходят в лог.
package apperr

import (
	"errors"
	"fmt"
)

type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

func New(message string) error { return &Error{Message: message} }

// Newf — то же с подстановкой значений.
func Newf(format string, args ...any) error { return &Error{Message: fmt.Sprintf(format, args...)} }

// Public — текст ошибки для человека, если это ошибка apperr.
func Public(err error) (string, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Message, true
	}
	return "", false
}

// Unauthorized — общий ответ, когда сессии нет или она недействительна (как у Node-сервера).
var Unauthorized = New("Вы не авторизованы")
