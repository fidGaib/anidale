package ssr

// Страницы, у которых сервер отдаёт только мета-теги (без отрисованной карточки): профиль, сообщество,
// разделы сайта и тег. Нужны для превью ссылок в Telegram и VK и для поисковиков — сами они JS не исполняют.

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// section — раздел сайта с постоянным описанием.
type section struct {
	title, description string
}

var sections = map[string]section{
	"/feed":          {"Лента", "Лента AniDale: записи, арты, AMV и обсуждения аниме от сообщества."},
	"/anime":         {"Аниме", "Новые серии, расписание выхода, жанры и франшизы аниме на AniDale."},
	"/anime/catalog": {"Каталог аниме", "Каталог аниме с поиском и фильтрами по жанрам, годам, сезонам, типу и статусу."},
	"/communities":   {"Сообщества", "Сообщества AniDale: найдите тех, кто смотрит то же, что и вы."},
	"/about":         {"О сайте", "AniDale — социальная сеть об аниме: каталог и расписание серий, свой список просмотренного, лента, сообщества, сообщения и музыка."},
}

// sectionPage — раздел сайта; /feed?post=<id> обрабатывает feedPage.
func (h *Handler) sectionPage(path string) build {
	s := sections[path]
	return func(_ *http.Request, _ context.Context) (*rendered, error) {
		head, title := h.meta(og{Type: "website", Title: s.title, Description: s.description, URL: path})
		return &rendered{head: head, title: title}, nil
	}
}

// ---------- Профиль: /profile/<id> ----------

func (h *Handler) profilePage(r *http.Request, ctx context.Context) (*rendered, error) {
	id := positive(r.PathValue("id"))
	if id == 0 || h.users == nil {
		return nil, nil
	}
	p, err := h.users.Find(ctx, id)
	if err != nil {
		// Нет такого пользователя — обычная страница, клиент сам покажет «не найден»
		return nil, nil
	}
	o := og{Type: "profile", Title: p.Login, URL: fmt.Sprintf("/profile/%d", p.ID), Image: h.avatarURL(p.Avatar)}
	if p.Deleted {
		o.Image, o.NoIndex = "", true
		o.Description = "Страница удалена"
	} else if open := h.profileOpen(ctx, id); open {
		o.Description = strings.TrimSpace(p.Status + " " + p.About)
		if o.Description == "" {
			o.Description = fmt.Sprintf("%s на AniDale — записи, друзья, аниме-список.", p.Login)
		}
	} else {
		o.Description, o.NoIndex = "Пользователь ограничил доступ к странице.", true
	}
	head, title := h.meta(o)
	return &rendered{head: head, title: title}, nil
}

// profileOpen — видна ли страница смотрящему (бот — гость): закрытый профиль описанием не раскрываем.
func (h *Handler) profileOpen(ctx context.Context, id int) bool {
	if h.privacy == nil {
		return false
	}
	access, err := h.privacy.Access(ctx, id)
	return err == nil && access.CanView
}

// ---------- Сообщество: /community/<id> ----------

func (h *Handler) communityPage(r *http.Request, ctx context.Context) (*rendered, error) {
	id := positive(r.PathValue("id"))
	if id == 0 || h.communities == nil {
		return nil, nil
	}
	c, err := h.communities.Find(ctx, id)
	if err != nil || c == nil {
		return nil, err
	}
	o := og{Type: "website", Title: c.Name, URL: fmt.Sprintf("/community/%d", c.ID), Image: h.avatarURL(c.Avatar)}
	if c.CanView {
		o.Description = strings.TrimSpace(c.Status + " " + c.Description)
		if o.Description == "" {
			o.Description = fmt.Sprintf("Сообщество «%s» на AniDale.", c.Name)
		}
		if c.MembersCount > 0 {
			o.Description += fmt.Sprintf(" Участников: %d.", c.MembersCount)
		}
	} else {
		o.Description, o.NoIndex = "Закрытое сообщество.", true
	}
	head, title := h.meta(o)
	return &rendered{head: head, title: title}, nil
}

// ---------- Тег: /tag/<tag> ----------

func (h *Handler) tagPage(r *http.Request, _ context.Context) (*rendered, error) {
	tag := strings.TrimSpace(r.PathValue("tag"))
	if tag == "" {
		return nil, nil
	}
	head, title := h.meta(og{Type: "website", Title: "#" + tag,
		Description: fmt.Sprintf("Записи с тегом #%s на AniDale.", tag),
		URL:         "/tag/" + url.PathEscape(tag)})
	return &rendered{head: head, title: title}, nil
}

// ---------- sitemap.xml ----------

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type urlSet struct {
	XMLName xml.Name     `xml:"urlset"`
	NS      string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

// Sitemap — карта сайта для поисковиков: разделы и опубликованные релизы. Профили, посты и статьи
// не перечисляем: их видимость зависит от настроек приватности автора.
func (h *Handler) Sitemap() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		set := urlSet{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
		for _, path := range []string{"/feed", "/anime", "/anime/catalog", "/communities", "/about"} {
			set.URLs = append(set.URLs, sitemapURL{Loc: h.site + path})
		}
		releases, err := h.anime.Sitemap(ctx)
		if err != nil {
			h.log.Warn("sitemap: релизы", "err", err)
			http.Error(w, "sitemap недоступен", http.StatusServiceUnavailable)
			return
		}
		for _, rel := range releases {
			set.URLs = append(set.URLs, sitemapURL{Loc: fmt.Sprintf("%s/anime/%d", h.site, rel.ID),
				LastMod: rel.UpdatedAt.UTC().Format("2006-01-02")})
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write([]byte(xml.Header))
		enc := xml.NewEncoder(w)
		_ = enc.Encode(set)
	})
}
