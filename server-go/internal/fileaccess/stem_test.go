package fileaccess

import "testing"

// Варианты и оригинал без сжатия проверяются по той же записи, что и сама картинка.
func TestStem(t *testing.T) {
	for in, want := range map[string]string{
		"posts/ab/abc.webp":             "posts/ab/abc",
		"posts/ab/abc-480.avif":         "posts/ab/abc",
		"posts/ab/abc-960.webp":         "posts/ab/abc",
		"posts/ab/abc-orig.png":         "posts/ab/abc",
		"messages/images/ab/c-orig.jpg": "messages/images/ab/c",
		"messages/files/abc":            "messages/files/abc",
	} {
		if got := stem(in); got != want {
			t.Errorf("stem(%q) = %q, want %q", in, got, want)
		}
	}
}
