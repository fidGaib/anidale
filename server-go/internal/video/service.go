// Package video — видео пользователей: альбом, ролики из записей, сохранённые, загрузка.
// Сжатие в AV1 после загрузки делает воркер (этап 6); пока новое видео раздаётся как загружено.
package video

import (
	"context"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community"
	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/filehash"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/storage"
	"anidale/internal/user"
	"anidale/internal/video/videodb"
)

// MaxSize — видео к записи или в альбом: до 2 ГБ, как любой файл пользователя (storage.MaxUserFile).
const MaxSize = storage.MaxUserFile

// HLSDir — каталог HLS видео пользователей: videos/hls/<uuid>/{av1.m3u8, a1080/…, a0/…}.
const HLSDir = "videos/hls"

// PostVisibility — видна ли запись (её даёт модуль записей; интерфейс, чтобы не было цикла пакетов).
type PostVisibility interface {
	CanSee(ctx context.Context, postID, viewer int) (bool, error)
}

type Service struct {
	q           *videodb.Queries
	users       *user.Service
	communities *community.Access
	posts       PostVisibility
	limiter     *ratelimit.Limiter
	files       *storage.Root
	transcoder  Nudger
	hashes      *filehash.Index // nil — одинаковые ролики хранятся копиями
	// uploads — можно загружать новые видео (VIDEO_UPLOAD). Выключено — уже загруженные смотрятся как раньше
	uploads bool
}

// ErrUploadsOff — загрузка видео выключена на этом сервере.
var ErrUploadsOff = apperr.New("Загрузка видео временно отключена")

// SetUploads разрешает загрузку новых видео.
func (s *Service) SetUploads(on bool) { s.uploads = on }

// Uploads — можно ли сейчас загружать видео.
func (s *Service) Uploads() bool { return s != nil && s.uploads }

// Nudger — очередь сжатия видео: новое видео начинает сжиматься сразу.
type Nudger interface{ Nudge() }

type noNudge struct{}

func (noNudge) Nudge() {}

// SetTranscoder подключает очередь сжатия (без неё видео раздаются как загружены).
func (s *Service) SetTranscoder(t Nudger) { s.transcoder = t }

// Nudge — сообщить очереди сжатия о новом видео.
func (s *Service) Nudge() { s.transcoder.Nudge() }

func NewService(pool *pgxpool.Pool, users *user.Service, communities *community.Access, limiter *ratelimit.Limiter, files *storage.Root) *Service {
	return &Service{q: videodb.New(pool), users: users, communities: communities, limiter: limiter, files: files,
		transcoder: noNudge{}}
}

// SetPosts подключает проверку видимости записей (модуль записей создаётся после видео).
func (s *Service) SetPosts(posts PostVisibility) { s.posts = posts }

func page(limit, offset *int) (take, skip int) {
	take = 30
	if limit != nil {
		take = *limit
	}
	if offset != nil {
		skip = max(*offset, 0)
	}
	return min(max(take, 1), 100), skip
}

// Count — сколько видео на странице профиля видит просматривающий.
func (s *Service) Count(ctx context.Context, id int) (int, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return 0, err
	}
	return s.q.CountProfileVideos(ctx, videodb.CountProfileVideosParams{Owner: id, Viewer: s.users.OptionalID(ctx)})
}

func card(id int, title, file, av1, hls string, size int, typ string, ownerID int, login, avatar string, postID *int) content.Video {
	return content.Video{ID: id, Title: title, File: file, FileAv1: av1, Hls: hls, Size: size, Type: typ, PostID: postID,
		User: content.Owner{ID: ownerID, Login: login, Avatar: avatar}}
}

// Profile — видео профиля: альбом и ролики из записей. Архивные записи видны только владельцу.
func (s *Service) Profile(ctx context.Context, id int, limit, offset *int) ([]content.Video, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.ProfileVideos(ctx, videodb.ProfileVideosParams{Owner: id, Viewer: s.users.OptionalID(ctx), Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]content.Video, len(rows))
	for i, r := range rows {
		list[i] = card(r.ID, r.Title, r.File, r.FileAv1, r.Hls, r.Size, r.Type, r.OwnerId, r.OwnerLogin, r.OwnerAvatar, r.PostId)
		list[i].Date, list[i].Saved = r.Date, r.Saved
	}
	return list, nil
}

// Community — видео сообщества; закрытое показывает их только участникам.
func (s *Service) Community(ctx context.Context, id int, limit, offset *int) ([]content.Video, error) {
	viewer := s.users.OptionalID(ctx)
	if ok, err := s.communities.CanView(ctx, id, viewer); err != nil || !ok {
		return []content.Video{}, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.CommunityVideos(ctx, videodb.CommunityVideosParams{Community: id, Viewer: viewer, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]content.Video, len(rows))
	for i, r := range rows {
		list[i] = card(r.ID, r.Title, r.File, r.FileAv1, r.Hls, r.Size, r.Type, r.OwnerId, r.OwnerLogin, r.OwnerAvatar, r.PostId)
		list[i].Date, list[i].Saved = r.Date, r.Saved
	}
	return list, nil
}

// All — видео всех пользователей для ленты видео.
func (s *Service) All(ctx context.Context, limit, offset *int) ([]content.Video, error) {
	take, skip := page(limit, offset)
	rows, err := s.q.AllVideos(ctx, videodb.AllVideosParams{Viewer: s.users.OptionalID(ctx), Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]content.Video, len(rows))
	for i, r := range rows {
		list[i] = card(r.ID, r.Title, r.File, r.FileAv1, r.Hls, r.Size, r.Type, r.OwnerId, r.OwnerLogin, r.OwnerAvatar, r.PostId)
		list[i].Date, list[i].Saved = r.Date, r.Saved
	}
	return list, nil
}

// Saved — альбом сохранённых видео текущего пользователя.
func (s *Service) Saved(ctx context.Context, limit, offset *int) ([]content.Video, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.SavedVideos(ctx, videodb.SavedVideosParams{Viewer: sess.ID, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]content.Video, len(rows))
	for i, r := range rows {
		list[i] = card(r.ID, r.Title, r.File, r.FileAv1, r.Hls, r.Size, r.Type, r.OwnerId, r.OwnerLogin, r.OwnerAvatar, r.PostId)
		savedAt := r.SavedAt
		list[i].Date, list[i].Saved, list[i].SavedAt = r.Date, true, &savedAt
	}
	return list, nil
}

// Stored — видеофайл в хранилище, ещё не привязанный к записи.
type Stored struct {
	File  string
	Size  int
	Type  string
	Title string
	// Reused — такой же ролик уже был: File и сжатые файлы — его, состояние сжатия тоже его.
	// Общий файл при ошибке удаляет только RemoveFilesIfUnused, не Discard.
	Reused    bool
	FileAv1   string
	Hls       string
	Transcode string
}

// SetHashes подключает поиск одинаковых файлов: тот же ролик, загруженный ещё раз, не хранится
// второй копией и не сжимается заново.
func (s *Service) SetHashes(x *filehash.Index) { s.hashes = x }

// Store сохраняет видео (до 2 ГБ) в videos/. Формат — по содержимому.
func (s *Service) Store(ctx context.Context, src io.Reader, name string) (Stored, error) {
	if !s.Uploads() {
		return Stored{}, ErrUploadsOff
	}
	saved, err := s.files.Save(src, "videos", MaxSize,
		func(head []byte) (storage.Format, bool) {
			f, ok := media.Detect(head)
			return storage.Format{Ext: f.Ext, Type: f.Type}, ok
		},
		"Размер видео больше 2 ГБ", "Можно загружать только видео (mp4, webm, ogv)")
	if err != nil {
		return Stored{}, err
	}
	if file, ok := s.hashes.Find(ctx, "videos", saved.SHA256); ok {
		// Берём готовую запись целиком: после сжатия файл — уже сжатый mp4, рядом AV1 и HLS
		if v, err := s.q.VideoCopyByFile(ctx, file); err == nil {
			s.files.Remove(saved.File, "")
			return Stored{File: v.File, Size: v.Size, Type: v.Type, Title: TitleFromName(name), Reused: true,
				FileAv1: v.FileAv1, Hls: v.Hls, Transcode: v.Transcode}, nil
		}
	}
	s.hashes.Remember(ctx, "videos", saved.SHA256, saved.File)
	return Stored{File: saved.File, Size: int(saved.Size), Type: saved.Format.Type, Title: TitleFromName(name),
		Transcode: "pending"}, nil
}

// Discard удаляет сохранённый файл, если запись так и не создалась.
func (s *Service) Discard(file string) { s.files.Remove(file, "") }

// TitleFromName — название видео по имени файла: без расширения, не длиннее 120 символов.
func TitleFromName(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	if name == "" {
		return "Видео"
	}
	return name
}

// Create загружает видео в свой альбом или альбом сообщества (нужны права публикации).
func (s *Service) Create(ctx context.Context, src io.Reader, name string, title *string, communityID *int) (*content.Video, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "upload", ratelimit.Upload, sess.ID); err != nil {
		return nil, err
	}
	if communityID != nil && *communityID != 0 {
		ok, err := s.communities.CanPublish(ctx, *communityID, sess.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.New("Добавлять видео в сообщество могут только администраторы")
		}
	} else {
		communityID = nil
	}
	stored, err := s.Store(ctx, src, name)
	if err != nil {
		return nil, err
	}
	videoTitle := stored.Title
	if title != nil {
		if t := strings.TrimSpace(*title); t != "" {
			videoTitle = string([]rune(t)[:min(utf8.RuneCountInString(t), 120)])
		}
	}
	var id int
	var date time.Time
	if stored.Reused {
		row, err := s.q.InsertVideoCopy(ctx, videodb.InsertVideoCopyParams{OwnerID: sess.ID, CommunityID: communityID,
			Title: videoTitle, File: stored.File, Size: stored.Size, Type: stored.Type, FileAv1: stored.FileAv1,
			Hls: stored.Hls, Transcode: stored.Transcode})
		if err != nil {
			s.RemoveFilesIfUnused(context.WithoutCancel(ctx), stored.File, stored.FileAv1, stored.Hls)
			return nil, err
		}
		id, date = row.ID, row.Date
	} else {
		row, err := s.q.InsertVideo(ctx, videodb.InsertVideoParams{OwnerId: sess.ID, CommunityId: communityID, Title: videoTitle,
			File: stored.File, Size: stored.Size, Type: stored.Type})
		if err != nil {
			s.Discard(stored.File)
			return nil, err
		}
		id, date = row.ID, row.Date
	}
	if stored.Transcode == "pending" {
		s.transcoder.Nudge()
	}
	v := card(id, videoTitle, stored.File, stored.FileAv1, stored.Hls, stored.Size, stored.Type, sess.ID, sess.Login, sess.Avatar, nil)
	v.Date = date
	return &v, nil
}

// Remove — автор удаляет своё видео, в том числе ролик из записи: запись остаётся,
// но целиком опустеть не может.
func (s *Service) Remove(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	v, err := s.q.VideoByID(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Видео не найдено")
	}
	if err != nil {
		return false, err
	}
	if v.OwnerId != sess.ID {
		return false, apperr.New("Нет доступа")
	}
	if v.PostId != nil {
		post, err := s.q.PostContentCount(ctx, *v.PostId)
		if err == nil && strings.TrimSpace(post.Description) == "" && post.Images == 0 && post.Music == 0 && post.Videos <= 1 {
			return false, apperr.New("Это единственное содержимое поста. Удалите сам пост")
		}
	}
	if err := s.q.DeleteVideo(ctx, id); err != nil {
		return false, err
	}
	s.RemoveFilesIfUnused(ctx, v.File, v.FileAv1, v.Hls)
	return true, nil
}

// RemoveFilesIfUnused удаляет файлы видео (и каталоги HLS), которые больше не нужны ни одной записи.
func (s *Service) RemoveFilesIfUnused(ctx context.Context, files ...string) {
	for _, f := range files {
		if f == "" {
			continue
		}
		if used, err := s.q.VideoFileUsed(ctx, f); err != nil || used {
			continue
		}
		if strings.HasPrefix(f, HLSDir+"/") {
			s.files.RemoveDir(f)
		} else {
			s.files.Remove(f, "")
			s.hashes.Forget(ctx, f)
		}
	}
}

// Save — сохранить чужое видео в свой альбом или убрать оттуда.
func (s *Service) Save(ctx context.Context, id int, saved bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	v, err := s.q.VideoByID(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Видео не найдено")
	}
	if err != nil {
		return false, err
	}
	if v.OwnerId == sess.ID {
		return false, apperr.New("Своё видео не нужно сохранять")
	}
	if v.PostId != nil {
		visible, err := s.posts.CanSee(ctx, *v.PostId, sess.ID)
		if err != nil {
			return false, err
		}
		if v.PostArchived || !visible {
			return false, apperr.New("Видео недоступно")
		}
	}
	if saved {
		err = s.q.SaveVideo(ctx, videodb.SaveVideoParams{UserId: sess.ID, VideoId: id})
	} else {
		err = s.q.UnsaveVideo(ctx, videodb.UnsaveVideoParams{UserId: sess.ID, VideoId: id})
	}
	return err == nil, err
}
