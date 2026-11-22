package graph

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithLimits(t *testing.T) {
	var read int64
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		read = n
		if err != nil {
			http.Error(w, "too big", http.StatusRequestEntityTooLarge)
		}
	})
	var charged int64
	h := WithLimits(next, func(_ *http.Request, bytes int64) error {
		charged = bytes
		if bytes > 100 {
			return errors.New("Превышен суточный объём загрузок")
		}
		return nil
	})

	// Обычный запрос проходит
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/graphql", strings.NewReader(`{"query":"{a}"}`)))
	if rec.Code != 200 {
		t.Fatalf("обычный запрос: %d", rec.Code)
	}

	// JSON больше предела — отказ по заголовку, тело не читается
	big := httptest.NewRequest("POST", "/graphql", strings.NewReader("x"))
	big.ContentLength = maxJSONBody + 1
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, big)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("большой JSON: %d", rec.Code)
	}

	// Без Content-Length тело обрезается на пределе
	stream := httptest.NewRequest("POST", "/graphql", io.LimitReader(zeros{}, maxJSONBody+10))
	stream.ContentLength = -1
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, stream)
	if read > maxJSONBody || rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("поток без размера: прочитано %d, код %d", read, rec.Code)
	}

	// Загрузка сверх квоты — отказ до чтения тела
	up := httptest.NewRequest("POST", "/graphql", strings.NewReader(strings.Repeat("y", 200)))
	up.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	read = -1
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, up)
	if rec.Code != http.StatusTooManyRequests || charged != 200 || read != -1 {
		t.Errorf("квота: код %d, списано %d, прочитано %d", rec.Code, charged, read)
	}
	if !strings.Contains(rec.Body.String(), "суточный объём") {
		t.Errorf("текст ошибки: %s", rec.Body.String())
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '0'
	}
	return len(p), nil
}
