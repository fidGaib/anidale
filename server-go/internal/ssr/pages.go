package ssr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anidale/internal/anime"
	"anidale/internal/article"
	"anidale/internal/platform/renderpb"
	"anidale/internal/post"
)

// id — положительное целое из адреса ({id} или параметр запроса); 0 — нет или неверное.
func positive(s string) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return 0
}

// ---------- Пост: /feed?post=<id> ----------

func (h *Handler) feedPage(r *http.Request, ctx context.Context) (*rendered, error) {
	id := positive(r.URL.Query().Get("post"))
	if id == 0 {
		return h.sectionPage("/feed")(r, ctx)
	}
	p, err := h.posts.One(ctx, id)
	if err != nil || p == nil {
		return nil, err
	}
	card := h.postCard(p)
	o := og{Type: "article", Title: card.Author, Description: card.Text, URL: card.Url, Published: p.Date}
	if o.Title == "" {
		o.Title = "Запись"
	}
	if len(card.Images) > 0 {
		o.Image, o.BigImage = card.Images[0].Url, true
	} else {
		o.Image = card.AvatarUrl
	}
	rctx, cancel := renderCtx(ctx)
	defer cancel()
	frag, err := h.api.Post(rctx, card)
	return h.withMeta(o, frag, err)
}

// withMeta — мета-теги есть всегда; без ответа render (упал, не успел) страница уходит без карточки,
// но с превью для мессенджеров.
func (h *Handler) withMeta(o og, frag *renderpb.Fragment, err error) (*rendered, error) {
	head, title := h.meta(o)
	out := &rendered{head: head, title: title}
	if err == nil && frag != nil {
		out.html = frag.Html
	}
	return out, err
}

func (h *Handler) postCard(p *post.Post) *renderpb.PostCard {
	c := &renderpb.PostCard{
		Id:        int64(p.ID),
		Text:      p.Description,
		DateIso:   p.Date.UTC().Format(time.RFC3339),
		DateLabel: dateLabel(p.Date),
		Likes:     int32(p.LikesCount),
		Comments:  int32(p.CommentsCount),
		Views:     int32(p.Views),
		Reposts:   int32(p.RepostsCount),
		Videos:    int32(len(p.Videos)),
		Tracks:    int32(len(p.Music)),
		Url:       fmt.Sprintf("/feed?post=%d", p.ID),
	}
	switch {
	case p.Community != nil:
		c.Author, c.AuthorUrl, c.AvatarUrl = p.Community.Name, fmt.Sprintf("/community/%d", p.Community.ID), h.avatarURL(p.Community.Avatar)
	case p.User != nil:
		c.Author, c.AuthorUrl, c.AvatarUrl = p.User.Login, fmt.Sprintf("/profile/%d", p.User.ID), h.avatarURL(p.User.Avatar)
	}
	images := p.Images
	// Репост без своего текста и картинок — показываем исходную запись
	if r := p.RepostOf; r != nil {
		if c.Text == "" {
			c.Text = r.Description
		}
		if len(images) == 0 {
			images = r.Images
		}
	}
	for _, img := range images {
		if u := h.imageURL(img.Medium, 960); u != "" {
			c.Images = append(c.Images, &renderpb.Image{Url: u, Vertical: img.Vertical})
		}
	}
	if a := p.Article; a != nil {
		c.ArticleTitle, c.ArticleUrl = a.Title, fmt.Sprintf("/article/%d", a.ID)
	}
	return c
}

// ---------- Релиз: /anime/<id>, серия: /watch/<id>?episode=N ----------

var statusLabel = map[string]string{"ongoing": "Онгоинг", "completed": "Завершён", "announced": "Анонс"}

func (h *Handler) releaseCard(rel *anime.Release) *renderpb.ReleaseCard {
	c := &renderpb.ReleaseCard{
		Id:            int64(rel.ID),
		Title:         rel.Title,
		OriginalTitle: rel.OriginalTitle,
		Description:   rel.Description,
		PosterUrl:     h.imageURL(rel.Poster, 480),
		ReleaseUrl:    fmt.Sprintf("/anime/%d", rel.ID),
	}
	if rel.Year > 0 {
		c.Facts = append(c.Facts, strconv.Itoa(rel.Year))
	}
	if rel.Score > 0 {
		c.Facts = append(c.Facts, fmt.Sprintf("★ %.1f", rel.Score))
	}
	for _, f := range []string{rel.Season, rel.Type, rel.AgeRating, statusLabel[rel.Status]} {
		if f != "" {
			c.Facts = append(c.Facts, f)
		}
	}
	for _, g := range rel.Genres {
		c.Genres = append(c.Genres, g.Name)
	}
	for _, e := range rel.Episodes {
		// Просмотр на сайте выключен — страниц серий нет, серия ведёт на сам релиз
		url := c.ReleaseUrl
		if h.anime.Playback() {
			url = fmt.Sprintf("/watch/%d?episode=%d", rel.ID, e.Number)
		}
		c.Episodes = append(c.Episodes, &renderpb.EpisodeLink{Number: int32(e.Number), Title: e.Title,
			Url: url, Duration: e.Duration})
	}
	return c
}

func (h *Handler) releasePage(r *http.Request, ctx context.Context) (*rendered, error) {
	return h.releaseOrEpisode(r, ctx, false)
}

func (h *Handler) watchPage(r *http.Request, ctx context.Context) (*rendered, error) {
	return h.releaseOrEpisode(r, ctx, true)
}

func (h *Handler) releaseOrEpisode(r *http.Request, ctx context.Context, watch bool) (*rendered, error) {
	id := positive(r.PathValue("id"))
	if id == 0 {
		return nil, nil
	}
	rel, err := h.anime.Release(ctx, id)
	if err != nil || rel == nil {
		return nil, err
	}
	card := h.releaseCard(rel)
	// Без просмотра на сайте /watch/<id> — та же страница релиза (клиент туда и перенаправит)
	watch = watch && h.anime.Playback()
	o := og{Type: "video.tv_show", Title: rel.Title, Description: rel.Description, URL: card.ReleaseUrl,
		Image: card.PosterUrl, LD: h.releaseLD(rel, card)}
	if !watch {
		h.addReviewsLD(ctx, o.LD, rel.ID)
	}
	if watch {
		// Без ?episode= клиент открывает первую серию (или с места остановки) — для бота это первая
		number := positive(r.URL.Query().Get("episode"))
		var ep *anime.Episode
		for i := range rel.Episodes {
			if e := &rel.Episodes[i]; e.Number == number || (number == 0 && (ep == nil || e.Number < ep.Number)) {
				ep = e
			}
		}
		if ep == nil {
			return nil, nil
		}
		card.CurrentEpisode, card.EpisodeDescription = int32(ep.Number), ep.Description
		o.Type = "video.episode"
		o.Title = fmt.Sprintf("%s — Эпизод %d", rel.Title, ep.Number)
		o.URL = fmt.Sprintf("/watch/%d?episode=%d", rel.ID, ep.Number)
		o.Published = ep.PublishedAt
		if ep.Description != "" {
			o.Description = ep.Description
		}
		if ep.Preview != "" {
			o.Image, o.BigImage = h.imageURL(ep.Preview, 960), true
		}
	}
	rctx, cancel := renderCtx(ctx)
	defer cancel()
	frag, err := h.api.Release(rctx, card)
	return h.withMeta(o, frag, err)
}

// ---------- Статья: /article/<id> ----------

// storedBlock — блок статьи в базе (article.Block в JSON).
type storedBlock struct {
	Type    string   `json:"type"`
	Text    string   `json:"text"`
	Items   []string `json:"items"`
	Src     string   `json:"src"`
	Caption string   `json:"caption"`
}

func (h *Handler) articleCard(a *article.Article) (*renderpb.ArticleCard, error) {
	var blocks []storedBlock
	if err := json.Unmarshal([]byte(a.Content), &blocks); err != nil {
		return nil, fmt.Errorf("содержимое статьи %d: %w", a.ID, err)
	}
	c := &renderpb.ArticleCard{
		Id:        int64(a.ID),
		Title:     a.Title,
		Author:    a.User.Login,
		AuthorUrl: fmt.Sprintf("/profile/%d", a.User.ID),
		AvatarUrl: h.avatarURL(a.User.Avatar),
		CoverUrl:  h.imageURL(a.Cover, 960),
		DateIso:   a.Date.UTC().Format(time.RFC3339),
		DateLabel: dateLabel(a.Date),
	}
	for _, b := range blocks {
		c.Blocks = append(c.Blocks, &renderpb.Block{Type: b.Type, Text: b.Text, Items: b.Items,
			ImageUrl: h.imageURL(b.Src, 960), Caption: b.Caption})
	}
	return c, nil
}

// excerpt — начало текста статьи для описания превью.
func excerpt(c *renderpb.ArticleCard) string {
	for _, b := range c.Blocks {
		if b.Type == "p" && b.Text != "" {
			return b.Text
		}
	}
	return ""
}

func (h *Handler) articlePage(r *http.Request, ctx context.Context) (*rendered, error) {
	id := positive(r.PathValue("id"))
	if id == 0 {
		return nil, nil
	}
	a, err := h.articles.Find(ctx, id)
	if err != nil || a == nil {
		return nil, err
	}
	card, err := h.articleCard(a)
	if err != nil {
		return nil, err
	}
	rctx, cancel := renderCtx(ctx)
	defer cancel()
	frag, err := h.api.Article(rctx, card)
	ld := map[string]any{"@type": "Article", "headline": cut(a.Title, 110), "datePublished": a.Date.UTC().Format(time.RFC3339),
		"author":           map[string]any{"@type": "Person", "name": a.User.Login, "url": h.absolute(card.AuthorUrl)},
		"mainEntityOfPage": h.absolute(fmt.Sprintf("/article/%d", a.ID))}
	if card.CoverUrl != "" {
		ld["image"] = h.absolute(card.CoverUrl)
	}
	return h.withMeta(og{Type: "article", Title: a.Title, Description: excerpt(card),
		URL: fmt.Sprintf("/article/%d", a.ID), Image: card.CoverUrl, BigImage: card.CoverUrl != "", Published: a.Date, LD: ld}, frag, err)
}

// releaseLD — релиз как сериал или фильм schema.org.
// addReviewsLD — средняя оценка пользователей и самые полезные рецензии (без спойлеров) для поисковиков.
// Ошибка базы не мешает странице: разметка просто без оценок.
func (h *Handler) addReviewsLD(ctx context.Context, ld map[string]any, releaseID int) {
	if rating, err := h.anime.ReleaseRating(ctx, releaseID); err == nil && rating.Votes > 0 {
		ld["aggregateRating"] = map[string]any{"@type": "AggregateRating", "ratingValue": rating.Average,
			"ratingCount": rating.Votes, "bestRating": 10, "worstRating": 1}
	}
	limit := 5
	reviews, err := h.anime.Reviews(ctx, releaseID, anime.ReviewsTop, &limit, nil)
	if err != nil {
		return
	}
	var list []map[string]any
	for _, r := range reviews {
		if r.Spoiler || len(list) == 3 {
			continue
		}
		list = append(list, map[string]any{
			"@type":         "Review",
			"author":        map[string]any{"@type": "Person", "name": r.Author.Login},
			"datePublished": r.CreatedAt.UTC().Format("2006-01-02"),
			"reviewBody":    cut(strings.Join(strings.Fields(r.Text), " "), 500),
			"reviewRating":  map[string]any{"@type": "Rating", "ratingValue": r.Score, "bestRating": 10, "worstRating": 1},
		})
	}
	if len(list) > 0 {
		ld["review"] = list
	}
}

func (h *Handler) releaseLD(rel *anime.Release, card *renderpb.ReleaseCard) map[string]any {
	ld := map[string]any{"@type": "TVSeries", "name": rel.Title, "url": h.absolute(card.ReleaseUrl), "inLanguage": "ja"}
	if rel.Type == "Фильм" {
		ld["@type"] = "Movie"
	}
	if rel.OriginalTitle != "" && rel.OriginalTitle != rel.Title {
		ld["alternateName"] = rel.OriginalTitle
	}
	if d := cut(strings.Join(strings.Fields(rel.Description), " "), 300); d != "" {
		ld["description"] = d
	}
	if card.PosterUrl != "" {
		ld["image"] = h.absolute(card.PosterUrl)
	}
	if rel.Year > 0 {
		ld["datePublished"] = strconv.Itoa(rel.Year)
	}
	if len(card.Genres) > 0 {
		ld["genre"] = card.Genres
	}
	if rel.EpisodesCount > 0 && ld["@type"] == "TVSeries" {
		ld["numberOfEpisodes"] = rel.EpisodesCount
	}
	return ld
}
