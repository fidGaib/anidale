// Package ssr — серверная отрисовка отдельных страниц («острова» на Rust).
//
// Для поста (/feed?post=<id>), релиза (/anime/<id>), серии (/watch/<id>?episode=N) и статьи (/article/<id>)
// сервер берёт данные с проверкой прав (гостю — только открытое), сервис render (Rust, Dioxus) отрисовывает
// их в HTML, и он вставляется в index.html клиента: в <div id="root">, плюс заголовок и мета-теги Open Graph
// для превью в Telegram и VK. Гидрации нет — React при запуске заменяет содержимое #root своим интерфейсом.
// Если render, данные или сборка клиента недоступны, отдаётся обычный index.html: страница работает, как без SSR.
package ssr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"anidale/internal/anime"
	"anidale/internal/article"
	"anidale/internal/community"
	"anidale/internal/fileaccess"
	"anidale/internal/platform/renderpb"
	"anidale/internal/platform/storage"
	"anidale/internal/post"
	"anidale/internal/privacy"
	"anidale/internal/user"
)

// renderTimeout — сколько ждать render: страница не должна тормозить из-за необязательного блока.
const renderTimeout = 300 * time.Millisecond

type Handler struct {
	api      renderpb.RenderClient
	posts    *post.Service
	anime    *anime.Service
	articles *article.Service
	// users, privacy, communities — для мета-тегов профиля и сообщества (nil — страницы без них)
	users       *user.Service
	privacy     *privacy.Service
	communities *community.Service
	files       *storage.Root
	dist        string // каталог сборки клиента (index.html)
	site        string // адрес сайта для og:url и og:image
	log         *slog.Logger

	mu      sync.Mutex
	page    []byte
	pageMod time.Time
}

// Sources — откуда брать данные страниц.
type Sources struct {
	Posts       *post.Service
	Anime       *anime.Service
	Articles    *article.Service
	Files       *storage.Root
	Users       *user.Service
	Privacy     *privacy.Service
	Communities *community.Service
}

// New — соединение с render ленивое: сервис может стартовать позже или не работать вовсе.
func New(addr string, src Sources, dist, site string, log *slog.Logger) (*Handler, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Handler{api: renderpb.NewRenderClient(conn), posts: src.Posts, anime: src.Anime, articles: src.Articles,
		users: src.Users, privacy: src.Privacy, communities: src.Communities,
		files: src.Files, dist: dist, site: strings.TrimRight(site, "/"), log: log}, nil
}

// Routes — страницы с серверной отрисовкой (шаблоны http.ServeMux).
func (h *Handler) Routes() map[string]http.Handler {
	return map[string]http.Handler{
		"GET /feed":         h.serve("пост", h.feedPage),
		"GET /anime/{id}":   h.serve("релиз", h.releasePage),
		"GET /watch/{id}":   h.serve("серия", h.watchPage),
		"GET /article/{id}": h.serve("статья", h.articlePage),
		// Только мета-теги: превью ссылок и поисковики
		"GET /profile/{id}":   h.serve("профиль", h.profilePage),
		"GET /community/{id}": h.serve("сообщество", h.communityPage),
		"GET /tag/{tag}":      h.serve("тег", h.tagPage),
		"GET /anime":          h.serve("раздел", h.sectionPage("/anime")),
		"GET /anime/catalog":  h.serve("раздел", h.sectionPage("/anime/catalog")),
		"GET /communities":    h.serve("раздел", h.sectionPage("/communities")),
		"GET /about":          h.serve("раздел", h.sectionPage("/about")),
		"GET /sitemap.xml":    h.Sitemap(),
	}
}

// rendered — готовая к вставке страница: мета-теги для <head>, заголовок (уже экранированный) и HTML для #root.
type rendered struct {
	head, title, html string
}

// build собирает страницу; nil без ошибки — отрисовывать нечего (нет данных, нет прав, неверный адрес).
type build func(r *http.Request, ctx context.Context) (*rendered, error)

// index — index.html сборки клиента; перечитывается, когда файл меняется (новая сборка).
func (h *Handler) index() ([]byte, error) {
	path := filepath.Join(h.dist, "index.html")
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.page == nil || !info.ModTime().Equal(h.pageMod) {
		page, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		h.page, h.pageMod = page, info.ModTime()
	}
	return h.page, nil
}

func (h *Handler) serve(what string, b build) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := h.index()
		if err != nil {
			http.Error(w, "клиент не собран (npm run build)", http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		out, err := b(r, ctx)
		if err != nil {
			h.log.Warn("ssr: страница без серверной отрисовки", "page", what, "path", r.URL.RequestURI(), "err", err)
		}
		if out != nil {
			page = inject(page, out.head, out.title, out.html)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Содержимое зависит от того, кто смотрит (закрытые посты видит не каждый): общим кэшам — нельзя
		w.Header().Set("Cache-Control", "private, no-cache")
		_, _ = w.Write(page)
	})
}

// renderCtx — короткий срок на сам render: данные уже получены, ждать долго нечего.
func renderCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, renderTimeout)
}

// inject вставляет в index.html мета-теги, заголовок и отрисованный фрагмент (в пустой #root).
// Общие мета-теги сайта (блок между <!-- meta --> и <!-- /meta -->) заменяются тегами страницы:
// боты берут первый og:title, и общий заголовок перебил бы свой.
func inject(page []byte, head, title, fragment string) []byte {
	out := titleTag.ReplaceAllLiteral(page, []byte("<title>"+title+"</title>"))
	if defaultMeta.Match(out) {
		out = defaultMeta.ReplaceAllLiteral(out, []byte(head))
	} else {
		out = bytes.Replace(out, []byte("</head>"), []byte(head+"</head>"), 1)
	}
	return bytes.Replace(out, []byte(`<div id="root"></div>`), []byte(`<div id="root">`+fragment+`</div>`), 1)
}

var (
	// titleTag — заголовок страницы в index.html: его заменяет свой (браузеры берут первый <title>).
	titleTag = regexp.MustCompile(`(?s)<title>.*?</title>`)
	// defaultMeta — общие мета-теги сайта в index.html.
	defaultMeta = regexp.MustCompile(`(?s)<!-- meta -->.*?<!-- /meta -->`)
)

// defaultImage — картинка превью, когда у страницы нет своей (client/public/og-image.png, 1200×630).
const defaultImage = "/og-image.png"

// fileURL — адрес файла хранилища: открытые папки — прямо из бакета, остальное — через /storage
// (там nginx проверяет права, как для всех файлов).
func (h *Handler) fileURL(rel string) string {
	if dir, _, _ := strings.Cut(rel, "/"); fileaccess.PublicDirs[dir] {
		if u := h.files.PublicURL(rel); u != "" {
			return u
		}
	}
	return "/storage/" + (&url.URL{Path: rel}).EscapedPath()
}

// imageURL — вариант картинки по ширине: путь в базе без расширения ("posts/ab/abcd") → "<путь>-960.webp".
func (h *Handler) imageURL(stem string, width int) string {
	if stem == "" {
		return ""
	}
	// Импортированные постеры лежат внешними ссылками — у них нет наших вариантов -480/-960.
	if strings.Contains(stem, "://") {
		return stem
	}
	return h.fileURL(fmt.Sprintf("%s-%d.webp", stem, width))
}

// avatarURL — аватар: путь хранилища (avatars/ab/abcd), внешняя ссылка или файл сайта
// (аватары по умолчанию, /avatars/default-2.svg — client/public).
func (h *Handler) avatarURL(avatar string) string {
	if avatar == "" || strings.Contains(avatar, "://") || strings.HasPrefix(avatar, "/") {
		return avatar
	}
	return h.imageURL(avatar, 480)
}

// absolute — ссылка с адресом сайта (для og:image и og:url: боты не знают, откуда пришли).
func (h *Handler) absolute(u string) string {
	if strings.HasPrefix(u, "/") {
		return h.site + u
	}
	return u
}

var months = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа",
	"сентября", "октября", "ноября", "декабря"}

func dateLabel(t time.Time) string {
	t = t.In(moscow)
	return fmt.Sprintf("%d %s %d, %02d:%02d МСК", t.Day(), months[t.Month()-1], t.Year(), t.Hour(), t.Minute())
}

var moscow = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Moscow"); err == nil {
		return loc
	}
	return time.FixedZone("MSK", 3*60*60)
}()

// og — данные для мета-тегов превью.
type og struct {
	Type        string // article, video.episode, video.tv_show…
	Title       string // без « — AniDale»
	Description string
	URL         string // путь страницы
	Image       string
	BigImage    bool // крупная картинка в превью (фото поста, обложка)
	Published   time.Time
	// NoIndex — страницу не показывать в поиске (закрытый профиль или сообщество)
	NoIndex bool
	// LD — разметка schema.org (JSON-LD): поисковики показывают по ней постер, год, автора
	LD map[string]any
}

// meta — мета-теги Open Graph и заголовок страницы (уже экранированный).
// Значения экранируются: тексты — от пользователей.
func (h *Handler) meta(o og) (head, title string) {
	desc := cut(strings.Join(strings.Fields(o.Description), " "), 200)
	if desc == "" {
		desc = o.Title + " на AniDale"
	}
	var b strings.Builder
	tag := func(property, value string) {
		fmt.Fprintf(&b, `<meta property="%s" content="%s" />`, property, html.EscapeString(value))
	}
	fmt.Fprintf(&b, `<meta name="description" content="%s" />`, html.EscapeString(desc))
	tag("og:type", o.Type)
	tag("og:site_name", "AniDale")
	tag("og:title", o.Title+" — AniDale")
	tag("og:description", desc)
	tag("og:url", h.absolute(o.URL))
	tag("og:locale", "ru_RU")
	image, card := o.Image, "summary"
	// SVG (аватары по умолчанию) Telegram и VK в превью не показывают — тогда общая картинка сайта
	if image == "" || strings.HasSuffix(strings.ToLower(image), ".svg") {
		image, o.BigImage = defaultImage, true
	}
	tag("og:image", h.absolute(image))
	if o.BigImage {
		card = "summary_large_image"
	}
	fmt.Fprintf(&b, `<meta name="twitter:card" content="%s" />`, card)
	if o.NoIndex {
		fmt.Fprint(&b, `<meta name="robots" content="noindex" />`)
	}
	if o.LD != nil {
		o.LD["@context"] = "https://schema.org"
		// json.Marshal экранирует <, > и & — текст пользователя не закроет </script>
		if data, err := json.Marshal(o.LD); err == nil {
			fmt.Fprintf(&b, `<script type="application/ld+json">%s</script>`, data)
		}
	}
	if !o.Published.IsZero() {
		tag("article:published_time", o.Published.UTC().Format(time.RFC3339))
	}
	fmt.Fprintf(&b, `<link rel="canonical" href="%s" />`, html.EscapeString(h.absolute(o.URL)))
	return b.String(), html.EscapeString(cut(o.Title, 70)) + " — AniDale"
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}
