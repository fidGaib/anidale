package post

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/platform/apperr"
)

// Модерация жалоб: администратор видит посты с открытыми жалобами и либо удаляет пост,
// либо отклоняет жалобы. Разобранная жалоба остаётся в базе с датой и решением.

// ReportCount — сколько жалоб с этой причиной (тип PostReportReason).
type ReportCount struct {
	Reason string
	Count  int
}

// ReportedPost — пост с открытыми жалобами (тип ReportedPost).
type ReportedPost struct {
	Post         *Post
	Reasons      []ReportCount
	ReportsCount int
	LastReportAt time.Time
	// AINote — объяснение ИИ-модерации, если пост отметил ИИ
	AINote string
}

func (s *Service) requireAdmin(ctx context.Context) (int, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return 0, err
	}
	if !sess.IsAdmin() {
		return 0, apperr.New("Нет доступа")
	}
	return sess.ID, nil
}

// ReportedPosts — посты с открытыми жалобами: больше жалоб и свежее — выше.
func (s *Service) ReportedPosts(ctx context.Context, limit, offset int) ([]ReportedPost, error) {
	adminID, err := s.requireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT "postId", COUNT(*)::int, MAX(date)
		FROM "PostReport" WHERE "resolvedAt" IS NULL
		GROUP BY "postId"
		ORDER BY COUNT(*) DESC, MAX(date) DESC
		LIMIT $1 OFFSET $2`, min(max(limit, 1), 50), max(offset, 0))
	if err != nil {
		return nil, err
	}
	type head struct {
		id, count int
		last      time.Time
	}
	heads, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (head, error) {
		var h head
		return h, r.Scan(&h.id, &h.count, &h.last)
	})
	if err != nil || len(heads) == 0 {
		return []ReportedPost{}, err
	}
	ids := make([]int, len(heads))
	for i, h := range heads {
		ids[i] = h.id
	}
	posts, err := s.hydrateAll(ctx, ids, adminID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*Post, len(posts))
	for i := range posts {
		byID[posts[i].ID] = &posts[i]
	}
	reasonRows, err := s.db.Query(ctx, `
		SELECT "postId", reason, COUNT(*)::int FROM "PostReport"
		WHERE "resolvedAt" IS NULL AND "postId" = ANY($1)
		GROUP BY "postId", reason ORDER BY COUNT(*) DESC`, ids)
	if err != nil {
		return nil, err
	}
	reasons := map[int][]ReportCount{}
	for reasonRows.Next() {
		var id int
		var rc ReportCount
		if err := reasonRows.Scan(&id, &rc.Reason, &rc.Count); err != nil {
			reasonRows.Close()
			return nil, err
		}
		reasons[id] = append(reasons[id], rc)
	}
	reasonRows.Close()
	notes := map[int]string{}
	noteRows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON ("postId") "postId", note FROM "PostReport"
		WHERE "resolvedAt" IS NULL AND source = 'ai' AND "postId" = ANY($1)
		ORDER BY "postId", date DESC`, ids)
	if err != nil {
		return nil, err
	}
	for noteRows.Next() {
		var id int
		var note string
		if err := noteRows.Scan(&id, &note); err != nil {
			noteRows.Close()
			return nil, err
		}
		notes[id] = note
	}
	noteRows.Close()
	list := make([]ReportedPost, 0, len(heads))
	for _, h := range heads {
		p := byID[h.id]
		if p == nil {
			continue
		}
		list = append(list, ReportedPost{Post: p, Reasons: reasons[h.id], ReportsCount: h.count, LastReportAt: h.last, AINote: notes[h.id]})
	}
	return list, nil
}

// OpenReportsCount — сколько постов ждут модерации (для значка в админке).
func (s *Service) OpenReportsCount(ctx context.Context) (int, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return 0, err
	}
	var n int
	err := s.db.QueryRow(ctx, `SELECT COUNT(DISTINCT "postId")::int FROM "PostReport" WHERE "resolvedAt" IS NULL`).Scan(&n)
	return n, err
}

// ResolveReports — решение по посту: remove удаляет пост (жалобы уходят вместе с ним каскадом),
// иначе жалобы помечаются отклонёнными.
func (s *Service) ResolveReports(ctx context.Context, postID int, remove bool) (bool, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return false, err
	}
	if remove {
		return s.remove(ctx, postID)
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE "PostReport" SET "resolvedAt" = now(), resolution = 'dismissed'
		WHERE "postId" = $1 AND "resolvedAt" IS NULL`, postID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
