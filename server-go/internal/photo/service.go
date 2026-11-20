// Package photo — фото профиля: снимки из записей и отдельный альбом, сохранённые фото.
// Картинки обрабатывает сервис media.
package photo

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community"
	"anidale/internal/photo/photodb"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/storage"
	"anidale/internal/user"
)

// Photo — фото в списке (тип Photo): source POST — снимок из записи, ALBUM — из альбома.
type Photo struct {
	ID       int
	Source   string
	PostID   *int
	OwnerID  int
	High     string
	Medium   string
	Small    string
	Vertical bool
	Type     string
	Date     time.Time
	Saved    bool
	SavedAt  *time.Time
}

// PostVisibility — видна ли запись (её даёт модуль записей).
type PostVisibility interface {
	CanSee(ctx context.Context, postID, viewer int) (bool, error)
}

type Service struct {
	q           *photodb.Queries
	users       *user.Service
	communities *community.Access
	posts       PostVisibility
	files       *storage.Root
	images      *media.Client
	limiter     *ratelimit.Limiter
}

func NewService(pool *pgxpool.Pool, users *user.Service, communities *community.Access, files *storage.Root,
	images *media.Client, limiter *ratelimit.Limiter) *Service {
	return &Service{q: photodb.New(pool), users: users, communities: communities, files: files, images: images, limiter: limiter}
}

// SetPosts подключает проверку видимости записей.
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

// Count — сколько фото на странице профиля видит просматривающий.
func (s *Service) Count(ctx context.Context, id int) (int, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return 0, err
	}
	return s.q.CountProfilePhotos(ctx, photodb.CountProfilePhotosParams{Owner: id, Viewer: s.users.OptionalID(ctx)})
}

// Profile — все фото профиля: снимки из записей и альбом.
func (s *Service) Profile(ctx context.Context, id int, limit, offset *int) ([]Photo, error) {
	if err := s.users.AssertExists(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.ProfilePhotos(ctx, photodb.ProfilePhotosParams{Owner: id, Viewer: s.users.OptionalID(ctx), Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Photo, len(rows))
	for i, r := range rows {
		list[i] = Photo{ID: r.ID, Source: r.Source, PostID: r.PostID, OwnerID: r.OwnerID, High: r.High, Medium: r.Medium,
			Small: r.Small, Vertical: r.Vertical, Type: r.Type, Date: r.Date, Saved: r.Saved}
	}
	return list, nil
}

// Community — фото сообщества; закрытое показывает их только участникам.
func (s *Service) Community(ctx context.Context, id int, limit, offset *int) ([]Photo, error) {
	viewer := s.users.OptionalID(ctx)
	if ok, err := s.communities.CanView(ctx, id, viewer); err != nil || !ok {
		return []Photo{}, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.CommunityPhotos(ctx, photodb.CommunityPhotosParams{Community: id, Viewer: viewer, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Photo, len(rows))
	for i, r := range rows {
		list[i] = Photo{ID: r.ID, Source: r.Source, PostID: r.PostID, OwnerID: r.OwnerID, High: r.High, Medium: r.Medium,
			Small: r.Small, Vertical: r.Vertical, Type: r.Type, Date: r.Date, Saved: r.Saved}
	}
	return list, nil
}

// Saved — альбом сохранённых фото текущего пользователя.
func (s *Service) Saved(ctx context.Context, limit, offset *int) ([]Photo, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.SavedPhotos(ctx, photodb.SavedPhotosParams{Viewer: sess.ID, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Photo, len(rows))
	for i, r := range rows {
		savedAt := r.SavedAt
		list[i] = Photo{ID: r.ID, Source: r.Source, PostID: r.PostID, OwnerID: r.OwnerID, High: r.High, Medium: r.Medium,
			Small: r.Small, Vertical: r.Vertical, Type: r.Type, Date: r.Date, Saved: true, SavedAt: &savedAt}
	}
	return list, nil
}

// Create — фото в альбом профиля или сообщества (в сообщество добавляют администраторы и редакторы).
func (s *Service) Create(ctx context.Context, image io.Reader, contentType string, communityID *int) (*Photo, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "upload", ratelimit.Upload, sess.ID); err != nil {
		return nil, err
	}
	if communityID != nil && *communityID == 0 {
		communityID = nil
	}
	if communityID != nil {
		ok, err := s.communities.CanPublish(ctx, *communityID, sess.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.New("Добавлять фото в сообщество могут только администраторы")
		}
	}
	if contentType != "" && !strings.HasPrefix(contentType, "image/") {
		return nil, apperr.New("Можно загрузить только изображение")
	}
	saved, err := s.images.SaveImage(ctx, image, "photos/", false)
	if err != nil {
		return nil, err
	}
	row, err := s.q.InsertPhoto(ctx, photodb.InsertPhotoParams{UserId: sess.ID, CommunityId: communityID, Medium: saved.Medium,
		Small: saved.Small, Vertical: saved.Vertical, Type: saved.Type})
	if err != nil {
		s.removeIfUnused(context.WithoutCancel(ctx), saved.Medium, saved.Small)
		return nil, err
	}
	return &Photo{ID: row.ID, Source: "ALBUM", OwnerID: sess.ID, Medium: saved.Medium, Small: saved.Small,
		Vertical: saved.Vertical, Type: saved.Type, Date: row.Date}, nil
}

// removeIfUnused удаляет файлы фото, если такой же картинки больше нет в альбомах.
func (s *Service) removeIfUnused(ctx context.Context, medium string, others ...string) {
	if used, err := s.q.PhotoFileUsed(ctx, medium); err != nil || used {
		return
	}
	for _, f := range append([]string{medium}, others...) {
		s.files.Remove(f, ".webp")
	}
}

// Remove удаляет фото из альбома (снимки из записей живут вместе с записями).
func (s *Service) Remove(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	photo, err := s.q.AlbumPhoto(ctx, id)
	if db.IsNoRows(err) {
		return false, apperr.New("Фотография не найдена")
	}
	if err != nil {
		return false, err
	}
	allowed := photo.UserId == sess.ID
	if !allowed && photo.CommunityId != nil {
		if allowed, err = s.communities.CanManageContent(ctx, *photo.CommunityId, sess.ID); err != nil {
			return false, err
		}
	}
	if !allowed {
		return false, apperr.New("Нет доступа")
	}
	if err := s.q.DeleteAlbumPhoto(ctx, id); err != nil {
		return false, err
	}
	s.removeIfUnused(ctx, photo.Medium, photo.High, photo.Small)
	return true, nil
}

// Save — сохранить чужое фото в свой альбом или убрать оттуда.
func (s *Service) Save(ctx context.Context, source string, id int, saved bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	notFound := apperr.New("Фотография не найдена")
	switch source {
	case "POST":
		img, err := s.q.PostImageOwner(ctx, id)
		if db.IsNoRows(err) {
			return false, notFound
		}
		if err != nil {
			return false, err
		}
		if img.Owner == sess.ID {
			return false, apperr.New("Своё фото не нужно сохранять")
		}
		visible, err := s.posts.CanSee(ctx, img.PostId, sess.ID)
		if err != nil {
			return false, err
		}
		if img.Archived || !visible {
			return false, apperr.New("Фотография недоступна")
		}
		if saved {
			err = s.q.SavePostImage(ctx, photodb.SavePostImageParams{UserId: sess.ID, PostImageId: &id})
		} else {
			err = s.q.UnsavePostImage(ctx, photodb.UnsavePostImageParams{UserId: sess.ID, PostImageId: &id})
		}
		return err == nil, err
	case "ALBUM":
		photo, err := s.q.AlbumPhoto(ctx, id)
		if db.IsNoRows(err) {
			return false, notFound
		}
		if err != nil {
			return false, err
		}
		if photo.UserId == sess.ID {
			return false, apperr.New("Своё фото не нужно сохранять")
		}
		if saved {
			err = s.q.SaveAlbumPhoto(ctx, photodb.SaveAlbumPhotoParams{UserId: sess.ID, PhotoId: &id})
		} else {
			err = s.q.UnsaveAlbumPhoto(ctx, photodb.UnsaveAlbumPhotoParams{UserId: sess.ID, PhotoId: &id})
		}
		return err == nil, err
	}
	return false, apperr.New("Неизвестный источник фотографии")
}
