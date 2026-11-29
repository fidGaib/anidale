// Package story — истории: картинка с подписью, которая живёт сутки. Лента историй людей,
// истории сообществ, отметки просмотра и список зрителей для автора.
package story

import (
	"context"
	"io"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community"
	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/storage"
	"anidale/internal/realtime"
	"anidale/internal/story/storydb"
	"anidale/internal/user"
)

// Story — история (тип Story). Число зрителей видят только автор и редакция сообщества.
type Story struct {
	ID         int
	High       string
	Medium     string
	Small      string
	Text       string
	Date       time.Time
	ExpiresAt  time.Time
	Seen       bool
	ViewsCount *int
}

// Group — истории одного человека в ленте.
type Group struct {
	User    content.Owner
	Stories []Story
	AllSeen bool
	lastID  int
}

type Viewer struct {
	User content.Owner
	Date time.Time
}

var (
	errNotFound = apperr.New("История не найдена")
	errNoAccess = apperr.New("Нет доступа")
)

type Service struct {
	q           *storydb.Queries
	users       *user.Service
	communities *community.Access
	hub         *realtime.Hub
	files       *storage.Root
	images      *media.Client
	limiter     *ratelimit.Limiter
	log         *slog.Logger
}

// TTL — сколько живёт история.
const TTL = 24 * time.Hour

const maxText = 200

func NewService(pool *pgxpool.Pool, users *user.Service, communities *community.Access, hub *realtime.Hub,
	files *storage.Root, images *media.Client, limiter *ratelimit.Limiter, log *slog.Logger) *Service {
	return &Service{q: storydb.New(pool), users: users, communities: communities, hub: hub, files: files,
		images: images, limiter: limiter, log: log}
}

// cleanup удаляет истёкшие истории вместе с файлами. Вызывается при чтении: отдельный планировщик не нужен.
func (s *Service) cleanup(ctx context.Context) {
	expired, err := s.q.DeleteExpired(ctx, time.Now().UTC())
	if err != nil {
		s.log.Error("не удалось удалить истёкшие истории", "err", err)
		return
	}
	for _, st := range expired {
		s.removeFiles(ctx, st.High, st.Medium, st.Small)
	}
}

// removeFiles удаляет файлы истории, если они не нужны другой истории: одинаковые картинки — общие файлы.
// Если проверить не удалось, файл остаётся: лишний файл лучше пропавшей картинки.
func (s *Service) removeFiles(ctx context.Context, paths ...string) {
	ctx = context.WithoutCancel(ctx)
	for _, p := range paths {
		if p == "" {
			continue
		}
		if used, err := s.q.StoryFileUsed(ctx, p); err != nil || used {
			continue
		}
		s.files.Remove(p, ".webp")
	}
}

func story(id int, high, medium, small, text string, date, expires time.Time, seen bool, views *int) Story {
	return Story{ID: id, High: high, Medium: medium, Small: small, Text: text, Date: date, ExpiresAt: expires, Seen: seen, ViewsCount: views}
}

// Feed — ленты историй по людям: свои первыми, потом с непросмотренными, потом просмотренные; свежие выше.
func (s *Service) Feed(ctx context.Context) ([]Group, error) {
	s.cleanup(ctx)
	viewer := s.users.OptionalID(ctx)
	rows, err := s.q.FeedStories(ctx, storydb.FeedStoriesParams{Viewer: viewer, Now: time.Now().UTC()})
	if err != nil {
		return nil, err
	}
	groups := map[int]*Group{}
	var order []*Group
	for _, r := range rows {
		mine := viewer != 0 && viewer == r.UserId
		var views *int
		if mine {
			n := r.ViewsCount
			views = &n
		}
		g := groups[r.UserId]
		if g == nil {
			g = &Group{User: content.Owner{ID: r.UserId, Login: r.UserLogin, Avatar: r.UserAvatar}}
			groups[r.UserId] = g
			order = append(order, g)
		}
		g.Stories = append(g.Stories, story(r.ID, r.High, r.Medium, r.Small, r.Text, r.Date, r.ExpiresAt, mine || r.Viewed, views))
		g.lastID = r.ID
	}
	list := make([]Group, len(order))
	for i, g := range order {
		g.AllSeen = true
		for _, st := range g.Stories {
			g.AllSeen = g.AllSeen && st.Seen
		}
		list[i] = *g
	}
	rank := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	sort.SliceStable(list, func(i, j int) bool {
		x, y := list[i], list[j]
		if a, b := rank(x.User.ID == viewer), rank(y.User.ID == viewer); a != b {
			return a > b
		}
		if a, b := rank(x.AllSeen), rank(y.AllSeen); a != b {
			return a < b
		}
		return x.lastID > y.lastID
	})
	return list, nil
}

// Community — активные истории сообщества, старые первыми. Закрытое показывает их только участникам.
func (s *Service) Community(ctx context.Context, communityID int) ([]Story, error) {
	s.cleanup(ctx)
	viewer := s.users.OptionalID(ctx)
	if ok, err := s.communities.CanView(ctx, communityID, viewer); err != nil || !ok {
		return []Story{}, err
	}
	staff := false
	if viewer != 0 {
		var err error
		if staff, err = s.communities.CanManageContent(ctx, communityID, viewer); err != nil {
			return nil, err
		}
	}
	rows, err := s.q.CommunityStories(ctx, storydb.CommunityStoriesParams{Community: communityID, Viewer: viewer, Now: time.Now().UTC()})
	if err != nil {
		return nil, err
	}
	list := make([]Story, len(rows))
	for i, r := range rows {
		mine := viewer != 0 && viewer == r.UserId
		var views *int
		if mine || staff {
			n := r.ViewsCount
			views = &n
		}
		list[i] = story(r.ID, r.High, r.Medium, r.Small, r.Text, r.Date, r.ExpiresAt, mine || r.Viewed, views)
	}
	return list, nil
}

// Create — новая история на сутки. В сообщество добавляют администраторы и редакторы.
func (s *Service) Create(ctx context.Context, image io.Reader, contentType string, text *string, communityID *int) (*Story, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "upload", ratelimit.Upload, sess.ID); err != nil {
		return nil, err
	}
	if communityID != nil && *communityID == 0 {
		communityID = nil
	}
	if communityID != nil {
		if ok, err := s.communities.CanPublish(ctx, *communityID, sess.ID); err != nil || !ok {
			if err == nil {
				err = apperr.New("Добавлять истории в сообщество могут только администраторы и редакторы")
			}
			return nil, err
		}
	}
	if contentType != "" && !strings.HasPrefix(contentType, "image/") {
		return nil, apperr.New("В историю можно добавить только изображение")
	}
	clean := ""
	if text != nil {
		clean = strings.TrimSpace(*text)
		if r := []rune(clean); len(r) > maxText {
			clean = string(r[:maxText])
		}
	}
	img, err := s.images.SaveImage(ctx, image, "stories/", false)
	if err != nil {
		return nil, err
	}
	expires := time.Now().UTC().Add(TTL)
	row, err := s.q.InsertStory(ctx, storydb.InsertStoryParams{UserID: sess.ID, CommunityID: communityID, Medium: img.Medium,
		Small: img.Small, Vertical: img.Vertical, Type: img.Type, Text: clean, ExpiresAt: expires})
	if err != nil {
		s.removeFiles(ctx, img.Medium, img.Small)
		return nil, err
	}
	if communityID == nil {
		s.hub.ToAll(ctx, "newStory", map[string]any{"userId": sess.ID})
	}
	zero := 0
	st := story(row.ID, "", img.Medium, img.Small, clean, row.Date, expires, true, &zero)
	return &st, nil
}

// MarkViewed — отметка просмотра. Свои истории и повторные просмотры не считаются.
func (s *Service) MarkViewed(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	st, err := s.q.StoryRow(ctx, id)
	if db.IsNoRows(err) || (err == nil && !st.ExpiresAt.After(time.Now().UTC())) {
		return false, errNotFound
	}
	if err != nil {
		return false, err
	}
	if st.UserId == sess.ID {
		return true, nil
	}
	err = s.q.AddView(ctx, storydb.AddViewParams{StoryId: id, UserId: sess.ID})
	return err == nil, err
}

// manageable — историю может смотреть статистику и удалять её автор или редакция сообщества.
func (s *Service) manageable(ctx context.Context, id int) (storydb.StoryRowRow, int, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return storydb.StoryRowRow{}, 0, err
	}
	st, err := s.q.StoryRow(ctx, id)
	if db.IsNoRows(err) {
		return st, 0, errNotFound
	}
	if err != nil {
		return st, 0, err
	}
	if st.UserId == sess.ID {
		return st, sess.ID, nil
	}
	if st.CommunityId != nil {
		ok, err := s.communities.CanManageContent(ctx, *st.CommunityId, sess.ID)
		if err != nil {
			return st, 0, err
		}
		if ok {
			return st, sess.ID, nil
		}
	}
	return st, 0, errNoAccess
}

// Viewers — кто смотрел историю, новые просмотры сверху.
func (s *Service) Viewers(ctx context.Context, id int) ([]Viewer, error) {
	if _, _, err := s.manageable(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.q.Viewers(ctx, id)
	if err != nil {
		return nil, err
	}
	list := make([]Viewer, len(rows))
	for i, r := range rows {
		list[i] = Viewer{User: content.Owner{ID: r.ID, Login: r.Login, Avatar: r.Avatar}, Date: r.Date}
	}
	return list, nil
}

func (s *Service) Remove(ctx context.Context, id int) (bool, error) {
	st, userID, err := s.manageable(ctx, id)
	if err != nil {
		return false, err
	}
	if err := s.q.DeleteStory(ctx, id); err != nil {
		return false, err
	}
	s.removeFiles(ctx, st.High, st.Medium, st.Small)
	if st.CommunityId == nil {
		s.hub.ToAll(ctx, "storyRemoved", map[string]any{"userId": userID, "storyId": id})
	}
	return true, nil
}
