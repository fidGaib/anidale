// Package export — выгрузка «мои данные»: пользователь скачивает ZIP со всем, что сайт о нём хранит
// (ст. 14 152-ФЗ — право получить сведения о своих персональных данных; обещано в /privacy).
//
// Архив собирается на лету и отдаётся потоком: в нём JSON по разделам и README. Файлы (фото, видео,
// музыка) не копируются — в JSON лежат их адреса, по которым их можно скачать, пока аккаунт существует.
// Сообщения расшифровываются только для участника диалога. Пароль, токены сессий и служебные хеши
// в выгрузку не попадают.
package export

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/message"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/user"
)

// Policy — выгрузка тяжёлая: не чаще трёх раз в сутки на аккаунт.
var Policy = ratelimit.Policy{Max: 3, Window: 24 * time.Hour, Message: "Выгрузку можно скачать не больше трёх раз в сутки"}

type Service struct {
	db       *pgxpool.Pool
	users    *user.Service
	messages *message.Service
	limiter  *ratelimit.Limiter
	log      *slog.Logger
}

func New(db *pgxpool.Pool, users *user.Service, messages *message.Service, limiter *ratelimit.Limiter, log *slog.Logger) *Service {
	return &Service{db: db, users: users, messages: messages, limiter: limiter, log: log}
}

// section — файл архива: имя и запрос, который отдаёт JSON (обычно json_agg) по id пользователя ($1).
type section struct {
	file, query string
}

// rows — массив строк запроса в JSON; без строк — [].
func rows(query string) string {
	return `SELECT COALESCE(json_agg(t), '[]'::json) FROM (` + query + `) t`
}

var sections = []section{
	{"profile.json", `SELECT row_to_json(t) FROM (
		SELECT id, email, login, avatar, "backgroundImage", status, city, work, education, about, website,
		       "birthDate", role, "isActivated", "createdAt", "lastSeenAt",
		       "privacyConsentAt", "privacyConsentVersion", "deletionRequestedAt"
		FROM "User" WHERE id = $1) t`},
	{"privacy.json", `SELECT json_build_object(
		'settings', (SELECT row_to_json(p) FROM "UserPrivacy" p WHERE p."userId" = $1),
		'blacklist', (SELECT COALESCE(json_agg(json_build_object('userId', b."blockedId", 'login', u.login, 'since', b."createdAt")), '[]'::json)
		              FROM "UserBlock" b JOIN "User" u ON u.id = b."blockedId" WHERE b."userId" = $1),
		'notificationMutes', (SELECT COALESCE(json_agg(m), '[]'::json) FROM "NotificationMute" m WHERE m."userId" = $1))`},
	{"sessions.json", rows(`SELECT id, "createdAt", "lastUsedAt", "userAgent", ip FROM "Token" WHERE "userId" = $1 ORDER BY id`)},
	{"posts.json", rows(`SELECT p.id, p.date, p."editedAt", p.description, p.pinned, p.archived, p.views,
		p."repostOfId", p."communityId",
		(SELECT COALESCE(json_agg(json_build_object('high', i.high, 'original', i.original) ORDER BY i.id), '[]'::json)
		   FROM "PostImage" i WHERE i."postId" = p.id) AS images,
		(SELECT row_to_json(a) FROM (SELECT title, excerpt, content, cover, date, "editedAt" FROM "Article" WHERE "postId" = p.id) a) AS article
		FROM "Post" p WHERE p.owner = $1 ORDER BY p.id`)},
	{"comments.json", rows(`SELECT id, date, "editedAt", text, "postId", "parentId" FROM "Comment" WHERE "userId" = $1 ORDER BY id`)},
	{"likes.json", rows(`SELECT "postId", date FROM "Like" WHERE "userId" = $1 ORDER BY id`)},
	{"bookmarks.json", rows(`SELECT "postId", date FROM "Bookmark" WHERE "userId" = $1 ORDER BY id`)},
	{"poll-votes.json", rows(`SELECT v."pollId", o.text AS option FROM "PollVote" v JOIN "PollOption" o ON o.id = v."optionId" WHERE v."userId" = $1`)},
	{"anime-list.json", rows(`SELECT r.id AS "releaseId", r.title, e.status, e.score, e."createdAt", e."updatedAt"
		FROM "AnimeListEntry" e JOIN "AnimeRelease" r ON r.id = e."releaseId" WHERE e."userId" = $1 ORDER BY e."updatedAt"`)},
	{"anime-watch-progress.json", rows(`SELECT r.title, ep.number AS episode, w.position, w.duration, w.completed, w."updatedAt"
		FROM "AnimeWatchProgress" w JOIN "AnimeRelease" r ON r.id = w."releaseId" JOIN "AnimeEpisode" ep ON ep.id = w."episodeId"
		WHERE w."userId" = $1 ORDER BY w."updatedAt"`)},
	{"anime-episode-comments.json", rows(`SELECT c.id, c."createdAt", c.text, r.title, ep.number AS episode
		FROM "AnimeEpisodeComment" c JOIN "AnimeEpisode" ep ON ep.id = c."episodeId" JOIN "AnimeRelease" r ON r.id = ep."releaseId"
		WHERE c."userId" = $1 ORDER BY c.id`)},
	{"friends-and-subscriptions.json", `SELECT json_build_object(
		'following', (SELECT COALESCE(json_agg(json_build_object('userId', u.id, 'login', u.login, 'since', s."createdAt")), '[]'::json)
		              FROM "Subscription" s JOIN "User" u ON u.id = s."followingId" WHERE s."followerId" = $1),
		'followers', (SELECT COALESCE(json_agg(json_build_object('userId', u.id, 'login', u.login, 'since', s."createdAt")), '[]'::json)
		              FROM "Subscription" s JOIN "User" u ON u.id = s."followerId" WHERE s."followingId" = $1))`},
	{"communities.json", `SELECT json_build_object(
		'owner', (SELECT COALESCE(json_agg(json_build_object('id', c.id, 'name', c.name, 'createdAt', c."createdAt")), '[]'::json)
		          FROM "Community" c WHERE c."ownerId" = $1),
		'member', (SELECT COALESCE(json_agg(json_build_object('id', c.id, 'name', c.name, 'role', m.role, 'since', m.date)), '[]'::json)
		           FROM "CommunityMember" m JOIN "Community" c ON c.id = m."communityId" WHERE m."userId" = $1),
		'discussionMessages', (SELECT COALESCE(json_agg(json_build_object('topicId', d."topicId", 'date', d.date, 'text', d.text) ORDER BY d.id), '[]'::json)
		           FROM "DiscussionMessage" d WHERE d."authorId" = $1))`},
	{"photos.json", rows(`SELECT id, high, date, "communityId" FROM "Photo" WHERE "userId" = $1 ORDER BY id`)},
	{"videos.json", rows(`SELECT id, title, file, date, "communityId" FROM "Video" WHERE "ownerId" = $1 ORDER BY id`)},
	{"music.json", rows(`SELECT id, title, artist, file, date FROM "Music" WHERE owner = $1 ORDER BY id`)},
	{"stories.json", rows(`SELECT id, high, text, date, "expiresAt" FROM "Story" WHERE "userId" = $1 ORDER BY id`)},
	{"notifications.json", rows(`SELECT id, type, text, date, "readAt" FROM "Notification" WHERE "userId" = $1 ORDER BY id DESC LIMIT 1000`)},
}

const readme = `Выгрузка данных AniDale
=======================

Здесь всё, что сайт anidale.ru хранит о вашей учётной записи, на момент выгрузки (%s UTC).
Каждый файл — JSON (открывается любым текстовым редактором или браузером).

profile.json                    — профиль и согласие на обработку персональных данных
privacy.json                    — настройки приватности, чёрный список, отключённые уведомления
sessions.json                   — входы в аккаунт (браузер, IP-адрес, время)
posts.json                      — ваши записи и статьи; адреса картинок
comments.json, likes.json, bookmarks.json, poll-votes.json
anime-list.json                 — ваш список аниме и оценки
anime-watch-progress.json       — что и докуда вы смотрели
anime-episode-comments.json     — комментарии к сериям
friends-and-subscriptions.json  — подписки и подписчики
communities.json                — ваши сообщества и участие в них, сообщения в обсуждениях
photos.json, videos.json, music.json, stories.json — загруженные файлы (адреса для скачивания)
messages.json                   — личные сообщения (видимые вам)
notifications.json              — последние 1000 уведомлений

Пароль хранится только в виде необратимого хеша, поэтому в выгрузку не входит.
Файлы по адресам из JSON доступны, пока существует учётная запись: адрес вида /storage/... открывается
как https://anidale.ru/storage/...

Вопросы об обработке данных — см. https://anidale.ru/privacy
`

// Handler — GET /api/account/export: архив вошедшего пользователя.
func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		sess, err := s.users.Current(ctx)
		if err != nil {
			http.Error(w, "Войдите в аккаунт", http.StatusUnauthorized)
			return
		}
		if err := s.limiter.Throttle(ctx, "dataExport", Policy, sess.ID); err != nil {
			msg, _ := apperr.Public(err)
			http.Error(w, msg, http.StatusTooManyRequests)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()

		now := time.Now().UTC()
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="anidale-%d-%s.zip"`, sess.ID, now.Format("2006-01-02")))
		w.Header().Set("Cache-Control", "no-store")
		if err := s.Write(ctx, w, sess.ID, now); err != nil {
			// Заголовки уже ушли: архив оборвётся, клиент увидит битый файл. Пишем в журнал.
			s.log.Error("выгрузка данных", "user", sess.ID, "err", err)
			return
		}
		s.log.Info("выгрузка данных", "user", sess.ID)
	})
}

// Write пишет архив пользователя userID в w.
func (s *Service) Write(ctx context.Context, w io.Writer, userID int, now time.Time) error {
	zw := zip.NewWriter(w)
	add := func(name string, data []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err := add("README.txt", []byte(fmt.Sprintf(readme, now.Format("2006-01-02 15:04")))); err != nil {
		return err
	}
	for _, sec := range sections {
		var raw json.RawMessage
		if err := s.db.QueryRow(ctx, sec.query, userID).Scan(&raw); err != nil {
			return fmt.Errorf("%s: %w", sec.file, err)
		}
		if err := add(sec.file, indent(raw)); err != nil {
			return err
		}
	}
	convs, err := s.messages.Export(ctx, userID)
	if err != nil {
		return fmt.Errorf("messages.json: %w", err)
	}
	data, err := json.MarshalIndent(convs, "", "  ")
	if err != nil {
		return err
	}
	if err := add("messages.json", data); err != nil {
		return err
	}
	return zw.Close()
}

// indent — JSON из базы с отступами: файл читают люди.
func indent(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte("null")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return raw
	}
	return out
}
