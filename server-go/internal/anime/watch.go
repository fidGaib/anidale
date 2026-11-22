package anime

import (
	"context"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"anidale/internal/anime/animedb"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
)

// Просмотр серий на сайте и ссылки «Где смотреть».
//
// Пока на серии нет прав, просмотр выключен (ANIME_PLAYBACK не задан): каталог, списки, оценки и
// обсуждения работают, а пути к видео наружу не отдаются, совместный просмотр и прогресс не сохраняются.
// Посмотреть серию можно по ссылкам релиза на легальные площадки.

// WatchLink — ссылка «Где смотреть».
type WatchLink struct {
	Title string
	URL   string
}

// maxWatchLinks — ссылок у релиза не больше: это кнопки, а не каталог площадок.
const maxWatchLinks = 12

// ErrPlaybackOff — просмотр серий на сайте выключен.
var ErrPlaybackOff = apperr.New("Просмотр серий на сайте отключён — смотрите по ссылкам «Где смотреть»")

// SetPlayback включает просмотр серий на сайте.
func (s *Service) SetPlayback(on bool) { s.playback = on }

// Playback — можно ли смотреть серии на сайте.
func (s *Service) Playback() bool { return s != nil && s.playback }

func (s *Service) requirePlayback() error {
	if !s.playback {
		return ErrPlaybackOff
	}
	return nil
}

// public — серия для публичных страниц: при выключенном просмотре без путей к видео.
// Админка получает серии с путями (episodeFrom), чтобы видеть, что загружено.
func (s *Service) public(e Episode) Episode {
	if !s.playback {
		e.Video, e.VideoAv1, e.HLS = "", "", ""
	}
	return e
}

func (s *Service) watchLinks(ctx context.Context, releaseID int) ([]WatchLink, error) {
	rows, err := s.q.ReleaseWatchLinks(ctx, releaseID)
	if err != nil {
		return nil, err
	}
	links := make([]WatchLink, len(rows))
	for i, r := range rows {
		links[i] = WatchLink{Title: r.Title, URL: r.Url}
	}
	return links, nil
}

// cleanWatchLink проверяет ссылку: название до 60 символов, адрес — http(s) с доменом.
func cleanWatchLink(in WatchLink) (WatchLink, error) {
	title := strings.TrimSpace(in.Title)
	raw := strings.TrimSpace(in.URL)
	if title == "" {
		return in, apperr.New("Укажите название площадки")
	}
	if utf8.RuneCountInString(title) > 60 {
		return in, apperr.New("Название площадки — не длиннее 60 символов")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > 2000 {
		return in, apperr.New("Ссылка «" + title + "» должна начинаться с https://")
	}
	return WatchLink{Title: title, URL: u.String()}, nil
}

// AdminWatchLinks — ссылки релиза для админки (и у черновиков).
func (s *Service) AdminWatchLinks(ctx context.Context, releaseID int) ([]WatchLink, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.watchLinks(ctx, releaseID)
}

// SaveWatchLinks заменяет ссылки «Где смотреть» релиза целиком, в переданном порядке.
func (s *Service) SaveWatchLinks(ctx context.Context, releaseID int, links []WatchLink) ([]WatchLink, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if len(links) > maxWatchLinks {
		return nil, apperr.New("Не больше 12 ссылок на релиз")
	}
	clean := make([]WatchLink, len(links))
	for i, l := range links {
		var err error
		if clean[i], err = cleanWatchLink(l); err != nil {
			return nil, err
		}
	}
	if _, err := s.q.Release(ctx, releaseID); err != nil {
		if db.IsNoRows(err) {
			return nil, apperr.New("Релиз не найден")
		}
		return nil, err
	}
	err := db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeleteReleaseWatchLinks(ctx, releaseID); err != nil {
			return err
		}
		for i, l := range clean {
			if err := q.InsertWatchLink(ctx, animedb.InsertWatchLinkParams{ReleaseID: releaseID, Title: l.Title, Url: l.URL, Position: i}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.cache.Invalidate(ctx)
	return clean, nil
}
