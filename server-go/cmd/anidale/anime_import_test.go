package main

import "testing"

func TestParseImportSeason(t *testing.T) {
	cases := []struct {
		in     string
		year   int
		season string
	}{
		{"2026-fall", 2026, "Осень"},
		{"2026_spring", 2026, "Весна"},
		{"2026-осень", 2026, "Осень"},
		{"2025-зима", 2025, "Зима"},
	}
	for _, c := range cases {
		year, season, err := parseImportSeason(c.in)
		if err != nil || year != c.year || season != c.season {
			t.Fatalf("parseImportSeason(%q) = %d, %q, %v", c.in, year, season, err)
		}
	}
	for _, bad := range []string{"2026", "2026-summer-extra", "1800-fall", "2026-unknown"} {
		if _, _, err := parseImportSeason(bad); err == nil {
			t.Fatalf("parseImportSeason(%q) should fail", bad)
		}
	}
}
