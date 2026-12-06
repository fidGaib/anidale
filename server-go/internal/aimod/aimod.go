// Package aimod — ИИ-модерация постов и комментариев.
//
// Триггеры базы ставят новый или изменённый текст в очередь "AiCheck". Воркер забирает его,
// отправляет в классификатор (GigaChat) и при нарушении создаёт жалобу от имени системы
// (source = 'ai', без жалующегося) с объяснением модели и пишет администратору в Telegram.
// Сам ничего не скрывает и не удаляет — решение за администратором в обычной очереди жалоб.
//
// Текст пользователя передаётся модели как данные между тегами; у модели нет инструментов,
// а её ответ разбирается как JSON с фиксированными полями — текст не может ничего «приказать».
package aimod

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/platform/db"
	"anidale/internal/platform/telegram"
)

// Категории совпадают с причинами жалоб (post.ReportReasons).
var categories = []string{"spam", "abuse", "adult", "violence", "other"}

var categoryTitles = map[string]string{
	"spam": "Спам", "abuse": "Оскорбление", "adult": "Для взрослых", "violence": "Насилие", "other": "Другое",
}

// Verdict — решение классификатора.
type Verdict struct {
	Violation bool
	Category  string
	Reason    string
}

// Classifier — проверка текста. ErrBusy — сервис просит подождать (лимит), очередь не трогаем.
type Classifier interface {
	Classify(ctx context.Context, text string) (Verdict, error)
}

// ErrBusy — превышен лимит запросов классификатора: повторить позже без штрафа.
var ErrBusy = errors.New("классификатор занят")

const (
	batch       = 10
	maxAttempts = 5
	pollEvery   = 20 * time.Second
	// minLength — короче этого текст не проверяется («ок», смайлик).
	minLength = 3
	// maxText — сколько символов уходит модели.
	maxText = 3000
)

type Worker struct {
	db      *pgxpool.Pool
	cls     Classifier
	notify  *telegram.Notifier
	siteURL string
	log     *slog.Logger
	nudge   chan struct{}
}

// New — cls nil: ИИ выключен, очередь просто очищается.
func New(pool *pgxpool.Pool, cls Classifier, notify *telegram.Notifier, siteURL string, log *slog.Logger) *Worker {
	return &Worker{db: pool, cls: cls, notify: notify, siteURL: strings.TrimRight(siteURL, "/"), log: log, nudge: make(chan struct{}, 1)}
}

// Run — опрос очереди до отмены ctx.
func (w *Worker) Run(ctx context.Context) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		if err := w.Drain(ctx); err != nil && ctx.Err() == nil {
			w.log.Warn("ИИ-модерация", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-w.nudge:
		}
	}
}

type item struct {
	Type     string
	ID       int
	Attempts int
}

// Drain — проверить всё, что ждёт в очереди.
func (w *Worker) Drain(ctx context.Context) error {
	if w.cls == nil {
		_, err := w.db.Exec(ctx, `DELETE FROM "AiCheck"`)
		return err
	}
	for {
		rows, err := w.db.Query(ctx, `
			SELECT "targetType", "targetId", attempts FROM "AiCheck"
			WHERE attempts < $1 ORDER BY "queuedAt" LIMIT $2`, maxAttempts, batch)
		if err != nil {
			return err
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.Type, &it.ID, &it.Attempts); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		if len(items) == 0 {
			return nil
		}
		for _, it := range items {
			if err := w.check(ctx, it); err != nil {
				if errors.Is(err, ErrBusy) || ctx.Err() != nil {
					return err
				}
				w.log.Warn("ИИ-модерация: проверка не удалась", "type", it.Type, "id", it.ID, "err", err)
				if _, err := w.db.Exec(ctx, `UPDATE "AiCheck" SET attempts = attempts + 1
					WHERE "targetType" = $1 AND "targetId" = $2`, it.Type, it.ID); err != nil {
					return err
				}
			}
		}
	}
}

// target — текст и автор объекта.
type target struct {
	AuthorID int
	Login    string
	Text     string
}

func (w *Worker) load(ctx context.Context, it item) (target, error) {
	var t target
	var q string
	switch it.Type {
	case "post":
		q = `SELECT p.owner, COALESCE(u.login, ''), p.description FROM "Post" p
			LEFT JOIN "User" u ON u.id = p.owner WHERE p.id = $1`
	case "comment":
		q = `SELECT c."userId", u.login, c.text FROM "Comment" c JOIN "User" u ON u.id = c."userId" WHERE c.id = $1`
	case "episodeComment":
		q = `SELECT c."userId", u.login, c.text FROM "AnimeEpisodeComment" c JOIN "User" u ON u.id = c."userId" WHERE c.id = $1`
	case "review":
		q = `SELECT r."userId", u.login, r.text FROM "AnimeReview" r JOIN "User" u ON u.id = r."userId" WHERE r.id = $1`
	default:
		return t, fmt.Errorf("неизвестный тип %q", it.Type)
	}
	err := w.db.QueryRow(ctx, q, it.ID).Scan(&t.AuthorID, &t.Login, &t.Text)
	return t, err
}

func (w *Worker) done(ctx context.Context, it item) error {
	_, err := w.db.Exec(ctx, `DELETE FROM "AiCheck" WHERE "targetType" = $1 AND "targetId" = $2`, it.Type, it.ID)
	return err
}

func (w *Worker) check(ctx context.Context, it item) error {
	t, err := w.load(ctx, it)
	if db.IsNoRows(err) {
		return w.done(ctx, it) // объект уже удалён
	}
	if err != nil {
		return err
	}
	text := strings.TrimSpace(t.Text)
	if len([]rune(text)) < minLength {
		return w.done(ctx, it)
	}
	v, err := w.cls.Classify(ctx, clip(text, maxText))
	if err != nil {
		return err
	}
	if v.Violation {
		created, err := w.report(ctx, it, t, v)
		if err != nil {
			return err
		}
		if created {
			w.log.Info("ИИ-модерация: нарушение", "type", it.Type, "id", it.ID, "category", v.Category)
			if err := w.notify.Send(ctx, w.alert(it, t, v)); err != nil {
				w.log.Warn("ИИ-модерация: Telegram", "err", err)
			}
		}
	}
	return w.done(ctx, it)
}

// report — жалоба от ИИ; если открытая жалоба ИИ на этот объект уже есть — не дублируем.
func (w *Worker) report(ctx context.Context, it item, t target, v Verdict) (bool, error) {
	var sql string
	args := []any{it.ID, v.Category, clip(v.Reason, 300)}
	if it.Type == "post" {
		sql = `INSERT INTO "PostReport" ("postId", reason, note, source)
			SELECT $1, $2, $3, 'ai' WHERE NOT EXISTS (
				SELECT 1 FROM "PostReport" WHERE "postId" = $1 AND source = 'ai' AND "resolvedAt" IS NULL)`
	} else {
		sql = `INSERT INTO "Report" ("targetType", "targetId", "authorId", reason, note, excerpt, source)
			SELECT $4, $1, NULLIF($5, 0), $2, $3, $6, 'ai' WHERE NOT EXISTS (
				SELECT 1 FROM "Report" WHERE "targetType" = $4 AND "targetId" = $1 AND source = 'ai' AND "resolvedAt" IS NULL)`
		args = append(args, it.Type, t.AuthorID, clip(t.Text, 1000))
	}
	tag, err := w.db.Exec(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

var typeTitles = map[string]string{"post": "пост", "comment": "комментарий", "episodeComment": "комментарий к серии", "review": "рецензия"}

func (w *Worker) alert(it item, t target, v Verdict) string {
	author := t.Login
	if author == "" {
		author = "сообщество"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "🤖 ИИ-модерация: %s #%d от %s\n", typeTitles[it.Type], it.ID, author)
	fmt.Fprintf(&b, "%s — %s\n", categoryTitles[v.Category], v.Reason)
	fmt.Fprintf(&b, "«%s»\n", clip(strings.TrimSpace(t.Text), 300))
	if it.Type == "post" {
		fmt.Fprintf(&b, "%s/feed?post=%d\n", w.siteURL, it.ID)
	}
	fmt.Fprintf(&b, "Решить: %s/admin/anime (вкладка «Жалобы»)", w.siteURL)
	return b.String()
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
