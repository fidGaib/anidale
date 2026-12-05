package anime

// Импорт метаданных из внешних каталогов.
//
// Список сезона берётся у AniList: у Shikimori фильтр по сезону принимает только год, а AniList
// умеет и сезон, и сортировку по популярности. Русские названия, описания и оценку даёт Shikimori
// по MAL id (idMal из AniList), поэтому источник по умолчанию — Shikimori.
//
// Постеры сохраняются внешними ссылками: клиентский imageUrl отдаёт их как есть, без вариантов
// -480/-960. Серии не создаются — на сайте нет их хостинга; расписание берётся из nextAiringEpisode.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/anime/animedb"
	platformdb "anidale/internal/platform/db"
)

const (
	anilistEndpoint = "https://graphql.anilist.co"
	// Shikimori переехал с shikimori.one на shikimori.io (старый домен отвечает редиректом).
	shikimoriAPI     = "https://shikimori.io/api/animes"
	shikimoriSite    = "https://shikimori.io"
	anilistSite      = "https://anilist.co"
	importUserAgent  = "anidale-metadata-import/1.0"
	shikimoriTimeout = 30 * time.Second
	// Shikimori просит не чаще 5 запросов в секунду. 350 мс между запросами — с запасом.
	shikimoriPause = 350 * time.Millisecond
)

// ImportOptions — параметры запуска импорта.
type ImportOptions struct {
	// Source — "shikimori" (русские данные) или "anilist" (данные AniList).
	Source string
	Year   int
	// Season — русское название: Зима, Весна, Лето или Осень.
	Season string
	Limit  int
	// DryRun — только показать, что будет сделано, ничего не записывая.
	DryRun bool
	// Draft — импортировать как черновики (isPublished = false).
	Draft bool
	// WithSchedule — добавить ближайшую серию в расписание.
	WithSchedule bool
}

// ImportOutcome — что произошло с одним тайтлом.
type ImportOutcome struct {
	ID     int
	Title  string
	Score  float64
	Source string
	// Action — "created" или "updated"; в dry-run означает, что было бы сделано.
	Action string
}

// Importer тянет метаданные и пишет их в каталог.
type Importer struct {
	pool   *pgxpool.Pool
	q      *animedb.Queries
	client *http.Client
	log    *slog.Logger
}

func NewImporter(pool *pgxpool.Pool, log *slog.Logger) *Importer {
	if log == nil {
		log = slog.Default()
	}
	return &Importer{
		pool:   pool,
		q:      animedb.New(pool),
		client: &http.Client{Timeout: shikimoriTimeout},
		log:    log,
	}
}

// importedRelease — уже приведённые к модели каталога данные одного тайтла.
type importedRelease struct {
	Title         string
	OriginalTitle string
	Description   string
	Year          int
	Season        string
	Type          string
	AgeRating     string
	Status        string
	Poster        string
	Preview       string
	Score         float64
	Franchise     string
	Genres        []string
	Source        string
	SourceID      string
	SourceURL     string
	NextEpisode   int
	NextAirAt     time.Time
}

// Import загружает сезон и сохраняет релизы. Повторный запуск обновляет записи с тем же
// sourceId (mal:<id> или anilist:<id>), а не создаёт дубли.
func (im *Importer) Import(ctx context.Context, opts ImportOptions) ([]ImportOutcome, error) {
	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	if opts.Limit > 50 {
		opts.Limit = 50
	}
	if opts.Source == "" {
		opts.Source = "shikimori"
	}
	media, err := im.anilistSeason(ctx, opts)
	if err != nil {
		return nil, err
	}
	if len(media) == 0 {
		return nil, fmt.Errorf("AniList не вернул тайтлов для сезона %s %d", opts.Season, opts.Year)
	}

	outcomes := make([]ImportOutcome, 0, len(media))
	for i, item := range media {
		if i > 0 && opts.Source == "shikimori" && item.IDMal > 0 {
			select {
			case <-ctx.Done():
				return outcomes, ctx.Err()
			case <-time.After(shikimoriPause):
			}
		}
		release := im.fromAniList(item, opts)
		if opts.Source == "shikimori" && item.IDMal > 0 {
			shiki, err := im.shikimori(ctx, item.IDMal)
			if err != nil {
				im.log.Warn("Shikimori: нет данных, остаются данные AniList", "id", item.IDMal, "err", err)
			} else {
				release = im.mergeShikimori(release, shiki)
			}
		}
		outcome, err := im.save(ctx, release, opts)
		if err != nil {
			return outcomes, fmt.Errorf("%s: %w", release.Title, err)
		}
		outcomes = append(outcomes, outcome)
	}
	return outcomes, nil
}

// save пишет один релиз. В dry-run только смотрит, есть ли он уже.
func (im *Importer) save(ctx context.Context, rel importedRelease, opts ImportOptions) (ImportOutcome, error) {
	out := ImportOutcome{Title: rel.Title, Score: rel.Score, Source: rel.Source}
	existing, err := im.q.ReleaseBySourceID(ctx, rel.SourceID)
	if err != nil && !platformdb.IsNoRows(err) {
		return out, err
	}
	hasExisting := err == nil
	if hasExisting {
		out.ID = existing.ID
	} else {
		out.ID = 0
	}

	if opts.DryRun {
		if hasExisting {
			out.Action = "updated"
		} else {
			out.Action = "created"
		}
		return out, nil
	}

	published := !opts.Draft
	poster := rel.Poster
	preview := rel.Preview
	franchise := rel.Franchise
	score := rel.Score
	if hasExisting {
		// Повторный импорт не меняет решение администратора о публикации.
		published = existing.IsPublished
		if opts.Draft {
			published = false
		}
		// Пустые данные не затирают то, что уже есть: постер могли загрузить вручную.
		if poster == "" {
			poster = existing.Poster
		}
		if preview == "" {
			preview = existing.Preview
		}
		if franchise == "" {
			franchise = existing.Franchise
		}
		// Источник мог не отдать оценку (например, у нового тайтла) — прежнюю не теряем.
		if score == 0 {
			score = existing.Score
		}
	}

	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := im.q.WithTx(tx)

	var saved animedb.AnimeRelease
	if hasExisting {
		saved, err = q.UpdateImportedRelease(ctx, animedb.UpdateImportedReleaseParams{
			ID:            existing.ID,
			Title:         rel.Title,
			OriginalTitle: rel.OriginalTitle,
			Description:   rel.Description,
			Year:          rel.Year,
			Season:        rel.Season,
			Type:          rel.Type,
			AgeRating:     rel.AgeRating,
			Status:        rel.Status,
			Franchise:     franchise,
			IsPublished:   published,
			Poster:        poster,
			Preview:       preview,
			Score:         score,
			Source:        rel.Source,
			SourceID:      rel.SourceID,
			SourceUrl:     rel.SourceURL,
			UpdatedAt:     time.Now().UTC(),
		})
		if err != nil {
			return out, err
		}
		out.Action = "updated"
	} else {
		saved, err = q.InsertImportedRelease(ctx, animedb.InsertImportedReleaseParams{
			Title:         rel.Title,
			OriginalTitle: rel.OriginalTitle,
			Description:   rel.Description,
			Year:          rel.Year,
			Season:        rel.Season,
			Type:          rel.Type,
			AgeRating:     rel.AgeRating,
			Status:        rel.Status,
			Franchise:     franchise,
			IsPublished:   published,
			Poster:        poster,
			Preview:       preview,
			Score:         rel.Score,
			Source:        rel.Source,
			SourceID:      rel.SourceID,
			SourceUrl:     rel.SourceURL,
			UpdatedAt:     time.Now().UTC(),
		})
		if err != nil {
			return out, err
		}
		out.Action = "created"
	}

	if err := setGenres(ctx, q, saved.ID, rel.Genres); err != nil {
		return out, err
	}
	if opts.WithSchedule && rel.NextEpisode > 0 && rel.NextAirAt.After(time.Now()) {
		if _, err := q.UpsertSchedule(ctx, animedb.UpsertScheduleParams{
			ReleaseId:     saved.ID,
			EpisodeNumber: rel.NextEpisode,
			AirAt:         rel.NextAirAt,
		}); err != nil {
			return out, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	out.ID = saved.ID
	im.log.Info("импорт: релиз сохранён", "id", saved.ID, "title", saved.Title, "action", out.Action)
	return out, nil
}

// ---------- AniList ----------

type anilistResponse struct {
	Data struct {
		Page struct {
			Media []anilistMedia `json:"media"`
		} `json:"Page"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type anilistMedia struct {
	ID           int `json:"id"`
	IDMal        int `json:"idMal"`
	Title        anilistTitle
	Description  string   `json:"description"`
	SeasonYear   int      `json:"seasonYear"`
	Season       string   `json:"season"`
	Format       string   `json:"format"`
	Status       string   `json:"status"`
	Episodes     int      `json:"episodes"`
	AverageScore int      `json:"averageScore"`
	IsAdult      bool     `json:"isAdult"`
	Genres       []string `json:"genres"`
	CoverImage   struct {
		ExtraLarge string `json:"extraLarge"`
		Large      string `json:"large"`
	} `json:"coverImage"`
	BannerImage       string `json:"bannerImage"`
	SiteURL           string `json:"siteUrl"`
	NextAiringEpisode *struct {
		Episode  int   `json:"episode"`
		AiringAt int64 `json:"airingAt"`
	} `json:"nextAiringEpisode"`
}

type anilistTitle struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
	Native  string `json:"native"`
}

const anilistSeasonQuery = `
query Season($page: Int!, $perPage: Int!, $season: MediaSeason!, $year: Int!) {
  Page(page: $page, perPage: $perPage) {
    media(type: ANIME, season: $season, seasonYear: $year, sort: POPULARITY_DESC, isAdult: false) {
      id
      idMal
      title { romaji english native }
      description(asHtml: false)
      seasonYear
      season
      format
      status
      episodes
      averageScore
      isAdult
      genres
      coverImage { extraLarge large }
      bannerImage
      siteUrl
      nextAiringEpisode { episode airingAt }
    }
  }
}`

func (im *Importer) anilistSeason(ctx context.Context, opts ImportOptions) ([]anilistMedia, error) {
	payload := map[string]any{
		"query": anilistSeasonQuery,
		"variables": map[string]any{
			"page":    1,
			"perPage": opts.Limit,
			"season":  anilistSeason(opts.Season),
			"year":    opts.Year,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anilistEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", importUserAgent)
	resp, err := im.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AniList: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("AniList: HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out anilistResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("AniList: %w", err)
	}
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("AniList: %s", out.Errors[0].Message)
	}
	return out.Data.Page.Media, nil
}

// externalKey — стабильный ключ тайтла. MAL id есть у обоих источников, поэтому при его наличии
// ключ не зависит от того, каким источником заполняли в прошлый раз.
func externalKey(m anilistMedia) string {
	if m.IDMal > 0 {
		return "mal:" + strconv.Itoa(m.IDMal)
	}
	return "anilist:" + strconv.Itoa(m.ID)
}

func (im *Importer) fromAniList(m anilistMedia, opts ImportOptions) importedRelease {
	title := firstNonEmpty(m.Title.English, m.Title.Romaji, m.Title.Native)
	original := firstNonEmpty(m.Title.Native, m.Title.Romaji)
	season := opts.Season
	if season == "" {
		season = seasonFromAniList(m.Season)
	}
	score := 0.0
	if m.AverageScore > 0 {
		score = float64(m.AverageScore) / 10
	}
	rel := importedRelease{
		Title:         title,
		OriginalTitle: original,
		Description:   cleanDescription(m.Description),
		Year:          m.SeasonYear,
		Season:        season,
		Type:          typeFromAniList(m.Format),
		AgeRating:     ageFromAniList(m.IsAdult),
		Status:        statusFromAniList(m.Status),
		Poster:        firstNonEmpty(m.CoverImage.ExtraLarge, m.CoverImage.Large),
		Preview:       m.BannerImage,
		Score:         roundScore(score),
		Genres:        translateGenres(m.Genres),
		Source:        "AniList",
		SourceID:      externalKey(m),
		SourceURL:     firstNonEmpty(m.SiteURL, fmt.Sprintf("%s/anime/%d", anilistSite, m.ID)),
	}
	if m.NextAiringEpisode != nil {
		rel.NextEpisode = m.NextAiringEpisode.Episode
		rel.NextAirAt = time.Unix(m.NextAiringEpisode.AiringAt, 0).UTC()
	}
	if rel.Year == 0 {
		rel.Year = time.Now().Year()
	}
	return rel
}

// mergeShikimori заменяет русские поля данными Shikimori, сохраняя то, чего у него нет
// (баннер, расписание, id AniList).
func (im *Importer) mergeShikimori(rel importedRelease, s shikimoriAnime) importedRelease {
	rel.Source = "Shikimori"
	rel.SourceURL = fmt.Sprintf("%s/animes/%d", shikimoriSite, s.ID)
	if s.Russian != "" {
		rel.Title = s.Russian
	}
	if s.Name != "" {
		rel.OriginalTitle = s.Name
	}
	if s.Description != "" {
		rel.Description = cleanDescription(s.Description)
	}
	if score, err := strconv.ParseFloat(s.Score, 64); err == nil && score > 0 {
		rel.Score = roundScore(score)
	}
	if s.AiredOn != "" {
		if year := yearOf(s.AiredOn); year > 0 {
			rel.Year = year
		}
	}
	if typ := typeFromShikimori(s.Kind); typ != "" {
		rel.Type = typ
	}
	if status := statusFromShikimori(s.Status); status != "" {
		rel.Status = status
	}
	if age := ageFromShikimori(s.Rating); age != "" {
		rel.AgeRating = age
	}
	// У новых тайтлов Shikimori отдаёт заглушку missing_original.jpg — оставляем постер AniList.
	if poster := absoluteURL(shikimoriSite, s.Image.Original); poster != "" && !strings.Contains(poster, "missing_") {
		rel.Poster = poster
	}
	genres := make([]string, 0, len(s.Genres))
	for _, g := range s.Genres {
		if name := firstNonEmpty(g.Russian, g.Name); name != "" {
			genres = append(genres, name)
		}
	}
	if len(genres) > 0 {
		rel.Genres = genres
	}
	return rel
}

// ---------- Shikimori ----------

type shikimoriAnime struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Russian     string `json:"russian"`
	Description string `json:"description"`
	AiredOn     string `json:"aired_on"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Rating      string `json:"rating"`
	// Score приходит строкой («8.58», «0.0» или пусто).
	Score string `json:"score"`
	Image struct {
		Original string `json:"original"`
	} `json:"image"`
	Genres []struct {
		Name    string `json:"name"`
		Russian string `json:"russian"`
		Kind    string `json:"kind"`
	} `json:"genres"`
}

func (im *Importer) shikimori(ctx context.Context, id int) (shikimoriAnime, error) {
	var out shikimoriAnime
	url := fmt.Sprintf("%s/%d", shikimoriAPI, id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("User-Agent", importUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := im.client.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return out, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return out, fmt.Errorf("Shikimori: превышен лимит запросов, повторите позже")
	}
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200))
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ---------- Приведение полей ----------

var (
	tagPattern = regexp.MustCompile(`<[^>]*>`)
	// Разметка Shikimori: [character=123]Имя[/character], [spoiler]…[/spoiler], [url=…]…[/url].
	bbPattern    = regexp.MustCompile(`\[/?[a-zA-Z]+(?:=[^\]]*)?\]`)
	spacePattern = regexp.MustCompile(`[ \t]+`)
	lineBreak    = regexp.MustCompile(`\n{3,}`)
)

// genreRu переводит жанры AniList, когда у Shikimori их ещё нет (новые тайтлы).
var genreRu = map[string]string{
	"Action":        "Экшен",
	"Adventure":     "Приключения",
	"Comedy":        "Комедия",
	"Drama":         "Драма",
	"Ecchi":         "Этти",
	"Fantasy":       "Фэнтези",
	"Horror":        "Ужасы",
	"Isekai":        "Исекай",
	"Josei":         "Дзёсэй",
	"Mecha":         "Меха",
	"Music":         "Музыка",
	"Mystery":       "Детектив",
	"Psychological": "Психологическое",
	"Romance":       "Романтика",
	"School":        "Школа",
	"Sci-Fi":        "Фантастика",
	"Seinen":        "Сэйнэн",
	"Shoujo":        "Сёдзё",
	"Shounen":       "Сёнен",
	"Slice of Life": "Повседневность",
	"Sports":        "Спорт",
	"Supernatural":  "Сверхъестественное",
	"Thriller":      "Триллер",
}

func translateGenres(genres []string) []string {
	out := make([]string, 0, len(genres))
	for _, genre := range genres {
		if ru, ok := genreRu[genre]; ok {
			out = append(out, ru)
		} else {
			out = append(out, genre)
		}
	}
	return out
}

func cleanDescription(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	s = tagPattern.ReplaceAllString(s, "")
	s = bbPattern.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = spacePattern.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	s = strings.Join(lines, "\n")
	s = lineBreak.ReplaceAllString(s, "\n\n")
	s = strings.TrimSpace(s)
	// Столько же, сколько принимает форма в админке.
	if utf8.RuneCountInString(s) > 5000 {
		s = string([]rune(s)[:5000])
	}
	return s
}

func absoluteURL(site, path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return strings.TrimRight(site, "/") + "/" + strings.TrimLeft(path, "/")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "…"
}

func roundScore(v float64) float64 {
	if v < 0 || v > 10 {
		return 0
	}
	return float64(int(v*100+0.5)) / 100
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(date[:4])
	return year
}

func anilistSeason(season string) string {
	switch season {
	case "Зима":
		return "WINTER"
	case "Весна":
		return "SPRING"
	case "Лето":
		return "SUMMER"
	default:
		return "FALL"
	}
}

func seasonFromAniList(season string) string {
	switch season {
	case "WINTER":
		return "Зима"
	case "SPRING":
		return "Весна"
	case "SUMMER":
		return "Лето"
	default:
		return "Осень"
	}
}

func typeFromAniList(format string) string {
	switch format {
	case "MOVIE":
		return "Фильм"
	case "OVA":
		return "OVA"
	case "ONA", "SPECIAL", "MUSIC":
		return "ONA"
	default:
		return "ТВ"
	}
}

func typeFromShikimori(kind string) string {
	switch kind {
	case "movie":
		return "Фильм"
	case "ova":
		return "OVA"
	case "ona":
		return "ONA"
	case "tv", "tv_special":
		return "ТВ"
	default:
		return ""
	}
}

func statusFromAniList(status string) string {
	switch status {
	case "FINISHED", "CANCELLED":
		return "completed"
	case "NOT_YET_RELEASED":
		return "announced"
	default:
		return "ongoing"
	}
}

func statusFromShikimori(status string) string {
	switch status {
	case "released":
		return "completed"
	case "anons":
		return "announced"
	case "ongoing":
		return "ongoing"
	default:
		return ""
	}
}

func ageFromAniList(adult bool) string {
	if adult {
		return "18+"
	}
	return "12+"
}

func ageFromShikimori(rating string) string {
	switch rating {
	case "g":
		return "0+"
	case "pg":
		return "6+"
	case "pg_13":
		return "12+"
	case "r", "r_plus":
		return "16+"
	case "rx":
		return "18+"
	default:
		return ""
	}
}
