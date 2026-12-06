// Package telegram — сообщения администратору через бота (тот же бот, что у уведомлений о сбоях).
package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Notifier — отправка в один чат. Нулевой (nil) — выключен, Send ничего не делает.
type Notifier struct {
	token, chat string
	http        *http.Client
	baseURL     string
}

// New — без токена или чата возвращает nil.
func New(token, chat string) *Notifier {
	if token == "" || chat == "" {
		return nil
	}
	return &Notifier{token: token, chat: chat, http: &http.Client{Timeout: 15 * time.Second}, baseURL: "https://api.telegram.org"}
}

// Send — текст в чат администратора (без разметки, ссылки кликабельны).
func (n *Notifier) Send(ctx context.Context, text string) error {
	if n == nil {
		return nil
	}
	form := url.Values{"chat_id": {n.chat}, "text": {text}, "disable_web_page_preview": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.baseURL+"/bot"+n.token+"/sendMessage",
		strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("telegram: неверный адрес")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := n.http.Do(req)
	if err != nil {
		// В ошибке клиента есть адрес с токеном — не пишем его в журнал
		return errors.New("telegram: запрос не прошёл")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram: HTTP %d", resp.StatusCode)
	}
	return nil
}

// NewForTest — отправка на тестовый сервер.
func NewForTest(token, chat, baseURL string, c *http.Client) *Notifier {
	return &Notifier{token: token, chat: chat, http: c, baseURL: baseURL}
}
