// Package moderation — жалобы на всё, кроме постов (у постов своя очередь в internal/post):
// на пользователя, комментарий, комментарий к серии, личное сообщение, сообщество и рецензию.
//
// Жалоба хранит excerpt — то, что видел жалующийся, — и автора объекта, чтобы администратор понял,
// о чём речь, даже если текст потом изменят. Личное сообщение можно отправить на проверку только
// участнику диалога: его текст попадает к администратору именно потому, что участник пожаловался.
//
// Решение администратора: отклонить, удалить объект (комментарии) или заблокировать автора
// (user.BanUser) — после этого жалобы закрываются с соответствующей отметкой.
package moderation

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/anime"
	"anidale/internal/message"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/post"
	"anidale/internal/user"
)

// Типы объектов жалоб (колонка "targetType").
const (
	TargetUser           = "user"
	TargetComment        = "comment"
	TargetEpisodeComment = "episodeComment"
	TargetMessage        = "message"
	TargetCommunity      = "community"
	TargetReview         = "review"
)

var targets = []string{TargetUser, TargetComment, TargetEpisodeComment, TargetMessage, TargetCommunity, TargetReview}

// Действия администратора по жалобам.
const (
	ActionDismiss = "dismiss"
	ActionRemove  = "remove"
	ActionBan     = "ban"
)

// excerptMax — сколько символов объекта сохраняется в жалобе.
const excerptMax = 1000

// Policy — жалобы: не больше 30 в час на человека.
var Policy = ratelimit.Policy{Max: 30, Window: time.Hour, Message: "Слишком много жалоб подряд"}

type Service struct {
	db       *pgxpool.Pool
	users    *user.Service
	posts    *post.Service
	anime    *anime.Service
	messages *message.Service
	limiter  *ratelimit.Limiter
	log      *slog.Logger
}

func New(pool *pgxpool.Pool, users *user.Service, posts *post.Service, animeService *anime.Service,
	messages *message.Service, limiter *ratelimit.Limiter, log *slog.Logger) *Service {
	return &Service{db: pool, users: users, posts: posts, anime: animeService, messages: messages, limiter: limiter, log: log}
}

var errNotFound = apperr.New("Не найдено")

// Report — пожаловаться на объект. Повторная жалоба того же человека обновляет причину.
func (s *Service) Report(ctx context.Context, targetType string, targetID int, reason string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	if !slices.Contains(targets, targetType) {
		return false, apperr.New("Неизвестный тип жалобы")
	}
	if !slices.Contains(post.ReportReasons, reason) {
		return false, apperr.New("Выберите причину жалобы")
	}
	if err := s.limiter.Throttle(ctx, "report", Policy, sess.ID); err != nil {
		return false, err
	}
	authorID, excerpt, err := s.lookup(ctx, sess.ID, targetType, targetID)
	if err != nil {
		return false, err
	}
	if authorID == sess.ID {
		return false, apperr.New("Нельзя пожаловаться на себя")
	}
	excerpt = clip(strings.TrimSpace(excerpt), excerptMax)
	_, err = s.db.Exec(ctx, `
		INSERT INTO "Report" ("targetType", "targetId", "authorId", "userId", reason, excerpt)
		VALUES ($1, $2, NULLIF($3, 0), $4, $5, $6)
		ON CONFLICT ("targetType", "targetId", "userId") DO UPDATE
		SET reason = EXCLUDED.reason, excerpt = EXCLUDED.excerpt, date = (now() AT TIME ZONE 'utc'),
		    "resolvedAt" = NULL, resolution = NULL`,
		targetType, targetID, authorID, sess.ID, reason, excerpt)
	if err != nil {
		return false, err
	}
	return true, nil
}

// lookup — автор объекта и его текст для жалобы; заодно проверка, что объект есть (и виден).
func (s *Service) lookup(ctx context.Context, me int, targetType string, id int) (int, string, error) {
	var author int
	var text string
	var err error
	switch targetType {
	case TargetUser:
		var login, status, about string
		err = s.db.QueryRow(ctx, `SELECT id, login, status, about FROM "User" WHERE id = $1 AND "deletedAt" IS NULL`, id).
			Scan(&author, &login, &status, &about)
		text = strings.TrimSpace(login + "\n" + status + "\n" + about)
	case TargetComment:
		err = s.db.QueryRow(ctx, `SELECT "userId", text FROM "Comment" WHERE id = $1`, id).Scan(&author, &text)
	case TargetEpisodeComment:
		err = s.db.QueryRow(ctx, `SELECT "userId", text FROM "AnimeEpisodeComment" WHERE id = $1`, id).Scan(&author, &text)
	case TargetCommunity:
		var name, description string
		err = s.db.QueryRow(ctx, `SELECT "ownerId", name, description FROM "Community" WHERE id = $1`, id).
			Scan(&author, &name, &description)
		text = strings.TrimSpace(name + "\n" + description)
	case TargetReview:
		err = s.db.QueryRow(ctx, `SELECT "userId", text FROM "AnimeReview" WHERE id = $1`, id).Scan(&author, &text)
	case TargetMessage:
		author, text, err = s.messages.ForReport(ctx, me, id)
		return author, text, err
	}
	if db.IsNoRows(err) {
		return 0, "", errNotFound
	}
	return author, text, err
}

// ReportReason — сколько жалоб с этой причиной.
type ReportReason struct {
	Reason string
	Count  int
}

// Target — объект с открытыми жалобами (для админки).
type Target struct {
	Type         string
	ID           int
	AuthorID     int
	AuthorLogin  string
	Excerpt      string
	Reasons      []ReportReason
	ReportsCount int
	LastReportAt time.Time
	// AuthorBanned — автор уже заблокирован
	AuthorBanned bool
	// AINote — объяснение ИИ-модерации (жалоба от ИИ)
	AINote string
}

func (s *Service) requireAdmin(ctx context.Context) error {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return err
	}
	if !sess.IsAdmin() {
		return apperr.New("Нет доступа")
	}
	return nil
}

// Reports — объекты с открытыми жалобами: больше жалоб и свежее — выше.
func (s *Service) Reports(ctx context.Context, limit, offset int) ([]Target, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT r."targetType", r."targetId", COALESCE(max(r."authorId"), 0), COALESCE(max(u.login), ''),
		       (array_agg(r.excerpt ORDER BY r.date DESC))[1], count(*)::int, max(r.date),
		       COALESCE(bool_or(u."bannedAt" IS NOT NULL AND (u."bannedUntil" IS NULL OR u."bannedUntil" > (now() AT TIME ZONE 'utc'))), false),
		       array_agg(r.reason),
		       COALESCE((array_agg(r.note) FILTER (WHERE r.source = 'ai'))[1], '')
		FROM "Report" r LEFT JOIN "User" u ON u.id = r."authorId"
		WHERE r."resolvedAt" IS NULL
		GROUP BY r."targetType", r."targetId"
		ORDER BY count(*) DESC, max(r.date) DESC
		LIMIT $1 OFFSET $2`, min(max(limit, 1), 50), max(offset, 0))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Target, error) {
		var t Target
		var reasons []string
		if err := r.Scan(&t.Type, &t.ID, &t.AuthorID, &t.AuthorLogin, &t.Excerpt, &t.ReportsCount, &t.LastReportAt,
			&t.AuthorBanned, &reasons, &t.AINote); err != nil {
			return t, err
		}
		t.Reasons = countReasons(reasons)
		return t, nil
	})
}

// countReasons — причины по убыванию числа жалоб.
func countReasons(list []string) []ReportReason {
	counts := map[string]int{}
	for _, r := range list {
		counts[r]++
	}
	out := make([]ReportReason, 0, len(counts))
	for r, n := range counts {
		out = append(out, ReportReason{Reason: r, Count: n})
	}
	slices.SortFunc(out, func(a, b ReportReason) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	return out
}

// OpenCount — сколько объектов ждут решения.
func (s *Service) OpenCount(ctx context.Context) (int, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return 0, err
	}
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(DISTINCT ("targetType", "targetId"))::int FROM "Report" WHERE "resolvedAt" IS NULL`).Scan(&n)
	return n, err
}

// Resolve — решение по объекту: dismiss — жалобы отклонены, remove — объект удалён (комментарии и рецензии),
// ban — автор уже заблокирован через banUser, жалобы закрываются с этой отметкой.
func (s *Service) Resolve(ctx context.Context, targetType string, targetID int, action string) (bool, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return false, err
	}
	resolution := map[string]string{ActionDismiss: "dismissed", ActionRemove: "removed", ActionBan: "banned"}[action]
	if resolution == "" {
		return false, apperr.New("Неизвестное действие")
	}
	if action == ActionRemove {
		var err error
		switch targetType {
		case TargetComment:
			_, err = s.posts.RemoveComment(ctx, targetID)
		case TargetEpisodeComment:
			_, err = s.anime.DeleteEpisodeComment(ctx, targetID)
		case TargetReview:
			_, err = s.anime.DeleteReview(ctx, targetID)
		default:
			return false, apperr.New("Это удалить нельзя — можно заблокировать автора")
		}
		if err != nil {
			return false, err
		}
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE "Report" SET "resolvedAt" = (now() AT TIME ZONE 'utc'), resolution = $3
		WHERE "targetType" = $1 AND "targetId" = $2 AND "resolvedAt" IS NULL`, targetType, targetID, resolution)
	if err != nil {
		return false, err
	}
	s.log.Info("жалобы разобраны", "type", targetType, "id", targetID, "action", action)
	return tag.RowsAffected() > 0, nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
