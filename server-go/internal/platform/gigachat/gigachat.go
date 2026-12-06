// Package gigachat — клиент GigaChat API (Сбер): чат и эмбеддинги.
//
// Доступ: ключ авторизации (Basic) меняется на токен доступа OAuth на 30 минут; токен кэшируется
// и обновляется заранее. Серверы GigaChat подписаны корневым сертификатом НУЦ Минцифры, которого
// нет в системных хранилищах: он подгружается только для этого клиента из файла (CAFile).
package gigachat

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Config — ключ авторизации из личного кабинета developers.sber.ru и область доступа.
type Config struct {
	AuthKey string
	// Scope — GIGACHAT_API_PERS (физлица), GIGACHAT_API_B2B или GIGACHAT_API_CORP.
	Scope string
	// CAFile — корневой сертификат НУЦ Минцифры (PEM); пусто — только системные.
	CAFile string
	// Model — модель чата; пусто — GigaChat (Lite, самая дешёвая).
	Model string
}

const (
	defaultOAuthURL = "https://ngw.devices.sberbank.ru:9443/api/v2/oauth"
	defaultAPIURL   = "https://gigachat.devices.sberbank.ru/api/v1"
)

// Client — потокобезопасный клиент. Нулевой (nil) клиент — GigaChat выключен.
type Client struct {
	cfg      Config
	http     *http.Client
	oauthURL string
	apiURL   string

	mu      sync.Mutex
	token   string
	expires time.Time
}

// New — клиент по настройкам; без ключа — nil (функции с ИИ выключены).
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.AuthKey) == "" {
		return nil, nil
	}
	if cfg.Scope == "" {
		cfg.Scope = "GIGACHAT_API_PERS"
	}
	if cfg.Model == "" {
		cfg.Model = "GigaChat"
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("gigachat: сертификат: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("gigachat: в файле сертификата нет PEM")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &Client{
		cfg:      cfg,
		http:     &http.Client{Transport: transport, Timeout: 60 * time.Second},
		oauthURL: defaultOAuthURL,
		apiURL:   defaultAPIURL,
	}, nil
}

// NewForTest — клиент с другими адресами (тестовый сервер).
func NewForTest(cfg Config, httpClient *http.Client, oauthURL, apiURL string) *Client {
	if cfg.Scope == "" {
		cfg.Scope = "GIGACHAT_API_PERS"
	}
	if cfg.Model == "" {
		cfg.Model = "GigaChat"
	}
	return &Client{cfg: cfg, http: httpClient, oauthURL: oauthURL, apiURL: apiURL}
}

// Enabled — ключ задан.
func (c *Client) Enabled() bool { return c != nil }

// accessToken — действующий токен; обновляется за минуту до истечения.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Until(c.expires) > time.Minute {
		return c.token, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.oauthURL,
		strings.NewReader(url.Values{"scope": {c.cfg.Scope}}.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Basic "+strings.TrimSpace(c.cfg.AuthKey))
	req.Header.Set("RqUID", uuid.NewString())
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresAt   int64  `json:"expires_at"` // миллисекунды
	}
	if err := c.do(req, &out); err != nil {
		return "", fmt.Errorf("gigachat oauth: %w", err)
	}
	if out.AccessToken == "" {
		return "", errors.New("gigachat oauth: пустой токен")
	}
	c.token = out.AccessToken
	c.expires = time.UnixMilli(out.ExpiresAt)
	if out.ExpiresAt == 0 {
		c.expires = time.Now().Add(25 * time.Minute)
	}
	return c.token, nil
}

// APIError — ответ GigaChat с ошибкой.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(body[:min(len(body), 300)]))}
	}
	return json.Unmarshal(body, out)
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	err = c.do(req, out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized {
		// Токен отозван раньше срока — в следующий раз получим новый
		c.mu.Lock()
		c.token = ""
		c.mu.Unlock()
	}
	return err
}

// Message — сообщение диалога: role system, user или assistant.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Reply — ответ модели. FinishReason "blacklist" — сработал встроенный фильтр GigaChat.
type Reply struct {
	Content      string
	FinishReason string
}

// Chat — ответ модели на диалог. temperature 0 — самый предсказуемый ответ.
func (c *Client) Chat(ctx context.Context, messages []Message, maxTokens int) (Reply, error) {
	in := map[string]any{"model": c.cfg.Model, "messages": messages, "temperature": 0.01, "max_tokens": maxTokens}
	var out struct {
		Choices []struct {
			Message      Message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := c.post(ctx, "/chat/completions", in, &out); err != nil {
		return Reply{}, fmt.Errorf("gigachat chat: %w", err)
	}
	if len(out.Choices) == 0 {
		return Reply{}, errors.New("gigachat chat: пустой ответ")
	}
	return Reply{Content: out.Choices[0].Message.Content, FinishReason: out.Choices[0].FinishReason}, nil
}

// Embed — векторы текстов (модель Embeddings, 1024 числа) в том же порядке.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	in := map[string]any{"model": "Embeddings", "input": texts}
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
	}
	if err := c.post(ctx, "/embeddings", in, &out); err != nil {
		return nil, fmt.Errorf("gigachat embeddings: %w", err)
	}
	res := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index >= 0 && d.Index < len(res) {
			res[d.Index] = d.Embedding
		}
	}
	for i := range res {
		if res[i] == nil {
			return nil, fmt.Errorf("gigachat embeddings: нет вектора для %d", i)
		}
	}
	return res, nil
}
