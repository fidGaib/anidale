package anime

// Импорт всего каталога Shikimori через его GraphQL API: по 50 тайтлов за запрос, сразу с русским
// названием, описанием, жанрами, постером и оценкой. Весь каталог — несколько сотен запросов.
//
// Без видео: серии не создаются, как и в сезонном импорте. Музыкальные клипы, промо-ролики и рекламу
// (kind music/pv/cm) не берём — это не тайтлы; хентай (rating rx) тоже.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	shikimoriGraphQL = "https://shikimori.io/api/graphql"
	// Больше 50 за страницу Shikimori не отдаёт.
	allPageSize = 50
	// Shikimori просит не больше 5 запросов в секунду и 90 в минуту: секунда между страницами — с запасом.
	allPagePause = time.Second
	// При 429 и сбоях сети ждём и повторяем страницу.
	allRetries    = 6
	allRetryPause = 10 * time.Second
)

// AllOptions — параметры импорта всего каталога.
type AllOptions struct {
	// FromPage — с какой страницы начать (1 — с начала); нужен, чтобы продолжить прерванный импорт.
	FromPage int
	// MaxPages — сколько страниц взять (0 — до конца каталога).
	MaxPages     int
	DryRun       bool
	Draft        bool
	WithSchedule bool
	// Progress вызывается после каждой страницы.
	Progress func(page int, created, updated, skipped int)
}

// AllResult — итог импорта всего каталога.
type AllResult struct {
	Pages, Created, Updated, Skipped int
	// LastPage — последняя обработанная страница: с неё+1 можно продолжить.
	LastPage int
}

type shikiGQLAnime struct {
	ID            string   `json:"id"`
	MalID         string   `json:"malId"`
	Name          string   `json:"name"`
	Russian       string   `json:"russian"`
	English       string   `json:"english"`
	Japanese      string   `json:"japanese"`
	Kind          string   `json:"kind"`
	Rating        string   `json:"rating"`
	Score         *float64 `json:"score"`
	Status        string   `json:"status"`
	Episodes      int      `json:"episodes"`
	EpisodesAired int      `json:"episodesAired"`
	AiredOn       *struct {
		Year *int `json:"year"`
	} `json:"airedOn"`
	Season        string `json:"season"`
	NextEpisodeAt string `json:"nextEpisodeAt"`
	URL           string `json:"url"`
	Poster        *struct {
		OriginalURL string `json:"originalUrl"`
	} `json:"poster"`
	Genres []struct {
		Name    string `json:"name"`
		Russian string `json:"russian"`
		Kind    string `json:"kind"`
	} `json:"genres"`
	Description string `json:"description"`
}

const shikiAllQuery = `query All($page: PositiveInt!, $limit: PositiveInt!) {
  animes(page: $page, limit: $limit, order: id, kind: "!music,!pv,!cm", rating: "!rx") {
    id malId name russian english japanese kind rating score status episodes episodesAired
    airedOn { year } season nextEpisodeAt url
    poster { originalUrl }
    genres { name russian kind }
    description
  }
}`

// ImportAll проходит весь каталог Shikimori страницами по 50 и сохраняет каждый тайтл.
// Повторный запуск обновляет те же релизы (ключ mal:<id>), дублей нет.
func (im *Importer) ImportAll(ctx context.Context, opts AllOptions) (AllResult, error) {
	page := opts.FromPage
	if page < 1 {
		page = 1
	}
	var res AllResult
	for {
		if opts.MaxPages > 0 && res.Pages >= opts.MaxPages {
			return res, nil
		}
		if res.Pages > 0 {
			if err := sleepCtx(ctx, allPagePause); err != nil {
				return res, err
			}
		}
		items, err := im.shikiPage(ctx, page)
		if err != nil {
			return res, fmt.Errorf("страница %d: %w", page, err)
		}
		for _, item := range items {
			rel, ok := fromShikiGQL(item)
			if !ok {
				res.Skipped++
				continue
			}
			out, err := im.save(ctx, rel, ImportOptions{DryRun: opts.DryRun, Draft: opts.Draft, WithSchedule: opts.WithSchedule})
			if err != nil {
				return res, fmt.Errorf("страница %d, %s: %w", page, rel.Title, err)
			}
			if out.Action == "created" {
				res.Created++
			} else {
				res.Updated++
			}
		}
		res.Pages++
		res.LastPage = page
		if opts.Progress != nil {
			opts.Progress(page, res.Created, res.Updated, res.Skipped)
		}
		if len(items) < allPageSize {
			return res, nil
		}
		page++
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// shikiPage запрашивает одну страницу, повторяя при 429 и сбоях сети.
func (im *Importer) shikiPage(ctx context.Context, page int) ([]shikiGQLAnime, error) {
	body, err := json.Marshal(map[string]any{
		"query":     shikiAllQuery,
		"variables": map[string]any{"page": page, "limit": allPageSize},
	})
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 0; attempt < allRetries; attempt++ {
		if attempt > 0 {
			im.log.Warn("Shikimori: повтор страницы", "page", page, "attempt", attempt, "err", lastErr)
			if err := sleepCtx(ctx, allRetryPause*time.Duration(attempt)); err != nil {
				return nil, err
			}
		}
		items, retry, err := im.shikiPageOnce(ctx, body)
		if err == nil {
			return items, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, lastErr
}

func (im *Importer) shikiPageOnce(ctx context.Context, body []byte) (items []shikiGQLAnime, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, shikimoriGraphQL, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", importUserAgent)
	resp, err := im.client.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out struct {
		Data struct {
			Animes []shikiGQLAnime `json:"animes"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false, err
	}
	if len(out.Errors) > 0 {
		return nil, false, fmt.Errorf("%s", out.Errors[0].Message)
	}
	return out.Data.Animes, false, nil
}

// fromShikiGQL приводит тайтл Shikimori к модели каталога. false — тайтл не подходит (нет id или названия).
func fromShikiGQL(a shikiGQLAnime) (importedRelease, bool) {
	mal, _ := strconv.Atoi(a.MalID)
	shikiID, _ := strconv.Atoi(a.ID)
	title := firstNonEmpty(a.Russian, a.Name, a.English)
	if title == "" || (mal == 0 && shikiID == 0) {
		return importedRelease{}, false
	}
	key := "mal:" + a.MalID
	if mal == 0 {
		key = "shikimori:" + a.ID
	}
	rel := importedRelease{
		Title:         title,
		OriginalTitle: firstNonEmpty(a.Name, a.Japanese),
		Description:   cleanDescription(a.Description),
		Type:          typeFromShikimori(a.Kind),
		AgeRating:     ageFromShikimori(a.Rating),
		Status:        statusFromShikimori(a.Status),
		Source:        "Shikimori",
		SourceID:      key,
		SourceURL:     firstNonEmpty(a.URL, fmt.Sprintf("%s/animes/%s", shikimoriSite, a.ID)),
		Genres:        shikiGenres(a.Genres),
	}
	if rel.Type == "" {
		// special — бонусные серии и спешлы: ближе всего к OVA
		rel.Type = "OVA"
	}
	if rel.AgeRating == "" {
		rel.AgeRating = "12+"
	}
	if rel.Status == "" {
		rel.Status = "completed"
	}
	if a.Score != nil && *a.Score > 0 {
		rel.Score = roundScore(*a.Score)
	}
	if a.Poster != nil && !strings.Contains(a.Poster.OriginalURL, "missing_") {
		rel.Poster = absoluteURL(shikimoriSite, a.Poster.OriginalURL)
	}
	// Сезон приходит как spring_1998; год — из даты выхода, иначе из сезона
	if parts := strings.SplitN(a.Season, "_", 2); len(parts) == 2 {
		rel.Season = seasonFromAniList(strings.ToUpper(parts[0]))
		rel.Year, _ = strconv.Atoi(parts[1])
	} else {
		rel.Season = "Осень"
	}
	if a.AiredOn != nil && a.AiredOn.Year != nil && *a.AiredOn.Year > 0 {
		rel.Year = *a.AiredOn.Year
	}
	if rel.Year == 0 {
		rel.Year = time.Now().Year()
	}
	if a.NextEpisodeAt != "" && a.Status == "ongoing" {
		if at, err := time.Parse(time.RFC3339, a.NextEpisodeAt); err == nil {
			rel.NextEpisode = a.EpisodesAired + 1
			rel.NextAirAt = at.UTC()
		}
	}
	return rel, true
}

// shikiGenres — жанры и аудитория (сёнен, сэйнэн…); «темы» Shikimori (их десятки) не берём,
// чтобы фильтр по жанрам в каталоге оставался коротким.
func shikiGenres(genres []struct {
	Name    string `json:"name"`
	Russian string `json:"russian"`
	Kind    string `json:"kind"`
}) []string {
	out := make([]string, 0, len(genres))
	for _, g := range genres {
		if g.Kind == "theme" {
			continue
		}
		if name := firstNonEmpty(g.Russian, g.Name); name != "" {
			out = append(out, name)
		}
	}
	return out
}
