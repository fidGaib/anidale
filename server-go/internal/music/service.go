// Package music — музыка: треки профилей и сообществ, общая лента треков, загрузка и копии.
package music

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"anidale/internal/community"
	"anidale/internal/content"
	"anidale/internal/music/musicdb"
	"anidale/internal/notify"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/cache"
	"anidale/internal/platform/db"
	"anidale/internal/platform/filehash"
	"anidale/internal/platform/storage"
	"anidale/internal/realtime"
	searchindex "anidale/internal/search"
	"anidale/internal/user"
)

const (
	// MaxSize — один аудиофайл: как любой файл пользователя, до 2 ГБ.
	MaxSize    = storage.MaxUserFile
	maxPage    = 50
	maxText    = 100
	cacheTTL   = time.Minute
	unknownArt = "Неизвестный исполнитель"
)

// PostVisibility — видна ли запись (её даёт модуль записей).
type PostVisibility interface {
	CanSee(ctx context.Context, postID, viewer int) (bool, error)
}

type Service struct {
	// finder — полнотекстовый поиск (сервис search); nil или недоступен — поиск по подстроке
	finder      *searchindex.Service
	q           *musicdb.Queries
	users       *user.Service
	communities *community.Access
	notify      *notify.Service
	posts       PostVisibility
	files       *storage.Root
	hashes      *filehash.Index // nil — одинаковые файлы хранятся копиями
	cache       *cache.Versioned
	hub         *realtime.Hub
}

// SetRealtime подключает рассылку событий о новых треках.
func (s *Service) SetRealtime(hub *realtime.Hub) { s.hub = hub }

func NewService(pool *pgxpool.Pool, rdb *redis.Client, users *user.Service, communities *community.Access,
	notifications *notify.Service, files *storage.Root, log *slog.Logger) *Service {
	return &Service{q: musicdb.New(pool), users: users, communities: communities, notify: notifications, files: files,
		cache: cache.NewVersioned(rdb, "anidale:go:music", cacheTTL, log)}
}

// SetPosts подключает проверку видимости записей.
func (s *Service) SetPosts(posts PostVisibility) { s.posts = posts }

func pageOf(limit, page int) (take, skip int) {
	take = min(max(limit, 1), maxPage)
	return take, max(page, 0) * take
}

func track(id int, title, artist, file string, size int, image string, date time.Time, owner int, login, avatar string) content.Music {
	return content.Music{ID: id, Title: title, Artist: artist, File: file, Size: size, Image: image, Date: date,
		User: &content.Owner{ID: owner, Login: login, Avatar: avatar}}
}

// DetectAudio — формат по первым байтам. Расширение выбирает сервер, поэтому под видом аудио
// нельзя положить html/svg/js.
func DetectAudio(b []byte) (storage.Format, bool) {
	if len(b) < 12 {
		return storage.Format{}, false
	}
	switch {
	case bytes.HasPrefix(b, []byte("ID3")):
		return storage.Format{Ext: "mp3", Type: "audio/mpeg"}, true
	case bytes.HasPrefix(b, []byte("OggS")):
		return storage.Format{Ext: "ogg", Type: "audio/ogg"}, true
	case bytes.HasPrefix(b, []byte("fLaC")):
		return storage.Format{Ext: "flac", Type: "audio/flac"}, true
	case bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WAVE":
		return storage.Format{Ext: "wav", Type: "audio/wav"}, true
	case string(b[4:8]) == "ftyp":
		return storage.Format{Ext: "m4a", Type: "audio/mp4"}, true
	case bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return storage.Format{Ext: "weba", Type: "audio/webm"}, true
	case b[0] == 0xff && b[1]&0xe0 == 0xe0:
		if b[1]&0x06 == 0 {
			return storage.Format{Ext: "aac", Type: "audio/aac"}, true
		}
		return storage.Format{Ext: "mp3", Type: "audio/mpeg"}, true
	}
	return storage.Format{}, false
}

// SetHashes подключает поиск одинаковых файлов: тот же трек, загруженный ещё раз, не хранится второй копией.
func (s *Service) SetHashes(x *filehash.Index) { s.hashes = x }

// Store сохраняет аудиофайл в music/ и отправляет его в бакет (в фоне: пока не ушёл, отдаётся с диска).
// reused — такой же файл уже был: вернулся его путь, а новая копия удалена. Чужой общий файл
// при ошибке удалять нельзя — это делает только RemoveFilesIfUnused.
func (s *Service) Store(ctx context.Context, src io.Reader) (saved storage.Saved, reused bool, err error) {
	saved, err = s.files.Save(src, "music", MaxSize, DetectAudio,
		"Размер файла больше 2 ГБ",
		"Можно загружать только аудио (mp3, ogg, wav, flac, m4a, aac, webm)")
	if err != nil {
		return saved, false, err
	}
	if file, ok := s.hashes.Find(ctx, "music", saved.SHA256); ok {
		s.files.Remove(saved.File, "")
		saved.File = file
		return saved, true, nil
	}
	s.hashes.Remember(ctx, "music", saved.SHA256, saved.File)
	s.files.PublishAsync(saved.File)
	return saved, false, nil
}

func cut(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxText {
		s = string([]rune(s)[:maxText])
	}
	return s
}

// ---------- Списки ----------

// User — треки профиля, новые сверху.
func (s *Service) User(ctx context.Context, owner, limit, page int) ([]content.Music, error) {
	take, skip := pageOf(limit, page)
	return cache.Load(ctx, s.cache, fmt.Sprintf("user:%d:%d:%d", owner, take, skip), func() ([]content.Music, error) {
		rows, err := s.q.UserMusic(ctx, musicdb.UserMusicParams{Owner: owner, Take: take, Skip: skip})
		if err != nil {
			return nil, err
		}
		list := make([]content.Music, len(rows))
		for i, r := range rows {
			list[i] = track(r.ID, r.Title, r.Artist, r.File, r.Size, r.Image, r.Date, r.Owner, r.OwnerLogin, r.OwnerAvatar)
		}
		return list, nil
	})
}

// Community — треки сообщества; закрытое показывает их только участникам.
func (s *Service) Community(ctx context.Context, communityID, limit, page int) ([]content.Music, error) {
	ok, err := s.communities.CanView(ctx, communityID, s.users.OptionalID(ctx))
	if err != nil || !ok {
		return []content.Music{}, err
	}
	take, skip := pageOf(limit, page)
	return cache.Load(ctx, s.cache, fmt.Sprintf("community:%d:%d:%d", communityID, take, skip), func() ([]content.Music, error) {
		rows, err := s.q.CommunityMusic(ctx, musicdb.CommunityMusicParams{Community: communityID, Take: take, Skip: skip})
		if err != nil {
			return nil, err
		}
		list := make([]content.Music, len(rows))
		for i, r := range rows {
			list[i] = track(r.ID, r.Title, r.Artist, r.File, r.Size, r.Image, r.Date, r.Owner, r.OwnerLogin, r.OwnerAvatar)
		}
		return list, nil
	})
}

// All — вся музыка сайта; один файл, добавленный в несколько профилей, показывается один раз.
func (s *Service) All(ctx context.Context, limit, page int) ([]content.Music, error) {
	return s.Search(ctx, limit, page, "")
}

// Search — музыка сайта с поиском по названию и исполнителю.
func (s *Service) Search(ctx context.Context, limit, page int, search string) ([]content.Music, error) {
	take, skip := pageOf(limit, page)
	search = strings.TrimSpace(search)
	hits, indexed := s.finder.Hits(ctx, searchindex.Music, search)
	// Ответы индекса и поиска по подстроке кэшируются раздельно: они могут различаться
	return cache.Load(ctx, s.cache, fmt.Sprintf("all:%d:%d:%v:%s", take, skip, indexed, search), func() ([]content.Music, error) {
		rows, err := s.q.AllMusic(ctx, musicdb.AllMusicParams{Take: take, Skip: skip, Search: escapeLike(search),
			Indexed: indexed, Hits: hits})
		if err != nil {
			return nil, err
		}
		list := make([]content.Music, len(rows))
		for i, r := range rows {
			list[i] = track(r.ID, r.Title, r.Artist, r.File, r.Size, r.Image, r.Date, r.Owner, r.OwnerLogin, r.OwnerAvatar)
		}
		return list, nil
	})
}

// Count — сколько разных треков находит поиск.
func (s *Service) Count(ctx context.Context, search string) (int, error) {
	search = strings.TrimSpace(search)
	hits, indexed := s.finder.Hits(ctx, searchindex.Music, search)
	return cache.Load(ctx, s.cache, fmt.Sprintf("count:%v:%s", indexed, search), func() (int, error) {
		return s.q.CountMusic(ctx, musicdb.CountMusicParams{Search: escapeLike(search), Indexed: indexed, Hits: hits})
	})
}

// RemoveCommunityTracks — треки удалённого сообщества и их файлы, если они больше никому не нужны.
func (s *Service) RemoveCommunityTracks(ctx context.Context, communityID int) error {
	files, err := s.q.CommunityTrackFiles(ctx, &communityID)
	if err != nil {
		return err
	}
	if err := s.q.DeleteCommunityTracks(ctx, &communityID); err != nil {
		return err
	}
	s.cache.Invalidate(ctx)
	s.RemoveFilesIfUnused(ctx, files...)
	return nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// MyFiles — файлы треков текущего пользователя: по ним клиент отмечает «уже в моей музыке».
func (s *Service) MyFiles(ctx context.Context) ([]string, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	return cache.Load(ctx, s.cache, fmt.Sprintf("mine:%d", sess.ID), func() ([]string, error) {
		return s.q.MyMusicFiles(ctx, sess.ID)
	})
}

// ---------- Изменения ----------

// Create загружает трек в свой профиль или в сообщество (нужны права публикации).
func (s *Service) Create(ctx context.Context, title string, artist *string, src io.Reader, communityID *int) (*content.Music, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if communityID != nil && *communityID != 0 {
		ok, err := s.communities.CanPublish(ctx, *communityID, sess.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.New("Добавлять музыку в сообщество могут только администраторы и редакторы")
		}
	} else {
		communityID = nil
	}
	cleanTitle := cut(title)
	if cleanTitle == "" {
		return nil, apperr.New("Укажите название трека")
	}
	cleanArtist := unknownArt
	if artist != nil && cut(*artist) != "" {
		cleanArtist = cut(*artist)
	}
	saved, _, err := s.Store(ctx, src)
	if err != nil {
		return nil, err
	}
	row, err := s.q.InsertMusic(ctx, musicdb.InsertMusicParams{Title: cleanTitle, Artist: cleanArtist, File: saved.File,
		Size: int(saved.Size), Owner: sess.ID, CommunityId: communityID})
	if err != nil {
		// Файл может быть общим (такой же трек уже есть у других): удаляется, только если не нужен
		s.RemoveFilesIfUnused(context.WithoutCancel(ctx), saved.File)
		return nil, err
	}
	s.cache.Invalidate(ctx)
	m := track(row.ID, cleanTitle, cleanArtist, saved.File, int(saved.Size), "", row.Date, sess.ID, sess.Login, sess.Avatar)
	if communityID == nil {
		s.hub.ToAll(ctx, "newMusic", map[string]any{"music": m})
	}
	return &m, nil
}

// Add копирует чужой трек в свой профиль. Файл общий, в хранилище не дублируется.
func (s *Service) Add(ctx context.Context, id int) (*content.Music, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	notFound := apperr.New("Трек не найден")
	src, err := s.q.MusicByID(ctx, id)
	if db.IsNoRows(err) || (err == nil && src.File == "") {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	if src.CommunityId != nil {
		if ok, err := s.communities.CanView(ctx, *src.CommunityId, sess.ID); err != nil || !ok {
			return nil, notFound
		}
	}
	if src.PostId != nil {
		if ok, err := s.posts.CanSee(ctx, *src.PostId, sess.ID); err != nil || !ok {
			return nil, notFound
		}
	}
	already := apperr.New("Этот трек уже в вашем профиле")
	if src.Owner == sess.ID && src.CommunityId == nil && src.PostId == nil {
		return nil, already
	}
	if owns, err := s.q.OwnsTrackFile(ctx, musicdb.OwnsTrackFileParams{Owner: sess.ID, File: src.File}); err != nil || owns {
		if err != nil {
			return nil, err
		}
		return nil, already
	}
	row, err := s.q.InsertMusic(ctx, musicdb.InsertMusicParams{Title: src.Title, Artist: src.Artist, File: src.File,
		Size: src.Size, Owner: sess.ID})
	if err != nil {
		return nil, err
	}
	s.cache.Invalidate(ctx)
	if src.CommunityId == nil && src.PostId == nil {
		s.notify.Notify(ctx, src.Owner, sess.ID, "track", notify.Data{Text: src.Title})
	}
	m := track(row.ID, src.Title, src.Artist, src.File, src.Size, "", row.Date, sess.ID, sess.Login, sess.Avatar)
	return &m, nil
}

// Remove удаляет трек: свой или трек сообщества (нужны права на содержимое).
func (s *Service) Remove(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	m, err := s.q.MusicByID(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Трек не найден")
	}
	if err != nil {
		return false, err
	}
	allowed := m.Owner == sess.ID
	if !allowed && m.CommunityId != nil {
		if allowed, err = s.communities.CanManageContent(ctx, *m.CommunityId, sess.ID); err != nil {
			return false, err
		}
	}
	if m.PostId != nil {
		return false, apperr.New("Трек прикреплён к записи: удалите запись")
	}
	if !allowed {
		return false, apperr.New("Нет доступа")
	}
	if err := s.q.DeleteMusic(ctx, id); err != nil {
		return false, err
	}
	s.cache.Invalidate(ctx)
	s.RemoveFilesIfUnused(ctx, m.File)
	return true, nil
}

// RemoveMine убирает из профиля все записи с этим файлом: и свою загрузку, и добавленную копию.
func (s *Service) RemoveMine(ctx context.Context, file string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	if file == "" {
		return false, apperr.New("Трек не найден")
	}
	n, err := s.q.DeleteMyTrack(ctx, musicdb.DeleteMyTrackParams{Owner: sess.ID, File: file})
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, apperr.New("Трека нет в вашем профиле")
	}
	s.cache.Invalidate(ctx)
	s.RemoveFilesIfUnused(ctx, file)
	return true, nil
}

// RemoveFilesIfUnused — файл могут использовать копии в других профилях: удаляем его только вместе с последней записью.
func (s *Service) RemoveFilesIfUnused(ctx context.Context, files ...string) {
	for _, f := range files {
		if f == "" {
			continue
		}
		if used, err := s.q.MusicFileUsed(ctx, f); err == nil && !used {
			s.files.Remove(f, "")
			s.hashes.Forget(ctx, f)
		}
	}
}

// OwnTracks — свои треки из профиля по id (для прикрепления копий к записи).
func (s *Service) OwnTracks(ctx context.Context, owner int, ids []int) ([]musicdb.OwnTracksRow, error) {
	return s.q.OwnTracks(ctx, musicdb.OwnTracksParams{Ids: ids, Owner: owner})
}

// SetSearch подключает полнотекстовый поиск.
func (s *Service) SetSearch(finder *searchindex.Service) { s.finder = finder }
