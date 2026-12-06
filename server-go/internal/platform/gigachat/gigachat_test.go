package gigachat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestChatAndEmbed(t *testing.T) {
	var tokens atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic key" || r.Header.Get("RqUID") == "" || r.FormValue("scope") != "GIGACHAT_API_PERS" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		tokens.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_at": time.Now().Add(30 * time.Minute).UnixMilli()})
	})
	mux.HandleFunc("POST /api/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		var in struct {
			Model    string    `json:"model"`
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"role": "assistant", "content": in.Model + ":" + in.Messages[len(in.Messages)-1].Content}, "finish_reason": "stop"}}})
	})
	mux.HandleFunc("POST /api/embeddings", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{
			map[string]any{"index": 1, "embedding": []float32{2}}, map[string]any{"index": 0, "embedding": []float32{1}}}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewForTest(Config{AuthKey: "key"}, srv.Client(), srv.URL+"/oauth", srv.URL+"/api")
	ctx := context.Background()
	for range 2 {
		r, err := c.Chat(ctx, []Message{{Role: "user", Content: "привет"}}, 10)
		if err != nil || r.Content != "GigaChat:привет" || r.FinishReason != "stop" {
			t.Fatalf("chat: %+v, %v", r, err)
		}
	}
	if tokens.Load() != 1 {
		t.Errorf("токен запрошен %d раз, ждали 1 (кэш)", tokens.Load())
	}
	v, err := c.Embed(ctx, []string{"a", "b"})
	if err != nil || v[0][0] != 1 || v[1][0] != 2 {
		t.Errorf("embed: %v, %v", v, err)
	}
}

func TestDisabledWithoutKey(t *testing.T) {
	c, err := New(Config{})
	if err != nil || c.Enabled() {
		t.Errorf("без ключа клиент должен быть выключен: %v", err)
	}
}
