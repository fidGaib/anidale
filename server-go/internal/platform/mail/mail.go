// Package mail отправляет письма по SMTP. Без SMTP_HOST письмо не уходит,
// а ссылка печатается в лог — так удобно разрабатывать.
package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"html"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"anidale/internal/config"
)

type Mailer struct {
	cfg       config.SMTP
	clientURL string
	log       *slog.Logger
}

func New(cfg config.SMTP, clientURL string, log *slog.Logger) *Mailer {
	return &Mailer{cfg: cfg, clientURL: clientURL, log: log}
}

// SendVerification — письмо «подтвердите почту», ссылка живёт сутки.
func (m *Mailer) SendVerification(ctx context.Context, to, login, token string) error {
	link := m.clientURL + "/verify-email?token=" + url.QueryEscape(token)
	return m.send(ctx, to, "Подтвердите адрес почты на AniDale", layout(
		"Привет, "+login+"!",
		"Подтвердите адрес почты, чтобы публиковать записи, комментарии и сообщения. Ссылка действует 24 часа.",
		link, "Подтвердить почту",
	), link)
}

// SendPasswordReset — письмо со ссылкой на новый пароль, ссылка живёт час.
func (m *Mailer) SendPasswordReset(ctx context.Context, to, login, token string) error {
	link := m.clientURL + "/reset-password?token=" + url.QueryEscape(token)
	return m.send(ctx, to, "Сброс пароля на AniDale", layout(
		"Сброс пароля",
		"Вы запросили новый пароль для аккаунта "+login+". Ссылка действует 1 час и сработает только один раз.",
		link, "Задать новый пароль",
	), link)
}

func layout(title, text, link, button string) string {
	e := html.EscapeString
	return `<div style="font-family:Arial,sans-serif;max-width:520px;margin:0 auto;padding:24px;color:#222">
  <h2 style="margin:0 0 16px">` + e(title) + `</h2>
  <p style="line-height:1.5">` + e(text) + `</p>
  <p style="margin:24px 0"><a href="` + e(link) + `" style="display:inline-block;padding:12px 20px;border-radius:8px;background:#2f6fed;color:#fff;text-decoration:none">` + e(button) + `</a></p>
  <p style="font-size:13px;color:#666;line-height:1.5">Если кнопка не открывается, скопируйте ссылку в браузер:<br>` + e(link) + `</p>
  <p style="font-size:13px;color:#666">Если вы не запрашивали это письмо, просто проигнорируйте его.</p>
</div>`
}

func (m *Mailer) send(ctx context.Context, to, subject, body, link string) error {
	// Служебный адрес аккаунта из соцсети без почты: писать некуда
	if strings.HasSuffix(strings.ToLower(to), ".invalid") {
		return nil
	}
	if m.cfg.Host == "" {
		m.log.Info("SMTP не настроен, письмо не отправлено", "to", to, "subject", subject, "link", link)
		return nil
	}
	from := m.cfg.From
	if from == "" {
		from = m.cfg.User
	}
	if from == "" {
		from = "AniDale <no-reply@localhost>"
	}
	fromAddr := from
	if i := strings.LastIndex(from, "<"); i >= 0 {
		fromAddr = strings.Trim(from[i:], "<> ")
	}

	boundary := fmt.Sprintf("anidale-%d", time.Now().UnixNano())
	domain := "localhost"
	if i := strings.LastIndex(fromAddr, "@"); i >= 0 {
		domain = fromAddr[i+1:]
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	var msg strings.Builder
	msg.WriteString("From: " + from + "\r\n")
	msg.WriteString("To: " + to + "\r\n")
	msg.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	// Обычные заголовки письма: без даты и Message-ID почтовики считают письмо похожим на массовое.
	// Auto-Submitted — письмо служебное (подтверждение, сброс пароля), а не рассылка; автоответчики на него молчат.
	msg.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	msg.WriteString("Message-ID: <" + hex.EncodeToString(id[:]) + "@" + domain + ">\r\n")
	msg.WriteString("Auto-Submitted: auto-generated\r\n")
	msg.WriteString("X-Auto-Response-Suppress: All\r\n")
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: multipart/alternative; boundary=" + boundary + "\r\n\r\n")
	// Текст в UTF-8 кодируется quoted-printable: письмо остаётся 7-битным, как требует SMTP без расширений
	part := func(contentType, text string) {
		msg.WriteString("--" + boundary + "\r\nContent-Type: " + contentType + "; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
		w := quotedprintable.NewWriter(&msg)
		_, _ = w.Write([]byte(text))
		_ = w.Close()
		msg.WriteString("\r\n")
	}
	part("text/plain", subject+"\r\n\r\n"+link)
	part("text/html", body)
	msg.WriteString("--" + boundary + "--\r\n")

	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if m.cfg.Secure {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: m.cfg.Host})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("SMTP: %w", err)
	}
	client, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("SMTP: %w", err)
	}
	defer client.Close()
	if !m.cfg.Secure {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: m.cfg.Host}); err != nil {
				return fmt.Errorf("SMTP STARTTLS: %w", err)
			}
		}
	}
	if m.cfg.User != "" && m.cfg.Pass != "" {
		if err := client.Auth(smtp.PlainAuth("", m.cfg.User, m.cfg.Pass, m.cfg.Host)); err != nil {
			return fmt.Errorf("SMTP вход: %w", err)
		}
	}
	if err := client.Mail(fromAddr); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg.String())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}
