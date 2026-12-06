package user

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/config"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/user/userdb"
)

// ---------- Активные сеансы ----------

// touchEvery — как часто обновлять «последнюю активность» сеанса: не на каждый запрос.
const touchEvery = 5 * time.Minute

// SessionInfo — один вход в аккаунт (строка "Token"), как его видит владелец.
type SessionInfo struct {
	ID int
	// Browser и OS — из User-Agent; Mobile — телефон или планшет
	Browser    string
	OS         string
	Mobile     bool
	IP         string // замаскированный
	CreatedAt  time.Time
	LastUsedAt time.Time
	Current    bool
}

// touch записывает активность сеанса, если прошло touchEvery или сменился адрес.
func (s *Service) touch(ctx context.Context, row userdb.SessionByTokenRow) {
	ip := httpx.FromContext(ctx).IP()
	now := time.Now().UTC()
	if now.Sub(row.LastUsedAt) < touchEvery && row.Ip == ip {
		return
	}
	if err := s.q.TouchToken(context.WithoutCancel(ctx), userdb.TouchTokenParams{ID: row.TokenID, LastUsedAt: now, Ip: ip}); err != nil {
		s.log.Warn("не удалось обновить активность сеанса", "err", err)
	}
}

// Sessions — активные сеансы текущего пользователя, текущий первым.
func (s *Service) Sessions(ctx context.Context) ([]SessionInfo, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListSessions(ctx, userdb.ListSessionsParams{
		UserID:  sess.ID,
		Current: httpx.FromContext(ctx).Cookie(cookieRefresh),
		Since:   time.Now().UTC().Add(-config.RefreshTTL),
	})
	if err != nil {
		return nil, err
	}
	list := make([]SessionInfo, 0, len(rows))
	for _, r := range rows {
		ua := ParseUserAgent(r.UserAgent)
		list = append(list, SessionInfo{ID: r.ID, Browser: ua.Browser, OS: ua.OS, Mobile: ua.Mobile, IP: MaskIP(r.Ip),
			CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Current: r.Current})
	}
	return list, nil
}

// EndSession завершает один из своих сеансов (не текущий: для него есть «Выйти»).
func (s *Service) EndSession(ctx context.Context, id int) (bool, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	n, err := s.q.DeleteSession(ctx, userdb.DeleteSessionParams{ID: id, UserID: sess.ID, Current: httpx.FromContext(ctx).Cookie(cookieRefresh)})
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, apperr.New("Сеанс не найден или уже завершён")
	}
	return true, nil
}

// EndOtherSessions завершает все сеансы, кроме текущего; возвращает, сколько завершено.
func (s *Service) EndOtherSessions(ctx context.Context) (int, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return 0, err
	}
	n, err := s.q.DeleteOtherSessions(ctx, userdb.DeleteOtherSessionsParams{UserID: sess.ID, Current: httpx.FromContext(ctx).Cookie(cookieRefresh)})
	return int(n), err
}

// ---------- Удаление аккаунта ----------

// DeletionGrace — сколько дней удаление можно отменить, войдя в аккаунт снова.
const DeletionGrace = 7 * 24 * time.Hour

// DeletedLogin — имя, под которым удалённый пользователь виден в чужих диалогах и комментариях.
const DeletedLogin = "Удалённый пользователь"

// DeleteConfirmWord — подтверждение удаления аккаунта без пароля (вход только через соцсеть).
const DeleteConfirmWord = "удалить"

// DeleteAccount — заявка на удаление своего аккаунта (с паролем; без пароля — словом DeleteConfirmWord). Все сеансы завершаются,
// страница сразу скрыта; через DeletionGrace данные стираются (PurgeDue). Возвращает время удаления.
func (s *Service) DeleteAccount(ctx context.Context, pass string) (time.Time, error) {
	sess, err := s.Current(ctx)
	if err != nil {
		return time.Time{}, err
	}
	// Тот же лимит, что у смены пароля: подбирать пароль через удаление нельзя
	if err := s.limiter.Throttle(ctx, "passwordChange", ratelimit.PasswordChange, sess.ID); err != nil {
		return time.Time{}, err
	}
	stored, err := s.q.PasswordHash(ctx, sess.ID)
	if err != nil {
		return time.Time{}, err
	}
	if stored == "" {
		// Аккаунт из соцсети без пароля: подтверждение — слово «удалить»
		if !strings.EqualFold(strings.TrimSpace(pass), DeleteConfirmWord) {
			return time.Time{}, apperr.New("Введите слово «" + DeleteConfirmWord + "»")
		}
	} else if pass == "" {
		return time.Time{}, apperr.New("Введите пароль")
	} else if !s.pw.Verify(pass, stored) {
		return time.Time{}, apperr.New("Пароль указан неверно")
	}
	now := time.Now().UTC()
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.RequestDeletion(ctx, userdb.RequestDeletionParams{ID: sess.ID, DeletionRequestedAt: &now}); err != nil {
			return err
		}
		return q.DeleteUserTokens(ctx, sess.ID)
	})
	if err != nil {
		return time.Time{}, err
	}
	if _, err := s.Logout(ctx); err != nil {
		return time.Time{}, err
	}
	return now.Add(DeletionGrace), nil
}

// RunPurger раз в час стирает аккаунты, у которых истёк срок восстановления.
func (s *Service) RunPurger(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if n, err := s.PurgeDue(ctx, time.Now().UTC()); err != nil {
			s.log.Error("не удалось удалить аккаунты", "err", err)
		} else if n > 0 {
			s.log.Info("аккаунты удалены", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// PurgeDue стирает аккаунты, заявка на удаление которых старше DeletionGrace (на момент now).
func (s *Service) PurgeDue(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.UTC().Add(-DeletionGrace)
	done := 0
	for {
		ids, err := s.q.DueDeletions(ctx, &cutoff)
		if err != nil || len(ids) == 0 {
			return done, err
		}
		for _, id := range ids {
			if err := s.purge(ctx, id, cutoff, now.UTC()); err != nil {
				return done, err
			}
			done++
		}
	}
}

// purgeStatements — что стирается вместе с аккаунтом ($1 — id). Записи на своей стене, альбомы,
// истории, подписки, лайки, закладки, уведомления, участие в сообществах, списки аниме.
// Остаётся то, что нужно другим: сообщения в диалогах, комментарии, обсуждения и записи в сообществах,
// сами сообщества — их автор становится «Удалённым пользователем».
// Новая таблица с userId: добавьте её сюда, если её строки — личные данные человека.
var purgeStatements = []string{
	// Видео и музыка своих записей и альбомов (в записях сообществ остаются)
	`DELETE FROM "Video" WHERE "ownerId" = $1 AND "communityId" IS NULL
	   AND ("postId" IS NULL OR "postId" IN (SELECT id FROM "Post" WHERE owner = $1 AND "communityId" IS NULL))`,
	`DELETE FROM "Music" WHERE owner = $1 AND "communityId" IS NULL
	   AND ("postId" IS NULL OR "postId" IN (SELECT id FROM "Post" WHERE owner = $1 AND "communityId" IS NULL))`,
	// Чужие репосты удалённых записей показывают «запись удалена»
	`UPDATE "Post" SET "repostDeleted" = true
	   WHERE "repostOfId" IN (SELECT id FROM "Post" WHERE owner = $1 AND "communityId" IS NULL)`,
	`DELETE FROM "PostImage" WHERE "postId" IN (SELECT id FROM "Post" WHERE owner = $1 AND "communityId" IS NULL)`,
	`DELETE FROM "Post" WHERE owner = $1 AND "communityId" IS NULL`,
	`DELETE FROM "Photo" WHERE "userId" = $1 AND "communityId" IS NULL`,
	`DELETE FROM "Story" WHERE "userId" = $1 AND "communityId" IS NULL`,
	`DELETE FROM "Subscription" WHERE "followerId" = $1 OR "followingId" = $1`,
	`DELETE FROM "Notification" WHERE "userId" = $1 OR "actorId" = $1`,
	`DELETE FROM "WatchParty" WHERE "hostId" = $1`,
	`DELETE FROM "Like" WHERE "userId" = $1`,
	`DELETE FROM "SavedVideo" WHERE "userId" = $1`,
	`DELETE FROM "SavedPhoto" WHERE "userId" = $1`,
	`DELETE FROM "Bookmark" WHERE "userId" = $1`,
	`DELETE FROM "PostReport" WHERE "userId" = $1`,
	`DELETE FROM "StoryView" WHERE "userId" = $1`,
	`DELETE FROM "PostView" WHERE "userId" = $1`,
	`DELETE FROM "MessageReaction" WHERE "userId" = $1`,
	`DELETE FROM "CommunityMember" WHERE "userId" = $1`,
	`DELETE FROM "CommunityRequest" WHERE "userId" = $1`,
	`DELETE FROM "CommunityContact" WHERE "userId" = $1`,
	`DELETE FROM "AnimeListEntry" WHERE "userId" = $1`,
	`DELETE FROM "AnimeWatchProgress" WHERE "userId" = $1`,
	`DELETE FROM "WatchPartyMember" WHERE "userId" = $1`,
	// Пересланные от него сообщения хранят копию имени
	`UPDATE "Message" SET "fwdLogin" = '` + DeletedLogin + `' WHERE "fwdUserId" = $1`,
	`DELETE FROM "Token" WHERE "userId" = $1`,
	`DELETE FROM "EmailToken" WHERE "userId" = $1`,
}

// purge стирает один аккаунт: данные — в транзакции, файлы — после неё, если они больше никому не нужны.
func (s *Service) purge(ctx context.Context, id int, cutoff, now time.Time) error {
	var files []userdb.PurgeFilesRow
	err := db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// Человек мог войти и отменить удаление, пока шла очередь
		if _, err := q.LockDueDeletion(ctx, userdb.LockDueDeletionParams{ID: id, DeletionRequestedAt: &cutoff}); err != nil {
			if db.IsNoRows(err) {
				return nil
			}
			return err
		}
		var err error
		if files, err = q.PurgeFiles(ctx, id); err != nil {
			return err
		}
		for _, stmt := range purgeStatements {
			if _, err := tx.Exec(ctx, stmt, id); err != nil {
				return err
			}
		}
		return q.AnonymizeUser(ctx, userdb.AnonymizeUserParams{ID: id, Login: DeletedLogin, Now: now})
	})
	if err != nil {
		return err
	}
	s.removeUnused(context.WithoutCancel(ctx), files)
	return nil
}

// removeUnused удаляет файлы, на которые больше не ссылается ни одна запись: одинаковые загрузки —
// общий файл. Если проверить не удалось, файл остаётся: лишний файл лучше пропавшей картинки.
func (s *Service) removeUnused(ctx context.Context, files []userdb.PurgeFilesRow) {
	if s.files == nil {
		return
	}
	seen := map[string]bool{}
	for _, f := range files {
		if f.Path == "" || seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		switch f.Kind {
		case "image":
			if used, err := s.q.ImageUsed(ctx, f.Path); err == nil && !used {
				s.files.Remove(f.Path, ".webp")
			}
		case "file", "hls":
			used, err := s.q.MediaFileUsed(ctx, f.Path)
			if err != nil || used {
				continue
			}
			if f.Kind == "hls" {
				s.files.RemoveDir(f.Path)
			} else {
				s.files.Remove(f.Path, "")
			}
			_ = s.q.ForgetFileHash(ctx, f.Path)
		}
	}
}
