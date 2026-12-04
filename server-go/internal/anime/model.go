// Package anime — каталог аниме: релизы, серии, расписание, жанры, прогресс просмотра и админка.
package anime

import (
	"time"

	"anidale/internal/anime/animedb"
)

// Модели совпадают с типами GraphQL (graph/schema/anime.graphqls) и привязаны к ним в gqlgen.yml,
// поэтому резолверам не нужно ничего переводить. Они же целиком ложатся в кэш как JSON.

type Release struct {
	ID            int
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
	Franchise     string
	// Score — оценка из источника (0–10); 0 — нет данных.
	Score float64
	// Source, SourceID и SourceURL — откуда взяты метаданные. SourceID в GraphQL не отдаётся:
	// он нужен импорту, чтобы находить уже заведённый релиз.
	Source      string
	SourceID    string
	SourceURL   string
	IsPublished bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Genres      []Genre
	// Episodes заполняется только на странице релиза, в карточках — пусто.
	Episodes      []Episode
	EpisodesCount int
	LatestEpisode *Episode
	// NextEpisode — ближайшая запланированная серия, только на странице релиза.
	NextEpisode *ScheduleEntry
	// WatchLinks — «Где смотреть», только на странице релиза.
	WatchLinks []WatchLink
}

type Genre struct {
	ID            int
	Name          string
	ReleasesCount int
	Poster        string
}

type Episode struct {
	ID          int
	ReleaseID   int
	Release     *Release
	Number      int
	Title       string
	Description string
	Video       string
	VideoAv1    string
	// HLS — каталог с master.m3u8 (H.264) и av1.m3u8; пусто — серия ещё не нарезана.
	HLS         string
	Preview     string
	Duration    string
	PublishedAt time.Time
	// Опенинг и эндинг в секундах; 0 и 0 — отметки нет
	OpeningStart float64
	OpeningEnd   float64
	EndingStart  float64
	EndingEnd    float64
}

type ScheduleEntry struct {
	ID            int
	ReleaseID     int
	Release       *Release
	EpisodeNumber int
	AirAt         time.Time
}

type Franchise struct {
	Name          string
	Poster        string
	FirstYear     int
	LastYear      int
	ReleasesCount int
	EpisodesCount int
}

type Home struct {
	NewEpisodes []Episode
	Videos      []Episode
	Schedule    []ScheduleEntry
	Genres      []Genre
	Franchises  []Franchise
}

type WatchProgress struct {
	Release   *Release
	Episode   *Episode
	Position  float64
	Duration  float64
	Completed bool
	UpdatedAt time.Time
}

type ReleasePage struct {
	Items []Release
	Total int
}

type Filters struct {
	Years  []int
	Types  []string
	Genres []Genre
}

// Допустимые значения полей релиза.
var (
	Seasons      = []string{"Зима", "Весна", "Лето", "Осень"}
	ReleaseTypes = []string{"ТВ", "ONA", "OVA", "Фильм"}
	AgeRatings   = []string{"0+", "6+", "12+", "16+", "18+"}
	Statuses     = []string{"ongoing", "completed", "announced"}
)

func releaseFrom(r animedb.AnimeRelease) Release {
	return Release{
		ID: r.ID, Title: r.Title, OriginalTitle: r.OriginalTitle, Description: r.Description, Year: r.Year,
		Season: r.Season, Type: r.Type, AgeRating: r.AgeRating, Status: r.Status, Poster: r.Poster,
		Preview: r.Preview, Franchise: r.Franchise, Score: r.Score, Source: r.Source, SourceID: r.SourceId,
		SourceURL: r.SourceUrl, IsPublished: r.IsPublished, CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt, Genres: []Genre{}, Episodes: []Episode{}, WatchLinks: []WatchLink{},
	}
}

func episodeFrom(e animedb.AnimeEpisode) Episode {
	return Episode{
		ID: e.ID, ReleaseID: e.ReleaseId, Number: e.Number, Title: e.Title, Description: e.Description,
		Video: e.Video, VideoAv1: e.VideoAv1, HLS: e.Hls, Preview: e.Preview, Duration: e.Duration, PublishedAt: e.PublishedAt,
		OpeningStart: e.OpeningStart, OpeningEnd: e.OpeningEnd, EndingStart: e.EndingStart, EndingEnd: e.EndingEnd,
	}
}

func scheduleFrom(s animedb.AnimeScheduleEntry) ScheduleEntry {
	return ScheduleEntry{ID: s.ID, ReleaseID: s.ReleaseId, EpisodeNumber: s.EpisodeNumber, AirAt: s.AirAt}
}
