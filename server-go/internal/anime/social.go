package anime

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"anidale/internal/anime/animedb"
	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
)

// Списки, оценки, комментарии к сериям, отметки опенинга и похожие релизы.
// Всё это зависит от пользователя или часто меняется, поэтому не кладётся в кэш релиза.

// ListStatuses — статусы списка; пустая строка — релиз только оценён.
var ListStatuses = []string{"watching", "planned", "completed", "dropped"}

const commentLength = 2000

// ListEntry — релиз в списке пользователя (тип AnimeListEntry).
type ListEntry struct {
	Release   *Release
	Status    string
	Score     *int
	UpdatedAt time.Time
}

// Rating — средняя оценка и сколько человек держат релиз в каждом списке (тип AnimeRating).
type Rating struct {
	Average   float64
	Votes     int
	Watching  int
	Planned   int
	Completed int
	Dropped   int
}

// ListCounts — сколько релизов в каждом списке пользователя (тип AnimeListCounts).
type ListCounts struct {
	Watching  int
	Planned   int
	Completed int
	Dropped   int
}

// EpisodeComment — комментарий под серией (тип AnimeEpisodeComment).
type EpisodeComment struct {
	ID        int
	EpisodeID int
	Text      string
	CreatedAt time.Time
	Author    content.Owner
}

// EpisodeNotifier сообщает подписчикам релиза о новой серии (модуль notify).
type EpisodeNotifier interface {
	NotifyEpisode(ctx context.Context, actorID, releaseID, episodeID int, text string, users []int)
}

// SetNotifier подключает уведомления о новых сериях.
func (s *Service) SetNotifier(n EpisodeNotifier) { s.notifier = n }

func scoreFrom(v *int16) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func entryFrom(e animedb.AnimeListEntry, release *Release) *ListEntry {
	return &ListEntry{Release: release, Status: e.Status, Score: scoreFrom(e.Score), UpdatedAt: e.UpdatedAt}
}

// MyListEntry — запись текущего пользователя о релизе; nil — гость или релиза нет в списках.
func (s *Service) MyListEntry(ctx context.Context, release *Release) (*ListEntry, error) {
	userID := s.users.OptionalID(ctx)
	if userID == 0 {
		return nil, nil
	}
	row, err := s.q.ListEntry(ctx, animedb.ListEntryParams{UserId: userID, ReleaseId: release.ID})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return entryFrom(row, release), nil
}

// ReleaseRating — средняя оценка и размер списков релиза.
func (s *Service) ReleaseRating(ctx context.Context, releaseID int) (*Rating, error) {
	r, err := s.q.ReleaseRating(ctx, releaseID)
	if err != nil {
		return nil, err
	}
	return &Rating{Average: math.Round(r.Average*10) / 10, Votes: r.Votes, Watching: r.Watching,
		Planned: r.Planned, Completed: r.Completed, Dropped: r.Dropped}, nil
}

// SaveListEntry ставит статус и оценку. Пустой статус без оценки убирает релиз из списков (вернётся nil).
func (s *Service) SaveListEntry(ctx context.Context, releaseID int, status string, score *int) (*ListEntry, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if status != "" && !slices.Contains(ListStatuses, status) {
		return nil, apperr.New("Недопустимый статус списка")
	}
	if score != nil && (*score < 1 || *score > 10) {
		return nil, apperr.New("Оценка — от 1 до 10")
	}
	release, err := s.Release(ctx, releaseID)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, apperr.New("Релиз не найден")
	}
	if status == "" && score == nil {
		return nil, s.q.DeleteListEntry(ctx, animedb.DeleteListEntryParams{UserId: sess.ID, ReleaseId: releaseID})
	}
	var dbScore *int16
	if score != nil {
		v := int16(*score)
		dbScore = &v
	}
	row, err := s.q.UpsertListEntry(ctx, animedb.UpsertListEntryParams{UserID: sess.ID, ReleaseID: releaseID, Status: status, Score: dbScore})
	if err != nil {
		return nil, err
	}
	return entryFrom(row, release), nil
}

// UserList — списки пользователя; пустой status — все списки сразу. Списки открыты всем.
func (s *Service) UserList(ctx context.Context, userID int, status *string, limit, offset *int) ([]ListEntry, error) {
	st := text(status, 20)
	if st != "" && !slices.Contains(ListStatuses, st) {
		return nil, apperr.New("Недопустимый статус списка")
	}
	rows, err := s.q.UserList(ctx, animedb.UserListParams{UserID: userID, Status: st, Take: clampLimit(limit, 30), Skip: clampOffset(offset)})
	if err != nil {
		return nil, err
	}
	releases := make([]animedb.AnimeRelease, len(rows))
	for i, r := range rows {
		releases[i] = r.AnimeRelease
	}
	cards, err := s.cards(ctx, releases)
	if err != nil {
		return nil, err
	}
	list := make([]ListEntry, len(rows))
	for i, r := range rows {
		list[i] = *entryFrom(r.AnimeListEntry, &cards[i])
	}
	return list, nil
}

func (s *Service) UserListCounts(ctx context.Context, userID int) (*ListCounts, error) {
	c, err := s.q.UserListCounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &ListCounts{Watching: c.Watching, Planned: c.Planned, Completed: c.Completed, Dropped: c.Dropped}, nil
}

// markWatching — начал смотреть: релиз попадает в «Смотрю». Сбой не мешает сохранить прогресс.
func (s *Service) markWatching(ctx context.Context, userID, releaseID int) {
	if err := s.q.MarkWatching(ctx, animedb.MarkWatchingParams{UserId: userID, ReleaseId: releaseID}); err != nil {
		s.log.Warn("не удалось отметить релиз как «Смотрю»", "err", err)
	}
}

// notifyEpisode — новая серия с видео: уведомить всех, у кого релиз в «Смотрю» или «Запланировано».
func (s *Service) notifyEpisode(ctx context.Context, actorID int, release animedb.AnimeRelease, episode animedb.AnimeEpisode) {
	if s.notifier == nil || !release.IsPublished || episode.Video == "" {
		return
	}
	users, err := s.q.ReleaseFollowers(ctx, release.ID)
	if err != nil {
		s.log.Error("не удалось найти подписчиков релиза", "release", release.ID, "err", err)
		return
	}
	if len(users) == 0 {
		return
	}
	text := fmt.Sprintf("%s — эпизод %d", release.Title, episode.Number)
	s.notifier.NotifyEpisode(context.WithoutCancel(ctx), actorID, release.ID, episode.ID, text, users)
}

// ---------- Похожие релизы ----------

// Similar — релизы с общими жанрами, сначала из той же франшизы.
func (s *Service) Similar(ctx context.Context, release *Release, limit int) ([]Release, error) {
	rows, err := s.q.SimilarReleases(ctx, animedb.SimilarReleasesParams{ID: release.ID, Franchise: release.Franchise, Take: min(max(limit, 1), 24)})
	if err != nil {
		return nil, err
	}
	return s.cards(ctx, rows)
}

// ---------- Комментарии к серии ----------

func commentFrom(id, episodeID int, text string, at time.Time, userID int, login, avatar string) EpisodeComment {
	return EpisodeComment{ID: id, EpisodeID: episodeID, Text: text, CreatedAt: at,
		Author: content.Owner{ID: userID, Login: login, Avatar: avatar}}
}

// EpisodeComments — комментарии серии, новые сверху; beforeId — подгрузка более старых.
func (s *Service) EpisodeComments(ctx context.Context, episodeID int, limit *int, beforeID *int) ([]EpisodeComment, error) {
	rows, err := s.q.EpisodeComments(ctx, animedb.EpisodeCommentsParams{EpisodeID: episodeID, BeforeID: beforeID, Take: clampLimit(limit, 30)})
	if err != nil {
		return nil, err
	}
	list := make([]EpisodeComment, len(rows))
	for i, r := range rows {
		list[i] = commentFrom(r.ID, r.EpisodeId, r.Text, r.CreatedAt, r.UserID, r.Login, r.Avatar)
	}
	return list, nil
}

func (s *Service) EpisodeCommentsCount(ctx context.Context, episodeID int) (int, error) {
	return s.q.EpisodeCommentsCount(ctx, episodeID)
}

func (s *Service) AddEpisodeComment(ctx context.Context, episodeID int, body string) (*EpisodeComment, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, apperr.New("Напишите комментарий")
	}
	if utf8.RuneCountInString(body) > commentLength {
		return nil, apperr.New(fmt.Sprintf("Комментарий длиннее %d символов", commentLength))
	}
	episode, err := s.q.Episode(ctx, episodeID)
	if db.IsNoRows(err) {
		return nil, apperr.New("Серия не найдена")
	}
	if err != nil {
		return nil, err
	}
	release, err := s.q.Release(ctx, episode.ReleaseId)
	if err != nil {
		return nil, err
	}
	if !release.IsPublished {
		return nil, apperr.New("Серия не найдена")
	}
	id, err := s.q.InsertEpisodeComment(ctx, animedb.InsertEpisodeCommentParams{EpisodeId: episodeID, UserId: sess.ID, Text: body})
	if err != nil {
		return nil, err
	}
	r, err := s.q.EpisodeComment(ctx, id)
	if err != nil {
		return nil, err
	}
	c := commentFrom(r.ID, r.EpisodeId, r.Text, r.CreatedAt, r.UserID, r.Login, r.Avatar)
	return &c, nil
}

// DeleteEpisodeComment — удалить может автор или администратор.
func (s *Service) DeleteEpisodeComment(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	author, err := s.q.EpisodeCommentAuthor(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Комментарий не найден")
	}
	if err != nil {
		return false, err
	}
	if author != sess.ID && !sess.IsAdmin() {
		return false, apperr.New("Нет доступа")
	}
	return true, s.q.DeleteEpisodeComment(ctx, id)
}

// ---------- Опенинг и эндинг ----------

// Marks — отметки серии в секундах; конец не больше начала — отметки нет.
type Marks struct {
	OpeningStart, OpeningEnd, EndingStart, EndingEnd float64
}

func validMark(start, end float64) bool {
	ok := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v < 24*3600 }
	return ok(start) && ok(end)
}

// SaveEpisodeMarks сохраняет отметки опенинга и эндинга (админка или автоопределение).
func (s *Service) SaveEpisodeMarks(ctx context.Context, episodeID int, m Marks) (*Episode, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.setMarks(ctx, episodeID, m)
}

func (s *Service) setMarks(ctx context.Context, episodeID int, m Marks) (*Episode, error) {
	if !validMark(m.OpeningStart, m.OpeningEnd) || !validMark(m.EndingStart, m.EndingEnd) {
		return nil, apperr.New("Некорректные отметки времени")
	}
	if m.OpeningEnd <= m.OpeningStart {
		m.OpeningStart, m.OpeningEnd = 0, 0
	}
	if m.EndingEnd <= m.EndingStart {
		m.EndingStart, m.EndingEnd = 0, 0
	}
	row, err := s.q.SetEpisodeMarks(ctx, animedb.SetEpisodeMarksParams{ID: episodeID, OpeningStart: m.OpeningStart,
		OpeningEnd: m.OpeningEnd, EndingStart: m.EndingStart, EndingEnd: m.EndingEnd})
	if db.IsNoRows(err) {
		return nil, apperr.New("Серия не найдена")
	}
	if err != nil {
		return nil, err
	}
	s.cache.Invalidate(ctx)
	e := episodeFrom(row)
	return &e, nil
}

// ---------- Автопоиск опенинга и эндинга ----------

// DetectMarks ищет опенинг и эндинг серии по звуку соседних сжатых серий того же релиза.
// Ставит отметки, только если их ещё нет (ручные правки админа не затираются), и заодно
// размечает ближайшего соседа, если у него пусто. Вызывается очередью сжатия после каждой серии.
func (s *Service) DetectMarks(ctx context.Context, episodeID int) {
	if s.images == nil {
		return
	}
	ep, err := s.q.Episode(ctx, episodeID)
	if err != nil {
		return
	}
	neighbours, err := s.q.ReadyNeighbours(ctx, animedb.ReadyNeighboursParams{ReleaseID: ep.ReleaseId, ID: ep.ID, Number: ep.Number})
	if err != nil || len(neighbours) == 0 {
		return
	}
	if unmarked(ep) {
		s.saveDetected(ctx, ep, s.findMarks(ctx, ep, neighbours))
	}
	if first := neighbours[0]; unmarked(first) {
		s.saveDetected(ctx, first, s.findMarks(ctx, first, []animedb.AnimeEpisode{ep}))
	}
}

func unmarked(e animedb.AnimeEpisode) bool {
	return e.OpeningEnd <= e.OpeningStart && e.EndingEnd <= e.EndingStart
}

// findMarks сравнивает серию с кандидатами по очереди, пока не найдутся и опенинг, и эндинг:
// бывает, что у соседней серии опенинг другой (спецвыпуск, другая версия песни), а с соседом
// через одну совпадает.
func (s *Service) findMarks(ctx context.Context, ep animedb.AnimeEpisode, candidates []animedb.AnimeEpisode) Marks {
	var m Marks
	for _, other := range candidates {
		if m.OpeningEnd > m.OpeningStart && m.EndingEnd > m.EndingStart {
			break
		}
		r, err := s.images.FindRepeats(ctx, ep.Video, other.Video)
		if err != nil {
			s.log.Warn("не удалось найти опенинг", "episode", ep.ID, "other", other.ID, "err", err)
			continue
		}
		if m.OpeningEnd <= m.OpeningStart && r.OpeningEnd > r.OpeningStart {
			m.OpeningStart, m.OpeningEnd = r.OpeningStart, r.OpeningEnd
		}
		if m.EndingEnd <= m.EndingStart && r.EndingEnd > r.EndingStart {
			m.EndingStart, m.EndingEnd = r.EndingStart, r.EndingEnd
		}
	}
	return m
}

func (s *Service) saveDetected(ctx context.Context, ep animedb.AnimeEpisode, m Marks) bool {
	if _, err := s.setMarks(ctx, ep.ID, m); err != nil {
		s.log.Warn("не удалось сохранить отметки серии", "episode", ep.ID, "err", err)
		return false
	}
	s.log.Info("отметки серии", "episode", ep.ID, "opening", fmt.Sprintf("%.0f–%.0f", m.OpeningStart, m.OpeningEnd),
		"ending", fmt.Sprintf("%.0f–%.0f", m.EndingStart, m.EndingEnd))
	return m.OpeningEnd > m.OpeningStart || m.EndingEnd > m.EndingStart
}

// DetectReleaseMarks — админка: заново найти опенинги и эндинги всех сжатых серий релиза
// (ручные отметки перезаписываются). Возвращает, сколько серий получили отметки.
func (s *Service) DetectReleaseMarks(ctx context.Context, releaseID int) (int, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return 0, err
	}
	if s.images == nil {
		return 0, apperr.New("Сервис media недоступен")
	}
	eps, err := s.q.ReleaseEpisodesReady(ctx, releaseID)
	if err != nil {
		return 0, err
	}
	if len(eps) < 2 {
		return 0, apperr.New("Нужно хотя бы две готовые серии: опенинг ищется по повтору звука")
	}
	marked := 0
	for i, ep := range eps {
		// Кандидаты — следующая, предыдущая и через одну серии
		var candidates []animedb.AnimeEpisode
		for _, j := range []int{i + 1, i - 1, i + 2, i - 2} {
			if j >= 0 && j < len(eps) {
				candidates = append(candidates, eps[j])
			}
		}
		if s.saveDetected(ctx, ep, s.findMarks(ctx, ep, candidates)) {
			marked++
		}
	}
	return marked, nil
}
