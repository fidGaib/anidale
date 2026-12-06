package anime

import (
	platformstorage "anidale/internal/platform/storage"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"anidale/internal/anime/animedb"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/cache"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	searchindex "anidale/internal/search"
	"anidale/internal/user"
)

// Публичный каталог кэшируется на 30 секунд; любая правка в админке сбрасывает кэш.
const cacheTTL = 30 * time.Second

type Service struct {
	// finder — полнотекстовый поиск (сервис search); nil или недоступен — поиск по подстроке
	finder *searchindex.Service
	db     *pgxpool.Pool
	q      *animedb.Queries
	users  *user.Service
	cache  *cache.Versioned
	files  *storage
	log    *slog.Logger
	// images — сервис media; transcoder будят после загрузки серии, чтобы сжатие началось сразу.
	images     *media.Client
	transcoder Nudger
	// notifier — уведомления о новых сериях; nil — не уведомлять
	notifier EpisodeNotifier
	// hub — события совместного просмотра по WebSocket; nil — без рассылки
	hub Realtime
	// playback — серии можно смотреть на сайте (ANIME_PLAYBACK); выключено — только «Где смотреть»
	playback bool
	// embedder — векторы текста для «Похожего» (GigaChat); nil — подбор без ИИ
	embedder   Embedder
	embedDaily int
	embedNudge chan struct{}
	index      *vectorIndex
}

// Nudger — очередь сжатия видео.
type Nudger interface{ Nudge() }

// SetTranscoder подключает очередь сжатия.
func (s *Service) SetTranscoder(t Nudger) { s.transcoder = t }

type noNudge struct{}

func (noNudge) Nudge() {}

// SetFiles подключает общее хранилище: удаление файлов серий идёт и из бакета S3.
func (s *Service) SetFiles(files *platformstorage.Root) { s.files.shared = files }

// SetImages подключает сервис media: постеры и кадры.
func (s *Service) SetImages(images *media.Client) { s.images = images }

// saveImage — постер или кадр: картинка в webp, хранится только medium.
func (s *Service) saveImage(ctx context.Context, src io.Reader, kind string) (string, error) {
	img, err := s.images.SaveImage(ctx, src, animeDir+"/"+kind+"/", true)
	return img.Medium, err
}

func NewService(pool *pgxpool.Pool, rdb *redis.Client, users *user.Service, storageRoot string, client *media.Client, log *slog.Logger) *Service {
	return &Service{
		db:         pool,
		q:          animedb.New(pool),
		users:      users,
		cache:      cache.NewVersioned(rdb, "anidale:go:anime", cacheTTL, log),
		files:      &storage{root: storageRoot, media: client, log: log},
		images:     client,
		log:        log,
		transcoder: noNudge{},
		embedNudge: make(chan struct{}, 1),
		index:      &vectorIndex{},
	}
}

// ---------- Мелочи ----------

func text(value *string, limit int) string {
	if value == nil {
		return ""
	}
	t := strings.TrimSpace(*value)
	if utf8.RuneCountInString(t) > limit {
		t = string([]rune(t)[:limit])
	}
	return t
}

func clampLimit(limit *int, fallback int) int {
	v := fallback
	if limit != nil {
		v = *limit
	}
	return min(max(v, 1), 100)
}

func clampOffset(offset *int) int {
	if offset == nil {
		return 0
	}
	return max(*offset, 0)
}

func oneOf(value string, allowed []string, field string) (string, error) {
	if !slices.Contains(allowed, value) {
		return "", apperr.New(fmt.Sprintf("Недопустимое значение поля «%s»", field))
	}
	return value, nil
}

// requireAdmin — управлять каталогом может только администратор с подтверждённой почтой.
func (s *Service) requireAdmin(ctx context.Context) error {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return err
	}
	if !sess.IsAdmin() {
		return apperr.New("Нет доступа")
	}
	if !sess.IsActivated {
		return apperr.New("Подтвердите адрес почты")
	}
	return nil
}

// ---------- Карточки релизов ----------

// cards дополняет релизы жанрами, числом серий и последней серией — двумя запросами на весь список.
func (s *Service) cards(ctx context.Context, rows []animedb.AnimeRelease) ([]Release, error) {
	releases := make([]Release, len(rows))
	ids := make([]int, len(rows))
	index := make(map[int]int, len(rows))
	for i, r := range rows {
		releases[i] = releaseFrom(r)
		ids[i] = r.ID
		index[r.ID] = i
	}
	if len(ids) == 0 {
		return releases, nil
	}
	genres, err := s.q.ReleaseGenres(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, g := range genres {
		r := &releases[index[g.ReleaseID]]
		r.Genres = append(r.Genres, Genre{ID: g.ID, Name: g.Name})
	}
	stats, err := s.q.ReleaseEpisodeStats(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, st := range stats {
		r := &releases[index[st.AnimeEpisode.ReleaseId]]
		latest := s.public(episodeFrom(st.AnimeEpisode))
		r.LatestEpisode = &latest
		r.EpisodesCount = st.EpisodesCount
	}
	return releases, nil
}

// releasesByID — карточки для набора релизов (у серий и записей расписания): каждый релиз один раз.
func (s *Service) releasesByID(ctx context.Context, rows []animedb.AnimeRelease) (map[int]*Release, error) {
	unique := make([]animedb.AnimeRelease, 0, len(rows))
	seen := map[int]bool{}
	for _, r := range rows {
		if !seen[r.ID] {
			seen[r.ID] = true
			unique = append(unique, r)
		}
	}
	cards, err := s.cards(ctx, unique)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*Release, len(cards))
	for i := range cards {
		byID[cards[i].ID] = &cards[i]
	}
	return byID, nil
}

func (s *Service) episodesWithRelease(ctx context.Context, rows []animedb.LatestEpisodesRow) ([]Episode, error) {
	releases := make([]animedb.AnimeRelease, len(rows))
	for i, row := range rows {
		releases[i] = row.AnimeRelease
	}
	byID, err := s.releasesByID(ctx, releases)
	if err != nil {
		return nil, err
	}
	episodes := make([]Episode, len(rows))
	for i, row := range rows {
		episodes[i] = s.public(episodeFrom(row.AnimeEpisode))
		episodes[i].Release = byID[row.AnimeRelease.ID]
	}
	return episodes, nil
}

type scheduleRow struct {
	entry   animedb.AnimeScheduleEntry
	release animedb.AnimeRelease
}

func (s *Service) scheduleWithRelease(ctx context.Context, rows []scheduleRow) ([]ScheduleEntry, error) {
	releases := make([]animedb.AnimeRelease, len(rows))
	for i, row := range rows {
		releases[i] = row.release
	}
	byID, err := s.releasesByID(ctx, releases)
	if err != nil {
		return nil, err
	}
	entries := make([]ScheduleEntry, len(rows))
	for i, row := range rows {
		entries[i] = scheduleFrom(row.entry)
		entries[i].Release = byID[row.release.ID]
	}
	return entries, nil
}

// ---------- Публичный каталог ----------

// Home — всё для главной страницы каталога. Ответ кэшируется.
func (s *Service) Home(ctx context.Context, from, to time.Time) (Home, error) {
	key := fmt.Sprintf("home:%d:%d", from.UnixMilli(), to.UnixMilli())
	return cache.Load(ctx, s.cache, key, func() (Home, error) {
		var home Home
		latest, err := s.q.LatestEpisodes(ctx, animedb.LatestEpisodesParams{WithVideo: false, Take: 6})
		if err != nil {
			return home, err
		}
		if home.NewEpisodes, err = s.episodesWithRelease(ctx, latest); err != nil {
			return home, err
		}
		// Просмотр выключен — блока «Видео» нет
		home.Videos = []Episode{}
		if s.playback {
			withVideo, err := s.q.LatestEpisodes(ctx, animedb.LatestEpisodesParams{WithVideo: true, Take: 4})
			if err != nil {
				return home, err
			}
			if home.Videos, err = s.episodesWithRelease(ctx, withVideo); err != nil {
				return home, err
			}
		}
		if home.Schedule, err = s.scheduleBetween(ctx, from, to); err != nil {
			return home, err
		}
		genres, err := s.q.PublishedGenres(ctx)
		if err != nil {
			return home, err
		}
		home.Genres = make([]Genre, len(genres))
		for i, g := range genres {
			home.Genres[i] = Genre{ID: g.ID, Name: g.Name, ReleasesCount: g.ReleasesCount, Poster: g.Poster}
		}
		franchises, err := s.q.Franchises(ctx)
		if err != nil {
			return home, err
		}
		home.Franchises = make([]Franchise, len(franchises))
		for i, f := range franchises {
			home.Franchises[i] = Franchise{Name: f.Name, Poster: f.Poster, FirstYear: f.FirstYear, LastYear: f.LastYear,
				ReleasesCount: f.ReleasesCount, EpisodesCount: f.EpisodesCount}
		}
		return home, nil
	})
}

func (s *Service) scheduleBetween(ctx context.Context, from, to time.Time) ([]ScheduleEntry, error) {
	rows, err := s.q.ScheduleBetween(ctx, animedb.ScheduleBetweenParams{FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, err
	}
	list := make([]scheduleRow, len(rows))
	for i, r := range rows {
		list[i] = scheduleRow{r.AnimeScheduleEntry, r.AnimeRelease}
	}
	return s.scheduleWithRelease(ctx, list)
}

// Schedule — записи расписания за промежуток («Вчера / Сегодня / Завтра»).
func (s *Service) Schedule(ctx context.Context, from, to time.Time) ([]ScheduleEntry, error) {
	key := fmt.Sprintf("schedule:%d:%d", from.UnixMilli(), to.UnixMilli())
	return cache.Load(ctx, s.cache, key, func() ([]ScheduleEntry, error) { return s.scheduleBetween(ctx, from, to) })
}

// Release — опубликованный релиз со всеми сериями и расписанием; nil — нет такого.
func (s *Service) Release(ctx context.Context, id int) (*Release, error) {
	return cache.Load(ctx, s.cache, "release:"+strconv.Itoa(id), func() (*Release, error) {
		row, err := s.q.Release(ctx, id)
		if db.IsNoRows(err) || (err == nil && !row.IsPublished) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return s.fullRelease(ctx, row)
	})
}

func (s *Service) fullRelease(ctx context.Context, row animedb.AnimeRelease) (*Release, error) {
	cards, err := s.cards(ctx, []animedb.AnimeRelease{row})
	if err != nil {
		return nil, err
	}
	release := cards[0]
	episodes, err := s.q.ReleaseEpisodes(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	release.Episodes = make([]Episode, len(episodes))
	for i, e := range episodes {
		release.Episodes[i] = s.public(episodeFrom(e))
	}
	if release.WatchLinks, err = s.watchLinks(ctx, row.ID); err != nil {
		return nil, err
	}
	schedule, err := s.q.ReleaseSchedule(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if len(schedule) > 0 {
		next := scheduleFrom(schedule[0])
		release.NextEpisode = &next
	}
	return &release, nil
}

// CatalogFilter — поиск и фильтры страницы «Все аниме».
type CatalogFilter struct {
	Search    *string
	GenreID   *int
	Year      *int
	Type      *string
	Status    *string
	Franchise *string
}

// Catalog — опубликованные релизы с поиском, фильтрами и сортировкой (new — по году, title — по названию).
func (s *Service) Catalog(ctx context.Context, f CatalogFilter, sort *string, limit, offset *int) (ReleasePage, error) {
	params := animedb.CatalogParams{
		Search:    escapeLike(text(f.Search, 100)),
		Franchise: text(f.Franchise, 120),
		GenreID:   f.GenreID,
		Year:      f.Year,
		ByTitle:   sort != nil && *sort == "title",
		Take:      clampLimit(limit, 24),
		Skip:      clampOffset(offset),
	}
	if f.Type != nil && *f.Type != "" {
		t, err := oneOf(*f.Type, ReleaseTypes, "type")
		if err != nil {
			return ReleasePage{}, err
		}
		params.Type = t
	}
	if f.Status != nil && *f.Status != "" {
		st, err := oneOf(*f.Status, Statuses, "status")
		if err != nil {
			return ReleasePage{}, err
		}
		params.Status = st
	}
	params.Hits, params.Indexed = s.finder.Hits(ctx, searchindex.Anime, params.Search)
	// Ответы индекса и поиска по подстроке кэшируются раздельно: они могут различаться
	key := fmt.Sprintf("catalog:%s|%v|%s|%v|%v|%s|%s|%v|%d|%d", params.Search, params.Indexed, params.Franchise,
		deref(params.GenreID), deref(params.Year), params.Type, params.Status, params.ByTitle, params.Take, params.Skip)
	return cache.Load(ctx, s.cache, key, func() (ReleasePage, error) {
		rows, err := s.q.Catalog(ctx, params)
		if err != nil {
			return ReleasePage{}, err
		}
		items, err := s.cards(ctx, rows)
		if err != nil {
			return ReleasePage{}, err
		}
		total, err := s.q.CatalogCount(ctx, animedb.CatalogCountParams{
			Franchise: params.Franchise, Search: params.Search, Indexed: params.Indexed, Hits: params.Hits,
			GenreID: params.GenreID, Year: params.Year,
			Type: params.Type, Status: params.Status,
		})
		return ReleasePage{Items: items, Total: total}, err
	})
}

// Filters — значения фильтров, которые реально есть у опубликованных релизов.
func (s *Service) Filters(ctx context.Context) (Filters, error) {
	return cache.Load(ctx, s.cache, "filters", func() (Filters, error) {
		years, err := s.q.CatalogYears(ctx)
		if err != nil {
			return Filters{}, err
		}
		genres, err := s.q.PublishedGenres(ctx)
		if err != nil {
			return Filters{}, err
		}
		list := make([]Genre, len(genres))
		for i, g := range genres {
			list[i] = Genre{ID: g.ID, Name: g.Name, ReleasesCount: g.ReleasesCount}
		}
		return Filters{Years: years, Types: ReleaseTypes, Genres: list}, nil
	})
}

// ---------- Прогресс просмотра ----------

type progressRow struct {
	progress animedb.AnimeWatchProgress
	release  animedb.AnimeRelease
	episode  animedb.AnimeEpisode
}

func (s *Service) progressViews(ctx context.Context, rows []progressRow) ([]WatchProgress, error) {
	releases := make([]animedb.AnimeRelease, len(rows))
	for i, r := range rows {
		releases[i] = r.release
	}
	byID, err := s.releasesByID(ctx, releases)
	if err != nil {
		return nil, err
	}
	views := make([]WatchProgress, len(rows))
	for i, r := range rows {
		release := byID[r.release.ID]
		episode := s.public(episodeFrom(r.episode))
		episode.Release = release
		views[i] = WatchProgress{Release: release, Episode: &episode, Position: r.progress.Position,
			Duration: r.progress.Duration, Completed: r.progress.Completed, UpdatedAt: r.progress.UpdatedAt}
	}
	return views, nil
}

// ContinueWatching — «Продолжить просмотр»: по записи на релиз, свежие сверху. Гостю — пусто.
func (s *Service) ContinueWatching(ctx context.Context, limit *int) ([]WatchProgress, error) {
	userID := s.users.OptionalID(ctx)
	if userID == 0 {
		return []WatchProgress{}, nil
	}
	rows, err := s.q.ContinueWatching(ctx, animedb.ContinueWatchingParams{UserId: userID, Take: clampLimit(limit, 20)})
	if err != nil {
		return nil, err
	}
	list := make([]progressRow, len(rows))
	for i, r := range rows {
		list[i] = progressRow{r.AnimeWatchProgress, r.AnimeRelease, r.AnimeEpisode}
	}
	return s.progressViews(ctx, list)
}

// WatchProgress — где пользователь остановился в релизе; nil — не смотрел или гость.
func (s *Service) WatchProgress(ctx context.Context, releaseID int) (*WatchProgress, error) {
	userID := s.users.OptionalID(ctx)
	if userID == 0 {
		return nil, nil
	}
	return s.progressFor(ctx, userID, releaseID)
}

func (s *Service) progressFor(ctx context.Context, userID, releaseID int) (*WatchProgress, error) {
	row, err := s.q.WatchProgress(ctx, animedb.WatchProgressParams{UserId: userID, ReleaseId: releaseID})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	views, err := s.progressViews(ctx, []progressRow{{row.AnimeWatchProgress, row.AnimeRelease, row.AnimeEpisode}})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ProgressInput — позиция просмотра серии.
type ProgressInput struct {
	ReleaseID, EpisodeID int
	Position, Duration   float64
}

// SaveProgress запоминает, где пользователь остановился. Одна запись на релиз.
func (s *Service) SaveProgress(ctx context.Context, in ProgressInput) (*WatchProgress, error) {
	if err := s.requirePlayback(); err != nil {
		return nil, err
	}
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(in.Position) || math.IsInf(in.Position, 0) || in.Position < 0 {
		return nil, apperr.New("Некорректная позиция просмотра")
	}
	if math.IsNaN(in.Duration) || math.IsInf(in.Duration, 0) || in.Duration < 0 {
		return nil, apperr.New("Некорректная длительность серии")
	}
	// Серия должна принадлежать релизу: иначе в «Продолжить просмотр» попадёт чужая серия
	ok, err := s.q.EpisodeInRelease(ctx, animedb.EpisodeInReleaseParams{ID: in.EpisodeID, ReleaseId: in.ReleaseID})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.New("Серия не найдена")
	}
	err = s.q.UpsertWatchProgress(ctx, animedb.UpsertWatchProgressParams{
		UserId: sess.ID, ReleaseId: in.ReleaseID, EpisodeId: in.EpisodeID, Position: in.Position,
		Duration: in.Duration, Completed: in.Duration > 0 && in.Position >= in.Duration-5, UpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}
	s.markWatching(ctx, sess.ID, in.ReleaseID)
	return s.progressFor(ctx, sess.ID, in.ReleaseID)
}

// ---------- Админка: списки ----------

func (s *Service) AdminReleases(ctx context.Context, search *string, limit, offset *int) ([]Release, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.AdminReleases(ctx, animedb.AdminReleasesParams{Search: escapeLike(text(search, 100)), Skip: clampOffset(offset), Take: clampLimit(limit, 30)})
	if err != nil {
		return nil, err
	}
	return s.cards(ctx, rows)
}

func (s *Service) AdminSchedule(ctx context.Context, limit *int) ([]ScheduleEntry, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.AdminSchedule(ctx, clampLimit(limit, 200))
	if err != nil {
		return nil, err
	}
	list := make([]scheduleRow, len(rows))
	for i, r := range rows {
		list[i] = scheduleRow{r.AnimeScheduleEntry, r.AnimeRelease}
	}
	return s.scheduleWithRelease(ctx, list)
}

func (s *Service) AdminGenres(ctx context.Context) ([]Genre, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.AllGenres(ctx)
	if err != nil {
		return nil, err
	}
	genres := make([]Genre, len(rows))
	for i, g := range rows {
		genres[i] = Genre{ID: g.ID, Name: g.Name, ReleasesCount: g.ReleasesCount}
	}
	return genres, nil
}

// AdminEpisodes — серии релиза, включая черновики.
func (s *Service) AdminEpisodes(ctx context.Context, releaseID int) ([]Episode, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	row, err := s.q.Release(ctx, releaseID)
	if db.IsNoRows(err) {
		return nil, apperr.New("Релиз не найден")
	}
	if err != nil {
		return nil, err
	}
	cards, err := s.cards(ctx, []animedb.AnimeRelease{row})
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ReleaseEpisodes(ctx, releaseID)
	if err != nil {
		return nil, err
	}
	episodes := make([]Episode, len(rows))
	for i, e := range rows {
		episodes[i] = episodeFrom(e)
		episodes[i].Release = &cards[0]
	}
	return episodes, nil
}

// ---------- Админка: релизы ----------

// ReleaseInput — форма релиза. Poster/Preview — новые картинки (nil — оставить прежние).
type ReleaseInput struct {
	ID            *int
	Title         string
	OriginalTitle *string
	Description   *string
	Year          int
	Season        string
	Type          string
	AgeRating     string
	Status        string
	Franchise     *string
	IsPublished   *bool
	Genres        []string
	Poster        io.Reader
	Preview       io.Reader
}

// SaveRelease создаёт или изменяет релиз. Постер обязателен только при создании.
func (s *Service) SaveRelease(ctx context.Context, in ReleaseInput) (*Release, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	title := text(&in.Title, 200)
	if title == "" {
		return nil, apperr.New("Укажите название релиза")
	}
	if in.Year < 1900 || in.Year > 2100 {
		return nil, apperr.New("Год должен быть от 1900 до 2100")
	}
	for _, check := range []struct {
		value   string
		allowed []string
		field   string
	}{{in.Season, Seasons, "season"}, {in.Type, ReleaseTypes, "type"}, {in.AgeRating, AgeRatings, "ageRating"}, {in.Status, Statuses, "status"}} {
		if _, err := oneOf(check.value, check.allowed, check.field); err != nil {
			return nil, err
		}
	}
	var existing *animedb.AnimeRelease
	if in.ID != nil {
		row, err := s.q.Release(ctx, *in.ID)
		if db.IsNoRows(err) {
			return nil, apperr.New("Релиз не найден")
		}
		if err != nil {
			return nil, err
		}
		existing = &row
	}
	if existing == nil && in.Poster == nil {
		return nil, apperr.New("Загрузите постер")
	}
	published := true
	if in.IsPublished != nil {
		published = *in.IsPublished
	}
	// Картинки сохраняются до записи в базу; при ошибке новые файлы удаляются
	var poster, preview *string
	discard := func() {
		for _, p := range []*string{poster, preview} {
			if p != nil {
				s.removeImageIfUnused(context.WithoutCancel(ctx), *p)
			}
		}
	}
	if in.Poster != nil {
		path, err := s.saveImage(ctx, in.Poster, "posters")
		if err != nil {
			return nil, err
		}
		poster = &path
	}
	if in.Preview != nil {
		path, err := s.saveImage(ctx, in.Preview, "previews")
		if err != nil {
			discard()
			return nil, err
		}
		preview = &path
	}

	var saved animedb.AnimeRelease
	err := db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if existing != nil {
			saved, err = q.UpdateRelease(ctx, animedb.UpdateReleaseParams{
				ID: existing.ID, Title: title, OriginalTitle: text(in.OriginalTitle, 200), Description: text(in.Description, 5000),
				Year: in.Year, Season: in.Season, Type: in.Type, AgeRating: in.AgeRating, Status: in.Status,
				Franchise: text(in.Franchise, 120), IsPublished: published, UpdatedAt: time.Now().UTC(),
				Poster: poster, Preview: preview,
			})
		} else {
			saved, err = q.InsertRelease(ctx, animedb.InsertReleaseParams{
				Title: title, OriginalTitle: text(in.OriginalTitle, 200), Description: text(in.Description, 5000),
				Year: in.Year, Season: in.Season, Type: in.Type, AgeRating: in.AgeRating, Status: in.Status,
				Franchise: text(in.Franchise, 120), IsPublished: published, UpdatedAt: time.Now().UTC(),
				Poster: *poster, Preview: derefStr(preview),
			})
		}
		if err != nil {
			return err
		}
		return setGenres(ctx, q, saved.ID, in.Genres)
	})
	if err != nil {
		discard()
		return nil, err
	}
	// Старые картинки убираем после записи: при ошибке файлы остаются рабочими
	if existing != nil && poster != nil && existing.Poster != *poster {
		s.removeImageIfUnused(ctx, existing.Poster)
	}
	if existing != nil && preview != nil && existing.Preview != *preview {
		s.removeImageIfUnused(ctx, existing.Preview)
	}
	s.cache.Invalidate(ctx)
	cards, err := s.cards(ctx, []animedb.AnimeRelease{saved})
	if err != nil {
		return nil, err
	}
	return &cards[0], nil
}

// setGenres связывает релиз с жанрами по названиям. Регистр не важен: «Экшен» и «экшен» — один жанр.
func setGenres(ctx context.Context, q *animedb.Queries, releaseID int, names []string) error {
	if err := q.ClearReleaseGenres(ctx, releaseID); err != nil {
		return err
	}
	seen := map[string]bool{}
	count := 0
	for _, raw := range names {
		name := text(&raw, 40)
		key := strings.ToLower(name)
		if name == "" || seen[key] || count == 12 {
			continue
		}
		seen[key] = true
		count++
		id, err := q.GenreByName(ctx, name)
		if db.IsNoRows(err) {
			id, err = q.InsertGenre(ctx, name)
		}
		if err != nil {
			return err
		}
		if err := q.LinkReleaseGenre(ctx, animedb.LinkReleaseGenreParams{GenreID: id, ReleaseID: releaseID}); err != nil {
			return err
		}
	}
	return nil
}

// DeleteRelease удаляет релиз вместе с сериями, расписанием и файлами.
func (s *Service) DeleteRelease(ctx context.Context, id int) (bool, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return false, err
	}
	release, err := s.q.Release(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Релиз не найден")
	}
	if err != nil {
		return false, err
	}
	episodes, err := s.q.ReleaseEpisodes(ctx, id)
	if err != nil {
		return false, err
	}
	if err := s.q.DeleteRelease(ctx, id); err != nil {
		return false, err
	}
	s.cache.Invalidate(ctx)
	s.removeImageIfUnused(ctx, release.Poster)
	s.removeImageIfUnused(ctx, release.Preview)
	for _, e := range episodes {
		s.files.removeVideo(e.Video)
		s.files.removeVideo(e.VideoAv1)
		s.files.removeHLS(e.Hls)
		s.removeImageIfUnused(ctx, e.Preview)
	}
	return true, nil
}

// removeImageIfUnused — картинка удаляется, только если её больше не использует другой релиз или серия:
// одинаковые картинки — общие файлы (имя — хеш содержимого).
func (s *Service) removeImageIfUnused(ctx context.Context, image string) {
	if image == "" {
		return
	}
	if used, err := s.q.ReleaseUsesImage(context.WithoutCancel(ctx), image); err != nil || used {
		return
	}
	s.files.removeImage(image)
}

// ---------- Админка: серии ----------

// EpisodeInput — форма серии. VideoFile — путь загрузки из /uploads/anime/video;
// Video — файл прямо в запросе (для небольших роликов).
type EpisodeInput struct {
	ID          *int
	ReleaseID   int
	Number      int
	Title       *string
	Description *string
	Duration    *string
	PublishedAt *time.Time
	VideoFile   *string
	Video       io.Reader
	VideoName   string
	Preview     io.Reader
}

var durationPattern = regexp.MustCompile(`^\d{1,3}:[0-5]\d$`)

// SaveEpisode добавляет или изменяет серию. Вышедшая серия убирается из расписания.
func (s *Service) SaveEpisode(ctx context.Context, in EpisodeInput) (*Episode, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	releaseRow, err := s.q.Release(ctx, in.ReleaseID)
	if db.IsNoRows(err) {
		return nil, apperr.New("Релиз не найден")
	}
	if err != nil {
		return nil, err
	}
	if in.Number < 1 || in.Number > 9999 {
		return nil, apperr.New("Номер серии должен быть от 1")
	}
	duration := text(in.Duration, 10)
	if duration != "" && !durationPattern.MatchString(duration) {
		return nil, apperr.New("Длительность укажите как «24:00»")
	}
	var existing *animedb.AnimeEpisode
	if in.ID != nil {
		e, err := s.q.Episode(ctx, *in.ID)
		if db.IsNoRows(err) {
			return nil, apperr.New("Серия не найдена")
		}
		if err != nil {
			return nil, err
		}
		existing = &e
	}
	hasFile := in.VideoFile != nil && strings.TrimSpace(*in.VideoFile) != ""
	if existing == nil && in.Video == nil && !hasFile {
		return nil, apperr.New("Загрузите видео серии")
	}
	if in.Video != nil && hasFile {
		return nil, apperr.New("Выберите один видеофайл")
	}
	if id, err := s.q.EpisodeIDByNumber(ctx, animedb.EpisodeIDByNumberParams{ReleaseId: in.ReleaseID, Number: in.Number}); err == nil && (existing == nil || id != existing.ID) {
		return nil, apperr.New("Серия с таким номером уже есть")
	} else if err != nil && !db.IsNoRows(err) {
		return nil, err
	}

	// Большие серии приходят уже загруженными: остаётся проверить путь и перенести файл на ключ серии
	var video *Video
	switch {
	case in.Video != nil:
		incoming, err := s.files.SaveIncoming(ctx, in.Video, in.VideoName)
		if err != nil {
			return nil, uploadError(err)
		}
		v, err := s.files.Accept(ctx, incoming.File, in.ReleaseID, in.Number)
		if err != nil {
			s.files.Discard(incoming.File)
			return nil, err
		}
		video = &v
	case hasFile:
		v, err := s.files.Accept(ctx, *in.VideoFile, in.ReleaseID, in.Number)
		if err != nil {
			return nil, err
		}
		video = &v
	}
	if duration == "" && video != nil {
		duration = media.FormatDuration(video.Duration)
	}
	var preview *string
	if in.Preview != nil {
		path, err := s.saveImage(ctx, in.Preview, "previews")
		if err != nil {
			if video != nil {
				s.files.removeVideo(video.File)
			}
			return nil, err
		}
		preview = &path
	}
	publishedAt := time.Now().UTC()
	if in.PublishedAt != nil {
		publishedAt = in.PublishedAt.UTC()
	}

	var saved animedb.AnimeEpisode
	if existing != nil {
		params := animedb.UpdateEpisodeParams{
			ID: existing.ID, ReleaseID: in.ReleaseID, Number: in.Number, Title: text(in.Title, 200),
			Description: text(in.Description, 2000), Duration: duration, PublishedAt: publishedAt,
		}
		if video != nil {
			params.Video = &video.File
		}
		params.Preview = preview
		saved, err = s.q.UpdateEpisode(ctx, params)
	} else {
		saved, err = s.q.InsertEpisode(ctx, animedb.InsertEpisodeParams{
			ReleaseID: in.ReleaseID, Number: in.Number, Title: text(in.Title, 200), Description: text(in.Description, 2000),
			Duration: duration, PublishedAt: publishedAt, Video: video.File, Preview: derefStr(preview),
		})
	}
	if err != nil {
		// Файл перенесён до записи в базу: при ошибке он никому не нужен
		if video != nil {
			s.files.removeVideo(video.File)
		}
		if preview != nil {
			s.removeImageIfUnused(ctx, *preview)
		}
		return nil, err
	}
	if err := s.q.DeleteEpisodeSchedule(ctx, animedb.DeleteEpisodeScheduleParams{ReleaseId: in.ReleaseID, EpisodeNumber: in.Number}); err != nil {
		return nil, err
	}
	if video != nil && existing != nil {
		if existing.Video != video.File {
			s.files.removeVideo(existing.Video)
		}
		s.files.removeVideo(existing.VideoAv1)
		s.files.removeHLS(existing.Hls)
	}
	if preview != nil && existing != nil && existing.Preview != "" && existing.Preview != *preview {
		s.removeImageIfUnused(ctx, existing.Preview)
	}
	if video != nil {
		s.transcoder.Nudge()
	}
	s.cache.Invalidate(ctx)
	if existing == nil || existing.Video == "" {
		if sess, err := s.users.Current(ctx); err == nil {
			s.notifyEpisode(ctx, sess.ID, releaseRow, saved)
		}
	}

	cards, err := s.cards(ctx, []animedb.AnimeRelease{releaseRow})
	if err != nil {
		return nil, err
	}
	episode := episodeFrom(saved)
	episode.Release = &cards[0]
	return &episode, nil
}

func (s *Service) DeleteEpisode(ctx context.Context, id int) (bool, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return false, err
	}
	e, err := s.q.Episode(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Серия не найдена")
	}
	if err != nil {
		return false, err
	}
	if err := s.q.DeleteEpisode(ctx, id); err != nil {
		return false, err
	}
	s.cache.Invalidate(ctx)
	s.files.removeVideo(e.Video)
	s.files.removeVideo(e.VideoAv1)
	s.files.removeHLS(e.Hls)
	s.removeImageIfUnused(ctx, e.Preview)
	return true, nil
}

// ---------- Админка: расписание и жанры ----------

// SaveSchedule планирует выход серии. Повторная запись для той же серии заменяет дату.
func (s *Service) SaveSchedule(ctx context.Context, releaseID, episodeNumber int, airAt time.Time) (*ScheduleEntry, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	release, err := s.q.Release(ctx, releaseID)
	if db.IsNoRows(err) {
		return nil, apperr.New("Релиз не найден")
	}
	if err != nil {
		return nil, err
	}
	if episodeNumber < 1 || episodeNumber > 9999 {
		return nil, apperr.New("Номер серии должен быть от 1")
	}
	row, err := s.q.UpsertSchedule(ctx, animedb.UpsertScheduleParams{ReleaseId: releaseID, EpisodeNumber: episodeNumber, AirAt: airAt.UTC()})
	if err != nil {
		return nil, err
	}
	s.cache.Invalidate(ctx)
	entries, err := s.scheduleWithRelease(ctx, []scheduleRow{{row, release}})
	if err != nil {
		return nil, err
	}
	return &entries[0], nil
}

func (s *Service) DeleteSchedule(ctx context.Context, id int) (bool, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return false, err
	}
	exists, err := s.q.ScheduleExists(ctx, id)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, apperr.New("Запись расписания не найдена")
	}
	if err := s.q.DeleteSchedule(ctx, id); err != nil {
		return false, err
	}
	s.cache.Invalidate(ctx)
	return true, nil
}

// DeleteGenre — жанр удаляется, только когда его не использует ни один релиз.
func (s *Service) DeleteGenre(ctx context.Context, id int) (bool, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return false, err
	}
	exists, err := s.q.GenreExists(ctx, id)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, apperr.New("Жанр не найден")
	}
	used, err := s.q.GenreUsage(ctx, id)
	if err != nil {
		return false, err
	}
	if used > 0 {
		return false, apperr.New("Жанр используется релизами")
	}
	if err := s.q.DeleteGenre(ctx, id); err != nil {
		return false, err
	}
	s.cache.Invalidate(ctx)
	return true, nil
}

// uploadError переводит ошибки загрузки в понятные человеку.
func uploadError(err error) error {
	if err == ErrTooLarge {
		return apperr.New(err.Error())
	}
	if rejected, ok := err.(*media.ErrRejected); ok {
		return apperr.New(rejected.Reason)
	}
	return err
}

func deref(v *int) any {
	if v == nil {
		return ""
	}
	return *v
}

// escapeLike экранирует % и _ в поиске: они должны искаться как обычные символы.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func derefStr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// SetSearch подключает полнотекстовый поиск.
func (s *Service) SetSearch(finder *searchindex.Service) { s.finder = finder }

// SitemapEntry — релиз в sitemap.xml.
type SitemapEntry struct {
	ID        int
	UpdatedAt time.Time
}

// Sitemap — опубликованные релизы для sitemap.xml.
func (s *Service) Sitemap(ctx context.Context) ([]SitemapEntry, error) {
	rows, err := s.q.SitemapReleases(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SitemapEntry, len(rows))
	for i, r := range rows {
		out[i] = SitemapEntry{ID: r.ID, UpdatedAt: r.UpdatedAt}
	}
	return out, nil
}
