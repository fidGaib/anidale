package anime

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
)

// ---------- Рецензии ----------
//
// Одна рецензия на пользователя и релиз: повторное сохранение правит её. Оценка рецензии ставится
// и в список пользователя, поэтому средняя оценка релиза общая. Новые и изменённые рецензии
// проверяет ИИ-модерация (триггер в базе), на рецензию можно пожаловаться (moderation).

const (
	ReviewMinLength = 100
	ReviewMaxLength = 10000
)

// Порядок рецензий: новые или самые полезные.
const (
	ReviewsNew = "new"
	ReviewsTop = "top"
)

// Review — рецензия (тип AnimeReview).
type Review struct {
	ID        int
	ReleaseID int
	Score     int
	Text      string
	Spoiler   bool
	CreatedAt time.Time
	UpdatedAt time.Time
	Author    content.Owner
	Likes     int
	// Liked — текущий пользователь отметил рецензию полезной
	Liked bool
}

const reviewColumns = `r.id, r."releaseId", r.score, r.text, r.spoiler, r."createdAt", r."updatedAt",
	u.id, u.login, u.avatar,
	(SELECT count(*)::int FROM "AnimeReviewLike" l WHERE l."reviewId" = r.id),
	EXISTS (SELECT 1 FROM "AnimeReviewLike" l WHERE l."reviewId" = r.id AND l."userId" = $1)`

func scanReview(row pgx.CollectableRow) (Review, error) {
	var r Review
	var score int16
	err := row.Scan(&r.ID, &r.ReleaseID, &score, &r.Text, &r.Spoiler, &r.CreatedAt, &r.UpdatedAt,
		&r.Author.ID, &r.Author.Login, &r.Author.Avatar, &r.Likes, &r.Liked)
	r.Score = int(score)
	return r, err
}

func (s *Service) queryReviews(ctx context.Context, where string, args ...any) ([]Review, error) {
	viewer := s.users.OptionalID(ctx)
	rows, err := s.db.Query(ctx, `SELECT `+reviewColumns+`
		FROM "AnimeReview" r JOIN "User" u ON u.id = r."userId"
		WHERE u."deletedAt" IS NULL AND `+where, append([]any{viewer}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanReview)
}

// Reviews — рецензии релиза: sort = new (по дате) или top (по отметкам «полезно»).
func (s *Service) Reviews(ctx context.Context, releaseID int, sort string, limit, offset *int) ([]Review, error) {
	order := `r."createdAt" DESC, r.id DESC`
	if sort == ReviewsTop {
		order = `(SELECT count(*) FROM "AnimeReviewLike" l WHERE l."reviewId" = r.id) DESC, r."createdAt" DESC, r.id DESC`
	}
	return s.queryReviews(ctx, `r."releaseId" = $2 ORDER BY `+order+` LIMIT $3 OFFSET $4`,
		releaseID, clampLimit(limit, 10), clampOffset(offset))
}

// UserReviews — рецензии пользователя, новые сверху.
func (s *Service) UserReviews(ctx context.Context, userID int, limit, offset *int) ([]Review, error) {
	return s.queryReviews(ctx, `r."userId" = $2 ORDER BY r."createdAt" DESC, r.id DESC LIMIT $3 OFFSET $4`,
		userID, clampLimit(limit, 10), clampOffset(offset))
}

// ReviewsCount — сколько рецензий у релиза.
func (s *Service) ReviewsCount(ctx context.Context, releaseID int) (int, error) {
	var n int
	err := s.db.QueryRow(ctx, `
		SELECT count(*)::int FROM "AnimeReview" r JOIN "User" u ON u.id = r."userId"
		WHERE r."releaseId" = $1 AND u."deletedAt" IS NULL`, releaseID).Scan(&n)
	return n, err
}

// MyReview — рецензия текущего пользователя на релиз; nil — гость или рецензии нет.
func (s *Service) MyReview(ctx context.Context, releaseID int) (*Review, error) {
	me := s.users.OptionalID(ctx)
	if me == 0 {
		return nil, nil
	}
	return s.reviewWhere(ctx, `r."releaseId" = $2 AND r."userId" = $3`, releaseID, me)
}

// ReviewByID — одна рецензия; nil — нет такой.
func (s *Service) ReviewByID(ctx context.Context, id int) (*Review, error) {
	return s.reviewWhere(ctx, `r.id = $2`, id)
}

func (s *Service) reviewWhere(ctx context.Context, where string, args ...any) (*Review, error) {
	list, err := s.queryReviews(ctx, where, args...)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// ReviewInput — текст и оценка рецензии.
type ReviewInput struct {
	ReleaseID int
	Score     int
	Text      string
	Spoiler   bool
}

// SaveReview пишет или правит рецензию текущего пользователя и ставит её оценку в его список.
func (s *Service) SaveReview(ctx context.Context, in ReviewInput) (*Review, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if in.Score < 1 || in.Score > 10 {
		return nil, apperr.New("Поставьте оценку от 1 до 10")
	}
	text := strings.TrimSpace(in.Text)
	if n := utf8.RuneCountInString(text); n < ReviewMinLength {
		return nil, apperr.New(fmt.Sprintf("Рецензия — не короче %d символов (сейчас %d)", ReviewMinLength, n))
	}
	if utf8.RuneCountInString(text) > ReviewMaxLength {
		return nil, apperr.New(fmt.Sprintf("Рецензия длиннее %d символов", ReviewMaxLength))
	}
	release, err := s.Release(ctx, in.ReleaseID)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, apperr.New("Релиз не найден")
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO "AnimeReview" ("releaseId", "userId", score, text, spoiler) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT ("releaseId", "userId") DO UPDATE
			SET score = EXCLUDED.score, text = EXCLUDED.text, spoiler = EXCLUDED.spoiler,
			    "updatedAt" = (now() AT TIME ZONE 'utc')`,
			in.ReleaseID, sess.ID, in.Score, text, in.Spoiler); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO "AnimeListEntry" ("userId", "releaseId", score) VALUES ($1, $2, $3)
			ON CONFLICT ("userId", "releaseId") DO UPDATE SET score = EXCLUDED.score, "updatedAt" = CURRENT_TIMESTAMP`,
			sess.ID, in.ReleaseID, in.Score)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.reviewWhere(ctx, `r."releaseId" = $2 AND r."userId" = $3`, in.ReleaseID, sess.ID)
}

// DeleteReview — удалить может автор или администратор. Оценка в списке остаётся.
func (s *Service) DeleteReview(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	var author int
	err = s.db.QueryRow(ctx, `SELECT "userId" FROM "AnimeReview" WHERE id = $1`, id).Scan(&author)
	if db.IsNoRows(err) {
		return false, apperr.New("Рецензия не найдена")
	}
	if err != nil {
		return false, err
	}
	if author != sess.ID && !sess.IsAdmin() {
		return false, apperr.New("Нет доступа")
	}
	_, err = s.db.Exec(ctx, `DELETE FROM "AnimeReview" WHERE id = $1`, id)
	return err == nil, err
}

// LikeReview — отметить рецензию полезной или снять отметку. Свою отметить нельзя.
func (s *Service) LikeReview(ctx context.Context, id int, like bool) (*Review, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	var author int
	err = s.db.QueryRow(ctx, `SELECT "userId" FROM "AnimeReview" WHERE id = $1`, id).Scan(&author)
	if db.IsNoRows(err) {
		return nil, apperr.New("Рецензия не найдена")
	}
	if err != nil {
		return nil, err
	}
	if author == sess.ID {
		return nil, apperr.New("Свою рецензию отметить нельзя")
	}
	if like {
		_, err = s.db.Exec(ctx, `INSERT INTO "AnimeReviewLike" ("reviewId", "userId") VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, sess.ID)
	} else {
		_, err = s.db.Exec(ctx, `DELETE FROM "AnimeReviewLike" WHERE "reviewId" = $1 AND "userId" = $2`, id, sess.ID)
	}
	if err != nil {
		return nil, err
	}
	return s.ReviewByID(ctx, id)
}
