package httpx

import (
	"net/http/httptest"
	"testing"
)

func TestIPIgnoresSpoofedForwardedFor(t *testing.T) {
	cases := []struct {
		name       string
		trustProxy bool
		realIP     string
		forwarded  string
		want       string
	}{
		{"без прокси заголовки не читаются", false, "6.6.6.6", "6.6.6.6", "10.0.0.1"},
		{"за nginx — X-Real-IP", true, "203.0.113.7", "6.6.6.6, 203.0.113.7", "203.0.113.7"},
		// Клиент сам прислал X-Forwarded-For, nginx дописал настоящий адрес в конец
		{"подделанный первый адрес не берётся", true, "", "6.6.6.6, 203.0.113.7", "203.0.113.7"},
		{"только адрес соединения", true, "", "", "10.0.0.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/graphql", nil)
		r.RemoteAddr = "10.0.0.1:5555"
		if c.realIP != "" {
			r.Header.Set("X-Real-IP", c.realIP)
		}
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		q := &Request{r: r, trustProxy: c.trustProxy}
		if got := q.IP(); got != c.want {
			t.Errorf("%s: IP() = %q, хотели %q", c.name, got, c.want)
		}
	}
}
