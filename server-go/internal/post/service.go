package post

import (
	platformstorage "anidale/internal/platform/storage"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community"
	"anidale/internal/content"
	"anidale/internal/notify"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/poll"
	"anidale/internal/post/postdb"
	"anidale/internal/privacy"
	"anidale/internal/realtime"
	searchindex "anidale/internal/search"
	"anidale/internal/user"
)

const (
	maxPage        = 50
	maxDescription = 2000
	maxComment     = 500
	maxViewIDs     = 50
)

// ReportReasons — допустимые причины жалобы.
var ReportReasons = []string{"spam", "abuse", "adult", "violence", "other"}

var errNotFound = apperr.New("Пост не найден")

type Service struct {
	// finder — полнотекстовый поиск (сервис search); nil или недоступен — поиск по подстроке
	finder      *searchindex.Service
	db          *pgxpool.Pool
	q           *postdb.Queries
	users       *user.Service
	communities *community.Access
	notify      *notify.Service
	limiter     *ratelimit.Limiter
	storage     *platformstorage.Root
	log         *slog.Logger
	attach      Attachments
	hub         *realtime.Hub
	// privacy — чёрный список и закрытые страницы; nil — без ограничений
	privacy *privacy.Service
	polls   *poll.Service
}

// SetPrivacy подключает правила приватности: кто видит записи, лайкает и комментирует.
func (s *Service) SetPrivacy(p *privacy.Service) { s.privacy = p }

// SetPolls подключает опросы: они создаются вместе с записью и показываются в ней.
func (s *Service) SetPolls(polls *poll.Service) { s.polls = polls }

// SetRealtime подключает рассылку событий: новые записи, счётчики лайков и комментариев.
func (s *Service) SetRealtime(hub *realtime.Hub) { s.hub = hub }

func NewService(pool *pgxpool.Pool, users *user.Service, communities *community.Access, notifications *notify.Service,
	limiter *ratelimit.Limiter, storageRoot *platformstorage.Root, attach Attachments, log *slog.Logger) *Service {
	return &Service{db: pool, q: postdb.New(pool), users: users, communities: communities, notify: notifications,
		limiter: limiter, storage: storageRoot, attach: attach, log: log}
}

// pageOf: защита от limit = 1000000 и отрицательных значений; page — номер страницы с нуля.
func pageOf(limit, page int) (take, skip int) {
	take = min(max(limit, 1), maxPage)
	return take, max(page, 0) * take
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// ---------- Сборка страницы ----------

// hydrate — записи по id в том же порядке со всем содержимым и личными признаками просматривающего.
// Личные записи закрытых для него страниц (и тех, кто его заблокировал) выпадают, репост такой
// записи показывается без исходника.
func (s *Service) hydrate(ctx context.Context, ids []int, viewer int) ([]Post, error) {
	posts, err := s.hydrateAll(ctx, ids, viewer)
	if err != nil || s.privacy == nil || len(posts) == 0 {
		return posts, err
	}
	var owners []int
	for _, p := range posts {
		if p.communityID == nil {
			owners = append(owners, p.owner)
		}
		if p.RepostOf != nil && p.RepostOf.User != nil {
			owners = append(owners, p.RepostOf.User.ID)
		}
	}
	hidden, err := s.privacy.Hidden(ctx, viewer, owners)
	if err != nil {
		return nil, err
	}
	visible := posts[:0]
	for _, p := range posts {
		if p.communityID == nil && hidden[p.owner] {
			continue
		}
		if p.RepostOf != nil && p.RepostOf.User != nil && hidden[p.RepostOf.User.ID] {
			p.RepostOf = nil
		}
		visible = append(visible, p)
	}
	return visible, nil
}

// hydrateAll — как hydrate, но без правил приватности (модерация видит всё).
func (s *Service) hydrateAll(ctx context.Context, ids []int, viewer int) ([]Post, error) {
	if len(ids) == 0 {
		return []Post{}, nil
	}
	rows, err := s.q.PostsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*Post, len(rows))
	var sourceIDs []int
	for _, r := range rows {
		p := &Post{
			ID: r.ID, Description: r.Description, Date: r.Date, EditedAt: r.EditedAt, Pinned: r.Pinned,
			Archived: r.Archived, Views: r.Views, RepostDeleted: r.RepostDeleted, ImageLayout: r.ImageLayout,
			User:   &content.Owner{ID: r.Owner, Login: r.OwnerLogin, Avatar: r.OwnerAvatar},
			Images: []content.Image{}, Videos: []content.Video{}, Music: []content.Music{},
			owner: r.Owner, repostOfID: r.RepostOfId, communityID: r.CommunityId,
		}
		if r.CommunityId != nil && r.CommunityName != nil {
			p.Community = &content.CommunityBrief{ID: *r.CommunityId, Name: *r.CommunityName, Avatar: deref(r.CommunityAvatar)}
		}
		if r.ArticleID != nil {
			p.Article = &content.ArticleCard{ID: *r.ArticleID, Title: deref(r.ArticleTitle), Cover: deref(r.ArticleCover),
				Excerpt: deref(r.ArticleExcerpt)}
		}
		if r.RepostOfId != nil {
			sourceIDs = append(sourceIDs, *r.RepostOfId)
		}
		byID[r.ID] = p
	}
	if err := s.attachMedia(ctx, ids, viewer, func(id int) (*[]content.Image, *[]content.Video, *[]content.Music) {
		p := byID[id]
		if p == nil {
			return nil, nil, nil
		}
		return &p.Images, &p.Videos, &p.Music
	}); err != nil {
		return nil, err
	}

	counts, err := s.q.PostCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range counts {
		if p := byID[c.ID]; p != nil {
			p.LikesCount, p.CommentsCount, p.RepostsCount = c.Likes, c.Comments, c.Reposts
		}
	}
	if viewer != 0 {
		flags, err := s.q.ViewerFlags(ctx, postdb.ViewerFlagsParams{Viewer: viewer, Ids: ids})
		if err != nil {
			return nil, err
		}
		for _, f := range flags {
			if p := byID[f.ID]; p != nil {
				p.Liked, p.Bookmarked = f.Liked, f.Bookmarked
			}
		}
	}
	mentions, err := s.mentionsOfPosts(ctx, append(slices.Clone(ids), sourceIDs...))
	if err != nil {
		return nil, err
	}
	for _, p := range byID {
		p.Mentions = orEmpty(mentions[p.ID])
	}
	if len(sourceIDs) > 0 {
		sources, err := s.sources(ctx, sourceIDs)
		if err != nil {
			return nil, err
		}
		for _, p := range byID {
			if p.repostOfID != nil {
				p.RepostOf = sources[*p.repostOfID]
				if p.RepostOf != nil {
					p.RepostOf.Mentions = orEmpty(mentions[p.RepostOf.ID])
				}
			}
		}
	}

	if err := s.attachPolls(ctx, ids, viewer, byID); err != nil {
		return nil, err
	}

	posts := make([]Post, 0, len(ids))
	for _, id := range ids {
		if p := byID[id]; p != nil {
			posts = append(posts, *p)
		}
	}
	return posts, nil
}

// attachMedia раскладывает картинки, видео и треки по записям.
func (s *Service) attachMedia(ctx context.Context, ids []int, viewer int,
	target func(id int) (*[]content.Image, *[]content.Video, *[]content.Music)) error {
	images, err := s.q.PostImages(ctx, postdb.PostImagesParams{Viewer: viewer, Ids: ids})
	if err != nil {
		return err
	}
	for _, i := range images {
		if list, _, _ := target(i.PostId); list != nil {
			postID := i.PostId
			*list = append(*list, content.Image{ID: i.ID, High: i.High, Medium: i.Medium, Small: i.Small,
				Vertical: i.Vertical, Type: i.Type, PostID: &postID, Date: i.Date, Saved: i.Saved,
				Original: i.Original, OriginalSize: i.OriginalSize, Width: i.Width, Height: i.Height})
		}
	}
	videos, err := s.q.PostVideos(ctx, postdb.PostVideosParams{Viewer: viewer, Ids: ids})
	if err != nil {
		return err
	}
	for _, v := range videos {
		if v.PostId == nil {
			continue
		}
		if _, list, _ := target(*v.PostId); list != nil {
			*list = append(*list, content.Video{ID: v.ID, Title: v.Title, File: v.File, FileAv1: v.FileAv1, Hls: v.Hls, Size: v.Size,
				Type: v.Type, Date: v.Date, PostID: v.PostId, Saved: v.Saved,
				User: content.Owner{ID: v.OwnerId, Login: v.OwnerLogin, Avatar: v.OwnerAvatar}})
		}
	}
	music, err := s.q.PostMusic(ctx, ids)
	if err != nil {
		return err
	}
	for _, m := range music {
		if m.PostId == nil {
			continue
		}
		if _, _, list := target(*m.PostId); list != nil {
			*list = append(*list, content.Music{ID: m.ID, Title: m.Title, Artist: m.Artist, File: m.File, Size: m.Size,
				Image: m.Image, Date: m.Date, User: &content.Owner{ID: m.Owner, Login: m.OwnerLogin, Avatar: m.OwnerAvatar}})
		}
	}
	return nil
}

// sources — исходные записи репостов: текст, автор, картинки и видео.
func (s *Service) sources(ctx context.Context, ids []int) (map[int]*RepostSource, error) {
	rows, err := s.q.PostsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make(map[int]*RepostSource, len(rows))
	for _, r := range rows {
		result[r.ID] = &RepostSource{ID: r.ID, Description: r.Description, Date: r.Date,
			User:   &content.Owner{ID: r.Owner, Login: r.OwnerLogin, Avatar: r.OwnerAvatar},
			Images: []content.Image{}, Videos: []content.Video{}, Mentions: []Mention{}}
	}
	err = s.attachMedia(ctx, ids, 0, func(id int) (*[]content.Image, *[]content.Video, *[]content.Music) {
		src := result[id]
		if src == nil {
			return nil, nil, nil
		}
		var discard []content.Music
		return &src.Images, &src.Videos, &discard
	})
	return result, err
}

// ---------- Видимость ----------

type access struct {
	postdb.PostAccessRow
	found bool
}

func (s *Service) access(ctx context.Context, id, viewer int) (access, error) {
	row, err := s.q.PostAccess(ctx, postdb.PostAccessParams{ID: id, Viewer: viewer})
	if db.IsNoRows(err) {
		return access{}, nil
	}
	return access{PostAccessRow: row, found: true}, err
}

// visible — видна ли запись: чужие архивные, предложенные (их видят автор и модераторы)
// и записи закрытых сообществ для посторонних скрыты.
func (a access) visible(viewer int) bool {
	if !a.found {
		return false
	}
	mine := viewer != 0 && a.Owner == viewer
	if a.Archived && !mine {
		return false
	}
	if a.Suggested && !mine && a.ViewerRole != community.RoleAdmin && a.ViewerRole != community.RoleModerator {
		return false
	}
	return !a.CommunityClosed || a.ViewerRole != ""
}

// seen — видна ли запись зрителю с учётом приватности страницы автора.
func (s *Service) seen(ctx context.Context, a access, viewer int) (bool, error) {
	if !a.visible(viewer) {
		return false, nil
	}
	if a.CommunityId != nil {
		return true, nil
	}
	return s.privacy.CanView(ctx, viewer, a.Owner)
}

// broadcast — событие о записи тем, кому она видна: запись личной закрытой страницы — автору и друзьям.
func (s *Service) broadcast(ctx context.Context, owner int, communityID *int, event string, data any) {
	if communityID != nil {
		s.hub.ToAll(ctx, event, data)
		return
	}
	aud, err := s.privacy.Audience(ctx, owner)
	if err != nil {
		s.log.Error("приватность: не удалось выбрать адресатов события", "event", event, "err", err)
		return
	}
	if aud.Everyone {
		s.hub.ToAllExcept(ctx, event, data, aud.Except...)
		return
	}
	s.hub.ToUsers(ctx, event, data, aud.Users...)
}

// canManage — править запись может автор, запись сообщества — ещё и его администраторы, редакторы и модераторы.
func (a access) canManage(userID int) bool {
	if a.Owner == userID {
		return true
	}
	return a.CommunityId != nil && (a.ViewerRole == community.RoleAdmin || a.ViewerRole == community.RoleEditor ||
		a.ViewerRole == community.RoleModerator)
}

// ---------- Списки ----------

// Feed — общая лента; search — поиск по тексту.
func (s *Service) Feed(ctx context.Context, limit, page int, search string) ([]Post, error) {
	take, skip := pageOf(limit, page)
	search = strings.TrimSpace(search)
	hits, indexed := s.finder.Hits(ctx, searchindex.Posts, search)
	ids, err := s.q.FeedIDs(ctx, postdb.FeedIDsParams{Search: search, Indexed: indexed, Hits: hits, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, ids, s.users.OptionalID(ctx))
}

// Wall — стена профиля: all, own (без репостов) или archive (только свой архив).
func (s *Service) Wall(ctx context.Context, owner, limit, page int, search, kind string) ([]Post, error) {
	viewer := s.users.OptionalID(ctx)
	if kind == "" {
		kind = WallAll
	}
	if !slices.Contains([]string{WallAll, WallOwn, WallArchive}, kind) {
		return nil, apperr.New("Неизвестный вид стены")
	}
	// Чужой архив не показываем: пустой ответ, а не ошибка, чтобы не выдавать наличие архива
	if kind == WallArchive && viewer != owner {
		return []Post{}, nil
	}
	take, skip := pageOf(limit, page)
	ids, err := s.q.WallIDs(ctx, postdb.WallIDsParams{Owner: owner, Archived: kind == WallArchive, OwnOnly: kind == WallOwn,
		Search: strings.TrimSpace(search), Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, ids, viewer)
}

// One — одна запись; nil, если её нет или она скрыта от просматривающего.
func (s *Service) One(ctx context.Context, id int) (*Post, error) {
	viewer := s.users.OptionalID(ctx)
	a, err := s.access(ctx, id, viewer)
	if err != nil || !a.visible(viewer) {
		return nil, err
	}
	posts, err := s.hydrate(ctx, []int{id}, viewer)
	if err != nil || len(posts) == 0 {
		return nil, err
	}
	return &posts[0], nil
}

// Bookmarks — закладки текущего пользователя, новые записи сверху.
func (s *Service) Bookmarks(ctx context.Context, limit, page int) ([]Post, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	take, skip := pageOf(limit, page)
	ids, err := s.q.BookmarkIDs(ctx, postdb.BookmarkIDsParams{Viewer: sess.ID, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, ids, sess.ID)
}

// ---------- Управление записью ----------

// manageable — запись есть и текущий пользователь вправе её менять.
func (s *Service) manageable(ctx context.Context, id int) (user.Session, access, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return sess, access{}, err
	}
	a, err := s.access(ctx, id, sess.ID)
	if err != nil {
		return sess, a, err
	}
	if !a.found {
		return sess, a, errNotFound
	}
	if !a.canManage(sess.ID) {
		return sess, a, apperr.New("Нет доступа")
	}
	return sess, a, nil
}

func (s *Service) Edit(ctx context.Context, id int, description string) (*Post, error) {
	if _, err := s.users.RequireVerified(ctx); err != nil {
		return nil, err
	}
	_, a, err := s.manageable(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.IsArticle {
		return nil, apperr.New("Статью можно править только в редакторе статей")
	}
	clean := strings.TrimSpace(description)
	if runes(clean) > maxDescription {
		return nil, apperr.New(fmt.Sprintf("Текст длиннее %d символов", maxDescription))
	}
	if clean == "" && a.Images == 0 && a.Videos == 0 && a.RepostOfId == nil && !s.hasPoll(ctx, id) {
		return nil, apperr.New("Пост не может быть пустым")
	}
	now := time.Now().UTC()
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.UpdateDescription(ctx, postdb.UpdateDescriptionParams{ID: id, Description: clean, EditedAt: &now}); err != nil {
			return err
		}
		return s.saveMarks(ctx, q, id, a.Owner, clean)
	})
	if err != nil {
		return nil, err
	}
	// Уведомляются только новые упоминания: кого уже уведомили, тот второй раз не получит
	s.notifyMentions(ctx, id)
	return s.One(ctx, id)
}

// Pin закрепляет запись; закреплённая одна — у человека на стене или у сообщества.
func (s *Service) Pin(ctx context.Context, id int, pinned bool) (bool, error) {
	sess, a, err := s.manageable(ctx, id)
	if err != nil {
		return false, err
	}
	if pinned && a.Archived {
		return false, apperr.New("Пост в архиве: сначала верните его")
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if pinned {
			var err error
			if a.CommunityId != nil {
				err = q.UnpinCommunityWall(ctx, a.CommunityId)
			} else {
				err = q.UnpinOwnerWall(ctx, sess.ID)
			}
			if err != nil {
				return err
			}
		}
		return q.SetPinned(ctx, postdb.SetPinnedParams{ID: id, Pinned: pinned})
	})
	return err == nil, err
}

func (s *Service) Archive(ctx context.Context, id int, archived bool) (bool, error) {
	if _, _, err := s.manageable(ctx, id); err != nil {
		return false, err
	}
	if err := s.q.SetArchived(ctx, postdb.SetArchivedParams{Archived: archived, ID: id}); err != nil {
		return false, err
	}
	if !archived {
		// Из архива запись снова видна: упомянутые, кому она была не видна, получают уведомление
		s.notifyMentions(ctx, id)
	}
	return true, nil
}

func (s *Service) Bookmark(ctx context.Context, id int, bookmarked bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	if !bookmarked {
		err = s.q.RemoveBookmark(ctx, postdb.RemoveBookmarkParams{UserId: sess.ID, PostId: id})
		return err == nil, err
	}
	if _, err := s.visiblePost(ctx, id, sess.ID); err != nil {
		return false, err
	}
	err = s.q.AddBookmark(ctx, postdb.AddBookmarkParams{UserId: sess.ID, PostId: id})
	return err == nil, err
}

func (s *Service) Report(ctx context.Context, id int, reason string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	if !slices.Contains(ReportReasons, reason) {
		return false, apperr.New("Выберите причину жалобы")
	}
	a, err := s.access(ctx, id, sess.ID)
	if err != nil {
		return false, err
	}
	if !a.found {
		return false, errNotFound
	}
	if a.Owner == sess.ID {
		return false, apperr.New("Нельзя пожаловаться на свой пост")
	}
	err = s.q.UpsertReport(ctx, postdb.UpsertReportParams{UserId: &sess.ID, PostId: id, Reason: reason})
	return err == nil, err
}

// Repost — репост на свою страницу. Репост репоста ссылается на исходную запись.
func (s *Service) Repost(ctx context.Context, id int, comment *string) (*Post, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	src, err := s.access(ctx, id, sess.ID)
	if err != nil {
		return nil, err
	}
	if ok, err := s.seen(ctx, src, sess.ID); err != nil || !ok {
		if err == nil {
			err = errNotFound
		}
		return nil, err
	}
	if src.RepostOfId == nil && src.RepostDeleted {
		return nil, apperr.New("Исходный пост удалён")
	}
	rootID, root := id, src
	if src.RepostOfId != nil {
		rootID = *src.RepostOfId
		if root, err = s.access(ctx, rootID, sess.ID); err != nil {
			return nil, err
		}
	}
	if ok, err := s.seen(ctx, root, sess.ID); err != nil || !ok {
		if err == nil {
			err = apperr.New("Исходный пост недоступен")
		}
		return nil, err
	}
	text := ""
	if comment != nil {
		text = strings.TrimSpace(*comment)
	}
	if runes(text) > maxDescription {
		return nil, apperr.New(fmt.Sprintf("Текст длиннее %d символов", maxDescription))
	}
	var newID int
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if newID, err = q.InsertRepost(ctx, postdb.InsertRepostParams{Owner: sess.ID, Description: text, RepostOfId: &rootID}); err != nil {
			return err
		}
		return s.saveMarks(ctx, q, newID, sess.ID, text)
	})
	if err != nil {
		return nil, err
	}
	s.notifyMentions(ctx, newID)
	post, err := s.One(ctx, newID)
	if err != nil {
		return nil, err
	}
	if post != nil {
		s.broadcast(ctx, sess.ID, nil, "newPost", map[string]any{"post": forAll(*post)})
	}
	s.notify.Notify(ctx, root.Owner, sess.ID, "repost", notify.Data{PostID: &rootID, Text: text})
	return post, nil
}

// View засчитывает просмотры: один человек — один просмотр, автор свои не накручивает.
// Возвращает актуальные счётчики всех видимых из запрошенных записей.
func (s *Service) View(ctx context.Context, ids []int) ([]Views, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	unique := []int{}
	for _, id := range ids {
		if !slices.Contains(unique, id) && len(unique) < maxViewIDs {
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return []Views{}, nil
	}
	posts, err := s.q.ViewablePosts(ctx, postdb.ViewablePostsParams{Ids: unique, Viewer: sess.ID})
	if err != nil {
		return nil, err
	}
	visible := make([]int, 0, len(posts))
	foreign := make([]int, 0, len(posts))
	for _, p := range posts {
		visible = append(visible, p.ID)
		if p.Owner != sess.ID {
			foreign = append(foreign, p.ID)
		}
	}
	if len(foreign) > 0 {
		slices.Sort(foreign)
		if err := s.q.CountViews(ctx, postdb.CountViewsParams{Viewer: sess.ID, Ids: foreign}); err != nil {
			return nil, err
		}
	}
	rows, err := s.q.PostViews(ctx, visible)
	if err != nil {
		return nil, err
	}
	views := make([]Views, len(rows))
	for i, r := range rows {
		views[i] = Views{ID: r.ID, Views: r.Views}
	}
	return views, nil
}

// Remove удаляет запись и её файлы. Репосты остаются с пометкой «исходный пост удалён».
func (s *Service) Remove(ctx context.Context, id int) (bool, error) {
	if _, _, err := s.manageable(ctx, id); err != nil {
		return false, err
	}
	return s.remove(ctx, id)
}

// RemoveForCommunity — удалить запись вместе с сообществом: права уже проверило сообщество.
func (s *Service) RemoveForCommunity(ctx context.Context, id int) error {
	_, err := s.remove(ctx, id)
	return err
}

// remove удаляет запись и файлы, которые больше никому не нужны. Права проверяет вызывающий.
func (s *Service) remove(ctx context.Context, id int) (bool, error) {
	images, err := s.q.ImagesOfPost(ctx, id)
	if err != nil {
		return false, err
	}
	videos, err := s.q.VideoFilesOfPost(ctx, &id)
	if err != nil {
		return false, err
	}
	tracks, err := s.q.MusicFilesOfPost(ctx, &id)
	if err != nil {
		return false, err
	}
	articleFiles, err := s.articleFiles(ctx, id)
	if err != nil {
		return false, err
	}
	// Картинку удаляем, только если её не использует другая запись (репост, копия)
	var orphanImages [][]string
	var originals []string
	for _, img := range images {
		used, err := s.q.ImageUsedElsewhere(ctx, postdb.ImageUsedElsewhereParams{Medium: img.Medium, PostId: id})
		if err != nil {
			return false, err
		}
		if !used {
			// Оригинал без сжатия — по пути из базы: искать <medium>-orig.* в бакете дольше и ненадёжно
			orphanImages = append(orphanImages, []string{img.High, img.Medium, img.Small})
			if img.Original != "" {
				originals = append(originals, img.Original)
			}
		}
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeletePostImages(ctx, id); err != nil {
			return err
		}
		if err := q.MarkRepostsDeleted(ctx, &id); err != nil {
			return err
		}
		return q.DeletePost(ctx, id)
	})
	if err != nil {
		return false, err
	}
	// Одинаковая картинка в двух статьях — один файл: удаляем, только если другим статьям она не нужна
	for _, f := range articleFiles {
		if f == "" {
			continue
		}
		if used, err := s.q.ArticleImageUsed(context.WithoutCancel(ctx), f); err != nil || used {
			continue
		}
		s.removeStorageFile(f, ".webp")
	}
	for _, files := range orphanImages {
		for _, f := range files {
			s.removeStorageFile(f, ".webp")
		}
	}
	for _, f := range originals {
		s.removeStorageFile(f, "")
	}
	for _, v := range videos {
		s.attach.Videos.RemoveFilesIfUnused(ctx, v.File, v.FileAv1, v.Hls)
	}
	for _, t := range tracks {
		s.removeIfUnused(ctx, `SELECT EXISTS (SELECT 1 FROM "Music" WHERE file = $1)`, t)
	}
	return true, nil
}

// removeIfUnused удаляет файл, если на него больше не ссылается ни одна запись.
// Один файл видео или трека бывает прикреплён к нескольким записям копиями.
func (s *Service) removeIfUnused(ctx context.Context, usedQuery, file string) {
	if file == "" {
		return
	}
	var used bool
	if err := s.db.QueryRow(ctx, usedQuery, file).Scan(&used); err != nil || used {
		return
	}
	s.removeStorageFile(file, "")
}

// removeStorageFile удаляет файл хранилища; путь не может выйти за пределы storage.
func (s *Service) removeStorageFile(rel, ext string) {
	if rel == "" || strings.Contains(rel, `\`) || strings.HasPrefix(rel, "http") {
		return
	}
	clean := path.Clean("/" + rel)[1:]
	if clean == "" || strings.HasPrefix(clean, "..") {
		return
	}
	// картинка (.webp) удаляется вместе с AVIF, вариантами по ширине и оригиналом без сжатия — с диска и из бакета
	s.storage.Remove(clean, ext)
}

// ---------- Лайки и комментарии ----------

// CanSee — видна ли запись этому человеку (0 — гость). Нужна фото, видео, музыке и доступу к файлам.
func (s *Service) CanSee(ctx context.Context, id, viewer int) (bool, error) {
	a, err := s.access(ctx, id, viewer)
	if err != nil {
		return false, err
	}
	return s.seen(ctx, a, viewer)
}

// visiblePost — запись есть и видна этому человеку; иначе «Пост не найден».
func (s *Service) visiblePost(ctx context.Context, id, viewer int) (access, error) {
	a, err := s.access(ctx, id, viewer)
	if err != nil {
		return a, err
	}
	if ok, err := s.seen(ctx, a, viewer); err != nil || !ok {
		if err == nil {
			err = errNotFound
		}
		return a, err
	}
	return a, nil
}

// SetLike ставит или снимает лайк. Повторный вызов с тем же значением безопасен.
func (s *Service) SetLike(ctx context.Context, id int, liked bool) (LikeState, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return LikeState{}, err
	}
	if err := s.limiter.Throttle(ctx, "reaction", ratelimit.Reaction, sess.ID); err != nil {
		return LikeState{}, err
	}
	a, err := s.visiblePost(ctx, id, sess.ID)
	if err != nil {
		return LikeState{}, err
	}
	if liked {
		if err := s.q.Like(ctx, postdb.LikeParams{UserId: sess.ID, PostId: id}); err != nil {
			return LikeState{}, err
		}
		s.notify.Notify(ctx, a.Owner, sess.ID, "like", notify.Data{PostID: &id})
	} else {
		if err := s.q.Unlike(ctx, postdb.UnlikeParams{UserId: sess.ID, PostId: id}); err != nil {
			return LikeState{}, err
		}
		s.notify.WithdrawLike(ctx, a.Owner, sess.ID, id)
	}
	count, err := s.q.LikesCount(ctx, id)
	if err != nil {
		return LikeState{}, err
	}
	s.hub.ToAll(ctx, "postStats", map[string]int{"postId": id, "likesCount": count})
	return LikeState{Liked: liked, LikesCount: count}, nil
}

// replyPreview — сколько первых ответов ветки приходит вместе с корневым комментарием.
const replyPreview = 3

// Comments — корневые комментарии записи, новые сверху; у каждого первые ответы ветки.
func (s *Service) Comments(ctx context.Context, postID, limit, page int) ([]Comment, error) {
	viewer := s.users.OptionalID(ctx)
	a, err := s.access(ctx, postID, viewer)
	if err != nil {
		return []Comment{}, err
	}
	if ok, err := s.seen(ctx, a, viewer); err != nil || !ok {
		return []Comment{}, err
	}
	take, skip := pageOf(limit, page)
	rows, err := s.q.Comments(ctx, postdb.CommentsParams{PostId: postID, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	comments := make([]Comment, len(rows))
	byID := make(map[int]*Comment, len(rows))
	var threads []int
	for i, r := range rows {
		comments[i] = commentOf(postdb.CommentByIDRow{ID: r.ID, Text: r.Text, Date: r.Date, PostId: r.PostId,
			UserId: r.UserId, Login: r.Login, Avatar: r.Avatar, EditedAt: r.EditedAt, Deleted: r.Deleted, Replies: r.Replies})
		byID[r.ID] = &comments[i]
		if r.Replies > 0 {
			threads = append(threads, r.ID)
		}
	}
	if len(threads) == 0 {
		return comments, s.attachCommentMentions(ctx, comments)
	}
	replies, err := s.q.ReplyPreviews(ctx, postdb.ReplyPreviewsParams{Roots: threads, Take: replyPreview})
	if err != nil {
		return nil, err
	}
	for _, r := range replies {
		if root := byID[*r.RootId]; root != nil {
			root.Replies = append(root.Replies, commentOf(replyRow(postdb.RepliesRow(r))))
		}
	}
	return comments, s.attachCommentMentions(ctx, comments)
}

// Replies — ответы ветки комментария (для ответа — ветки его корня), старые первыми.
func (s *Service) Replies(ctx context.Context, commentID, limit, page int) ([]Comment, error) {
	owners, err := s.q.CommentOwners(ctx, commentID)
	if db.IsNoRows(err) {
		return []Comment{}, nil
	}
	if err != nil {
		return nil, err
	}
	viewer := s.users.OptionalID(ctx)
	if a, err := s.access(ctx, owners.PostId, viewer); err != nil || !a.visible(viewer) {
		return []Comment{}, err
	}
	root := commentID
	if owners.RootId != nil {
		root = *owners.RootId
	}
	take, skip := pageOf(limit, page)
	rows, err := s.q.Replies(ctx, postdb.RepliesParams{Root: root, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	replies := make([]Comment, len(rows))
	for i, r := range rows {
		replies[i] = commentOf(replyRow(r))
	}
	return replies, s.attachCommentMentions(ctx, replies)
}

func replyRow(r postdb.RepliesRow) postdb.CommentByIDRow {
	return postdb.CommentByIDRow{ID: r.ID, Text: r.Text, Date: r.Date, PostId: r.PostId, UserId: r.UserId,
		Login: r.Login, Avatar: r.Avatar, EditedAt: r.EditedAt, Deleted: r.Deleted, RootId: r.RootId,
		ParentId: r.ParentId, ReplyToUserId: r.ReplyToUserId, ReplyLogin: r.ReplyLogin, ReplyAvatar: r.ReplyAvatar}
}

// commentOf собирает комментарий из строки базы; у удалённого нет ни текста, ни автора.
func commentOf(r postdb.CommentByIDRow) Comment {
	c := Comment{ID: r.ID, Text: r.Text, Date: r.Date, PostID: r.PostId, RootID: r.RootId, ParentID: r.ParentId,
		EditedAt: r.EditedAt, Deleted: r.Deleted, RepliesCount: r.Replies, Replies: []Comment{}, Mentions: []Mention{}}
	if r.Deleted {
		c.Text = ""
	} else {
		c.User = &content.Owner{ID: r.UserId, Login: r.Login, Avatar: r.Avatar}
	}
	if r.ReplyToUserId != nil && r.ReplyLogin != nil {
		c.ReplyTo = &content.Owner{ID: *r.ReplyToUserId, Login: *r.ReplyLogin, Avatar: deref(r.ReplyAvatar)}
	}
	return c
}

// cleanComment — текст без пробелов по краям, не пустой и не длиннее maxComment.
func cleanComment(text string) (string, error) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return "", apperr.New("Комментарий пустой")
	}
	if runes(clean) > maxComment {
		return "", apperr.New(fmt.Sprintf("Комментарий длиннее %d символов", maxComment))
	}
	return clean, nil
}

var errCommentNotFound = apperr.New("Комментарий не найден")

// AddComment — новый комментарий. replyTo — ответ на комментарий той же записи: встаёт в ветку
// его корня, адресат — автор того комментария, ему уходит уведомление «reply».
func (s *Service) AddComment(ctx context.Context, postID int, text string, replyTo *int) (*Comment, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "comment", ratelimit.Comment, sess.ID); err != nil {
		return nil, err
	}
	clean, err := cleanComment(text)
	if err != nil {
		return nil, err
	}
	a, err := s.visiblePost(ctx, postID, sess.ID)
	if err != nil {
		return nil, err
	}
	if a.CommunityId == nil {
		if err := s.privacy.CheckComment(ctx, sess.ID, a.Owner); err != nil {
			return nil, err
		}
	}
	params := postdb.InsertCommentParams{PostID: postID, UserID: sess.ID, Text: clean}
	var parent postdb.CommentOwnersRow
	if replyTo != nil {
		parent, err = s.q.CommentOwners(ctx, *replyTo)
		if db.IsNoRows(err) || (err == nil && (parent.PostId != postID || parent.Deleted)) {
			return nil, errCommentNotFound
		}
		if err != nil {
			return nil, err
		}
		root := *replyTo
		if parent.RootId != nil {
			root = *parent.RootId
		}
		to := parent.UserId
		params.RootID, params.ParentID, params.ReplyToUserID = &root, replyTo, &to
	}
	row, err := s.q.InsertComment(ctx, params)
	if err != nil {
		return nil, err
	}
	full, err := s.q.CommentByID(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	comment := commentOf(full)
	if replyTo != nil {
		s.notify.Notify(ctx, parent.UserId, sess.ID, "reply", notify.Data{PostID: &postID, Text: clean})
	}
	// Автору записи, которому и так ответили, второе уведомление о том же не нужно
	if replyTo == nil || a.Owner != parent.UserId {
		s.notify.Notify(ctx, a.Owner, sess.ID, "comment", notify.Data{PostID: &postID, Text: clean})
	}
	s.commentMentions(ctx, &comment, a.Owner)
	s.broadcast(ctx, a.Owner, a.CommunityId, "newComment", map[string]any{"comment": comment})
	s.broadcastComments(ctx, postID)
	return &comment, nil
}

// EditComment — правка своего комментария: только автор; удалённый не правится.
func (s *Service) EditComment(ctx context.Context, id int, text string) (*Comment, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "comment", ratelimit.Comment, sess.ID); err != nil {
		return nil, err
	}
	clean, err := cleanComment(text)
	if err != nil {
		return nil, err
	}
	owners, err := s.q.CommentOwners(ctx, id)
	if db.IsNoRows(err) || (err == nil && owners.Deleted) {
		return nil, errCommentNotFound
	}
	if err != nil {
		return nil, err
	}
	if owners.UserId != sess.ID {
		return nil, apperr.New("Нет доступа")
	}
	a, err := s.visiblePost(ctx, owners.PostId, sess.ID)
	if err != nil {
		return nil, err
	}
	if err := s.q.UpdateCommentText(ctx, postdb.UpdateCommentTextParams{ID: id, Text: clean}); err != nil {
		return nil, err
	}
	row, err := s.q.CommentByID(ctx, id)
	if err != nil {
		return nil, err
	}
	comment := commentOf(row)
	if err := s.attachCommentMentions(ctx, []Comment{comment}); err != nil {
		return nil, err
	}
	s.broadcast(ctx, a.Owner, a.CommunityId, "editedComment", map[string]any{"comment": comment})
	return &comment, nil
}

// RemoveComment — удалить может автор комментария или автор записи. Корень с ответами только
// помечается удалённым (ответы остаются под «Комментарий удалён»); когда уходит последний ответ
// такой ветки, исчезает и помеченный корень.
func (s *Service) RemoveComment(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	owners, err := s.q.CommentOwners(ctx, id)
	if db.IsNoRows(err) || (err == nil && owners.Deleted) {
		return false, errCommentNotFound
	}
	if err != nil {
		return false, err
	}
	// Удаляют автор комментария, автор записи и администратор (по жалобе)
	if owners.UserId != sess.ID && owners.PostOwner != sess.ID && !sess.IsAdmin() {
		return false, apperr.New("Нет доступа")
	}
	soft := false
	if owners.RootId == nil {
		if soft, err = s.q.CommentHasReplies(ctx, id); err != nil {
			return false, err
		}
	}
	if soft {
		err = s.q.MarkCommentDeleted(ctx, id)
	} else {
		err = s.q.DeleteComment(ctx, id)
	}
	if err != nil {
		return false, err
	}
	s.hub.ToAll(ctx, "removedComment", map[string]any{"postId": owners.PostId, "id": id, "deleted": soft})
	if owners.RootId != nil {
		if n, err := s.q.PurgeDeletedRoot(ctx, *owners.RootId); err == nil && n > 0 {
			s.hub.ToAll(ctx, "removedComment", map[string]any{"postId": owners.PostId, "id": *owners.RootId, "deleted": false})
		}
	}
	s.broadcastComments(ctx, owners.PostId)
	return true, nil
}

// broadcastComments рассылает новый счётчик комментариев записи.
func (s *Service) broadcastComments(ctx context.Context, postID int) {
	if count, err := s.q.CommentsCount(ctx, postID); err == nil {
		s.hub.ToAll(ctx, "postStats", map[string]int{"postId": postID, "commentsCount": count})
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// articleFiles — обложка и картинки статьи, если запись публикует статью.
func (s *Service) articleFiles(ctx context.Context, postID int) ([]string, error) {
	row, err := s.q.ArticleFilesOfPost(ctx, postID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files := []string{row.Cover, row.CoverSmall}
	var blocks []struct {
		Type  string `json:"type"`
		Src   string `json:"src"`
		Small string `json:"small"`
	}
	if json.Unmarshal([]byte(row.Content), &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "image" {
				files = append(files, b.Src, b.Small)
			}
		}
	}
	return files, nil
}

// SetSearch подключает полнотекстовый поиск.
func (s *Service) SetSearch(finder *searchindex.Service) { s.finder = finder }
