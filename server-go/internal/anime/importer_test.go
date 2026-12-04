package anime

import "testing"

func TestCleanDescription(t *testing.T) {
	in := `<p>Привет<br>мир</p> [character=1]Имя[/character] &amp; [spoiler]тайна[/spoiler]`
	want := "Привет\nмир Имя & тайна"
	if got := cleanDescription(in); got != want {
		t.Fatalf("cleanDescription() = %q, want %q", got, want)
	}
}

func TestTranslateGenres(t *testing.T) {
	got := translateGenres([]string{"Sci-Fi", "Unknown"})
	if len(got) != 2 || got[0] != "Фантастика" || got[1] != "Unknown" {
		t.Fatalf("translateGenres() = %v", got)
	}
}

func TestRoundScore(t *testing.T) {
	cases := map[float64]float64{8.126: 8.13, 10: 10, 11: 0, -1: 0}
	for in, want := range cases {
		if got := roundScore(in); got != want {
			t.Fatalf("roundScore(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestExternalKey(t *testing.T) {
	if got := externalKey(anilistMedia{ID: 1, IDMal: 2}); got != "mal:2" {
		t.Fatalf("с MAL id ключ = %q", got)
	}
	if got := externalKey(anilistMedia{ID: 1}); got != "anilist:1" {
		t.Fatalf("без MAL id ключ = %q", got)
	}
}

func TestAbsoluteURL(t *testing.T) {
	if got := absoluteURL(shikimoriSite, "/system/animes/original/1.jpg"); got != "https://shikimori.one/system/animes/original/1.jpg" {
		t.Fatalf("relative URL = %q", got)
	}
	if got := absoluteURL(shikimoriSite, "https://cdn.example/1.jpg"); got != "https://cdn.example/1.jpg" {
		t.Fatalf("absolute URL = %q", got)
	}
}
