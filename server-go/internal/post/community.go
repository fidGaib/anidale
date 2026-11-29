package post

import (
	"context"
	"strings"
	"time"

	"anidale/internal/notify"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/post/postdb"
	searchindex "anidale/internal/search"
)

// CommunityWall — стена сообщества; закрытое показывает её только участникам.
func (s *Service) CommunityWall(ctx context.Context, communityID, limit, page int) ([]Post, error) {
	viewer := s.users.OptionalID(ctx)
	if ok, err := s.communities.CanView(ctx, communityID, viewer); err != nil || !ok {
		return []Post{}, err
	}
	take, skip := pageOf(limit, page)
	ids, err := s.q.CommunityWallIDs(ctx, postdb.CommunityWallIDsParams{Community: communityID, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, ids, viewer)
}

// Suggested — предложенные записи: их разбирают модераторы.
func (s *Service) Suggested(ctx context.Context, communityID, limit, page int) ([]Post, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	if ok, err := s.communities.CanModerate(ctx, communityID, sess.ID); err != nil || !ok {
		if err == nil {
			err = apperr.New("Нет доступа")
		}
		return nil, err
	}
	take, skip := pageOf(limit, page)
	ids, err := s.q.SuggestedIDs(ctx, postdb.SuggestedIDsParams{Community: communityID, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, ids, sess.ID)
}

// ReviewSuggested — одобрить предложенную запись (автор получает уведомление) или отклонить, то есть удалить.
func (s *Service) ReviewSuggested(ctx context.Context, postID int, approve bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	row, err := s.q.SuggestedPost(ctx, postID)
	if db.IsNoRows(err) || (err == nil && (!row.Suggested || row.CommunityId == nil)) {
		return false, apperr.New("Предложенная запись не найдена")
	}
	if err != nil {
		return false, err
	}
	communityID := *row.CommunityId
	if ok, err := s.communities.CanModerate(ctx, communityID, sess.ID); err != nil || !ok {
		if err == nil {
			err = apperr.New("Нет доступа")
		}
		return false, err
	}
	if !approve {
		return s.remove(ctx, postID)
	}
	if err := s.q.ApproveSuggested(ctx, postdb.ApproveSuggestedParams{ID: postID, Date: time.Now().UTC()}); err != nil {
		return false, err
	}
	var name string
	_ = s.db.QueryRow(ctx, `SELECT name FROM "Community" WHERE id = $1`, communityID).Scan(&name)
	s.notify.Notify(ctx, row.Owner, sess.ID, "community_accept", notify.Data{CommunityID: &communityID, PostID: &postID, Text: name})
	s.notifyMentions(ctx, postID)
	return true, nil
}

// CountSearch — сколько записей находит общий поиск.
func (s *Service) CountSearch(ctx context.Context, search string) (int, error) {
	search = strings.TrimSpace(search)
	hits, indexed := s.finder.Hits(ctx, searchindex.Posts, search)
	return s.q.CountSearchPosts(ctx, postdb.CountSearchPostsParams{Search: search, Indexed: indexed, Hits: hits})
}

// Load — запись в обычном виде для просматривающего viewer (после создания или правки статьи).
func (s *Service) Load(ctx context.Context, id, viewer int) (*Post, error) {
	posts, err := s.hydrate(ctx, []int{id}, viewer)
	if err != nil || len(posts) == 0 {
		return nil, err
	}
	return &posts[0], nil
}
