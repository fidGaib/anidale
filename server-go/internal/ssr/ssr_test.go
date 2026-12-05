package ssr

import (
	"strings"
	"testing"
	"time"

	"anidale/internal/anime"
)

const page = `<!doctype html><html><head><meta charset="UTF-8" /><title>AniDale - Субд об аниме!</title></head>` +
	`<body><div id="root"></div><script type="module" src="/assets/index.js"></script></body></html>`

func TestInjectAndEscape(t *testing.T) {
	h := &Handler{site: "https://anidale.test"}
	head, title := h.meta(og{Type: "article", Title: `Кирито "<b>"`, Description: "строка\n<script>x</script>\" onload=",
		URL: "/feed?post=5", Image: "/storage/posts/aa/b-960.webp", BigImage: true,
		Published: time.Date(2026, 11, 22, 7, 0, 0, 0, time.UTC)})
	out := string(inject([]byte(page), head, title, `<article data-ssr="post">x</article>`))

	if strings.Count(out, "<title>") != 1 || strings.Contains(out, "Субд об аниме") {
		t.Fatalf("заголовок должен замениться, а не добавиться: %s", out)
	}
	if strings.Contains(out, "<script>x") || strings.Contains(out, `"<b>"`) {
		t.Fatalf("текст пользователя не экранирован: %s", out)
	}
	for _, want := range []string{
		`<meta property="og:image" content="https://anidale.test/storage/posts/aa/b-960.webp" />`,
		`<meta property="og:url" content="https://anidale.test/feed?post=5" />`,
		`<meta name="twitter:card" content="summary_large_image" />`,
		`<div id="root"><article data-ssr="post">x</article></div>`,
		`<script type="module" src="/assets/index.js"></script>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("нет %q в %s", want, out)
		}
	}
	if i, j := strings.Index(out, "og:title"), strings.Index(out, "</head>"); i < 0 || i > j {
		t.Error("мета-теги должны быть в <head>")
	}
}

func TestReleaseCard(t *testing.T) {
	h := &Handler{}
	c := h.releaseCard(&anime.Release{ID: 4, Title: "Релиз", Year: 2026, Season: "Осень", Type: "ТВ", Status: "ongoing",
		Genres:   []anime.Genre{{Name: "Экшен"}},
		Episodes: []anime.Episode{{Number: 1, Duration: "23:42"}, {Number: 2}}})
	if got := strings.Join(c.Facts, ","); got != "2026,Осень,ТВ,Онгоинг" {
		t.Errorf("факты = %q", got)
	}
	// Просмотр на сайте выключен (по умолчанию) — серии ведут на релиз
	if len(c.Episodes) != 2 || c.Episodes[1].Url != "/anime/4" {
		t.Errorf("серии без просмотра = %+v", c.Episodes)
	}
	watching := &anime.Service{}
	watching.SetPlayback(true)
	h.anime = watching
	c = h.releaseCard(&anime.Release{ID: 4, Episodes: []anime.Episode{{Number: 1}, {Number: 2}}})
	if len(c.Episodes) != 2 || c.Episodes[1].Url != "/watch/4?episode=2" {
		t.Errorf("серии с просмотром = %+v", c.Episodes)
	}
	if c.ReleaseUrl != "/anime/4" {
		t.Errorf("ссылка на релиз = %q", c.ReleaseUrl)
	}
}

func TestImageURLExternal(t *testing.T) {
	h := &Handler{}
	external := "https://s4.anilist.co/file/anime/cover/1.png"
	if got := h.imageURL(external, 480); got != external {
		t.Errorf("внешняя ссылка = %q, want %q", got, external)
	}
}

func TestCut(t *testing.T) {
	if got := cut("коротко", 10); got != "коротко" {
		t.Errorf("cut = %q", got)
	}
	if got := cut("очень длинная строка", 6); got != "очень…" {
		t.Errorf("cut = %q", got)
	}
}

func TestInjectReplacesDefaultMeta(t *testing.T) {
	h := &Handler{site: "https://anidale.test"}
	withDefaults := strings.Replace(page, "</head>",
		`<!-- meta --><meta property="og:title" content="AniDale — общий" /><!-- /meta --></head>`, 1)
	head, title := h.meta(og{Type: "profile", Title: "kirito", URL: "/profile/7", NoIndex: true})
	out := string(inject([]byte(withDefaults), head, title, ""))

	if strings.Contains(out, "общий") || strings.Count(out, `property="og:title"`) != 1 {
		t.Fatalf("общие мета-теги должны замениться тегами страницы: %s", out)
	}
	for _, want := range []string{
		`<meta property="og:title" content="kirito — AniDale" />`,
		// своей картинки нет — общая картинка сайта, крупно
		`<meta property="og:image" content="https://anidale.test/og-image.png" />`,
		`<meta name="twitter:card" content="summary_large_image" />`,
		`<meta name="robots" content="noindex" />`,
		`<meta property="og:locale" content="ru_RU" />`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("нет %q в %s", want, out)
		}
	}
}

func TestSmallImageCard(t *testing.T) {
	h := &Handler{site: "https://anidale.test"}
	head, _ := h.meta(og{Type: "profile", Title: "kirito", URL: "/profile/7", Image: "/storage/avatars/a-480.webp"})
	if !strings.Contains(head, `content="summary"`) || strings.Contains(head, "noindex") {
		t.Fatalf("аватар — маленькая карточка, страница индексируется: %s", head)
	}
}

func TestAvatarURLSiteFile(t *testing.T) {
	h := &Handler{site: "https://anidale.test"}
	if got := h.avatarURL("/avatars/default-2.svg"); got != "/avatars/default-2.svg" {
		t.Fatalf("аватар по умолчанию — файл сайта, а не хранилища: %s", got)
	}
}

func TestJSONLDEscaped(t *testing.T) {
	h := &Handler{site: "https://anidale.test"}
	head, _ := h.meta(og{Type: "article", Title: "x", URL: "/article/1",
		LD: map[string]any{"@type": "Article", "headline": `</script><script>alert(1)</script>`}})
	if strings.Contains(head, "<script>alert") || !strings.Contains(head, `"@context":"https://schema.org"`) {
		t.Fatalf("JSON-LD должен быть экранирован и с @context: %s", head)
	}
	if strings.Count(head, "</script>") != 1 {
		t.Fatalf("текст не должен закрывать тег: %s", head)
	}
}
