// Package notify — уведомления: «вам поставили лайк», «прокомментировали запись», «добавили ваш трек».
// Новое уведомление сразу уходит адресату по WebSocket.
package notify

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/content"
	"anidale/internal/notify/notifydb"
	"anidale/internal/platform/db"
	"anidale/internal/push"
	"anidale/internal/realtime"
	"anidale/internal/user"
)

const (
	snippetLength = 120
	maxPage       = 50
)

// Notification — уведомление (тип Notification): read вместо даты прочтения.
type Notification struct {
	ID          int           `json:"id"`
	Type        string        `json:"type"`
	Text        string        `json:"text"`
	Date        time.Time     `json:"date"`
	Read        bool          `json:"read"`
	PostID      *int          `json:"postId"`
	CommunityID *int          `json:"communityId"`
	ReleaseID   *int          `json:"releaseId"`
	EpisodeID   *int          `json:"episodeId"`
	Actor       content.Owner `json:"actor"`
}

type Service struct {
	db    *pgxpool.Pool
	q     *notifydb.Queries
	hub   *realtime.Hub
	users *user.Service
	log   *slog.Logger
	// push — уведомления на телефоны; nil — только сокет
	push *push.Service
}

func NewService(pool *pgxpool.Pool, hub *realtime.Hub, users *user.Service, log *slog.Logger) *Service {
	return &Service{db: pool, q: notifydb.New(pool), hub: hub, users: users, log: log}
}

// Data — к чему относится уведомление.
type Data struct {
	PostID      *int
	CommunityID *int
	Text        string
}

const selectView = `
	SELECT n.id, n.type, n.text, n.date, n."readAt" IS NOT NULL, n."postId", n."communityId", n."releaseId", n."episodeId", u.id, u.avatar, u.login
	FROM "Notification" n JOIN "User" u ON u.id = n."actorId"`

func scan(row interface{ Scan(...any) error }) (Notification, error) {
	var n Notification
	err := row.Scan(&n.ID, &n.Type, &n.Text, &n.Date, &n.Read, &n.PostID, &n.CommunityID, &n.ReleaseID, &n.EpisodeID, &n.Actor.ID, &n.Actor.Avatar, &n.Actor.Login)
	return n, err
}

// Notify записывает уведомление userID о действии actorID и сразу отправляет его по сокету.
// О своих действиях не уведомляем, повторный лайк того же человека тому же посту не дублируется.
// Выключенный в настройках вид не записывается и не отправляется (условие notMuted во вставке).
// Сбой уведомления не мешает самому действию: ошибка уходит в лог.
func (s *Service) Notify(ctx context.Context, userID, actorID int, kind string, data Data) {
	if userID == actorID {
		return
	}
	text := strings.TrimSpace(data.Text)
	if utf8.RuneCountInString(text) > snippetLength {
		text = string([]rune(text)[:snippetLength])
	}
	var id int
	err := s.db.QueryRow(ctx, `
		INSERT INTO "Notification" ("userId", "actorId", type, "postId", "communityId", text)
		SELECT $1, $2, $3, $4, $5, $6
		WHERE ($3 <> 'like' OR NOT EXISTS (
			SELECT 1 FROM "Notification"
			WHERE "userId" = $1 AND "actorId" = $2 AND type = 'like' AND "postId" IS NOT DISTINCT FROM $4))
		  AND `+notMuted("$1", "$3")+`
		RETURNING id`,
		userID, actorID, kind, data.PostID, data.CommunityID, text).Scan(&id)
	if db.IsNoRows(err) {
		return // такой лайк уже есть или вид выключен
	}
	if err != nil {
		s.log.Error("не удалось записать уведомление", "type", kind, "err", err)
		return
	}
	n, err := scan(s.db.QueryRow(ctx, selectView+` WHERE n.id = $1`, id))
	if err != nil {
		s.log.Error("не удалось прочитать уведомление", "id", id, "err", err)
		return
	}
	s.hub.ToUsers(ctx, "notification", map[string]any{"notification": n}, userID)
	s.push.Send(userID, pushMessage(n))
}

// notMuted — SQL-условие «вид kind не выключен у пользователя user». Единственное место, где
// соблюдается настройка уведомлений: все вставки в "Notification" проходят через него.
func notMuted(user, kind string) string {
	return `NOT EXISTS (SELECT 1 FROM "NotificationMute" m WHERE m."userId" = ` + user + ` AND m.type = ` + kind + `)`
}

// WithdrawLike убирает уведомление о лайке, когда его сняли.
func (s *Service) WithdrawLike(ctx context.Context, userID, actorID, postID int) {
	_, err := s.db.Exec(ctx, `DELETE FROM "Notification" WHERE "userId" = $1 AND "actorId" = $2 AND "postId" = $3 AND type = 'like'`,
		userID, actorID, postID)
	if err != nil {
		s.log.Error("не удалось убрать уведомление о лайке", "err", err)
	}
}

// List — уведомления текущего пользователя, новые сверху; beforeId — подгрузка старых.
func (s *Service) List(ctx context.Context, limit int, beforeID *int) ([]Notification, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	take := min(max(limit, 1), maxPage)
	rows, err := s.db.Query(ctx, selectView+`
		WHERE n."userId" = $1 AND ($2::int IS NULL OR n.id < $2)
		ORDER BY n.id DESC LIMIT $3`, sess.ID, beforeID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Notification{}
	for rows.Next() {
		n, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

// Unread — сколько непрочитанных.
func (s *Service) Unread(ctx context.Context) (int, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return 0, err
	}
	var count int
	err = s.db.QueryRow(ctx, `SELECT count(*)::int FROM "Notification" WHERE "userId" = $1 AND "readAt" IS NULL`, sess.ID).Scan(&count)
	return count, err
}

// MarkAllRead отмечает всё прочитанным; остальные вкладки сбрасывают счётчик.
func (s *Service) MarkAllRead(ctx context.Context) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE "Notification" SET "readAt" = $2 WHERE "userId" = $1 AND "readAt" IS NULL`,
		sess.ID, time.Now().UTC()); err != nil {
		return false, err
	}
	s.hub.ToUsers(ctx, "notificationsRead", map[string]any{}, sess.ID)
	return true, nil
}

// NotifyEpisode — вышла новая серия: уведомление каждому из users (у кого релиз в «Смотрю» или
// «Запланировано»). Одна вставка на всех, затем рассылка по сокету.
func (s *Service) NotifyEpisode(ctx context.Context, actorID, releaseID, episodeID int, text string, users []int) {
	rows, err := s.db.Query(ctx, `
		INSERT INTO "Notification" ("userId", "actorId", type, "releaseId", "episodeId", text)
		SELECT u, $1, 'episode', $2, $3, $4 FROM unnest($5::int[]) AS u
		WHERE u <> $1 AND NOT EXISTS (SELECT 1 FROM "Notification" WHERE "userId" = u AND type = 'episode' AND "episodeId" = $3)
		  AND `+notMuted("u", "'episode'")+`
		RETURNING id`, actorID, releaseID, episodeID, text, users)
	if err != nil {
		s.log.Error("не удалось записать уведомления о серии", "episode", episodeID, "err", err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil || len(ids) == 0 {
		return
	}
	list, err := s.db.Query(ctx, selectView+` WHERE n.id = ANY($1)`, ids)
	if err != nil {
		s.log.Error("не удалось прочитать уведомления о серии", "err", err)
		return
	}
	defer list.Close()
	for list.Next() {
		n, err := scan(list)
		if err != nil {
			s.log.Error("не удалось прочитать уведомление о серии", "err", err)
			return
		}
		var userID int
		if err := s.db.QueryRow(ctx, `SELECT "userId" FROM "Notification" WHERE id = $1`, n.ID).Scan(&userID); err == nil {
			s.hub.ToUsers(ctx, "notification", map[string]any{"notification": n}, userID)
			s.push.Send(userID, pushMessage(n))
		}
	}
}
