package post

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"

	"anidale/internal/music"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/poll"
	"anidale/internal/post/postdb"
	"anidale/internal/video"
)

// MaxTracks — сколько треков можно прикрепить к одной записи.
const MaxTracks = 10

// Upload — файл из запроса.
type Upload struct {
	File io.Reader
	Name string
}

// MaxImages — сколько картинок можно прикрепить к одной записи.
const MaxImages = 20

// CreateInput — новая запись.
type CreateInput struct {
	Description string
	Images      []Upload
	// Uncompressed — сохранить и исходные файлы картинок, без сжатия.
	Uncompressed bool
	Videos       []Upload
	CommunityID  *int
	Music        []Upload
	MusicIDs     []int
	VideoIDs     []int
	// Poll — опрос записи; nil — без опроса.
	Poll *poll.Input
	// ImageLayout — вид картинок: slider (по умолчанию) или grid.
	ImageLayout string
}

// imageLayout проверяет вид картинок; пустое значение — слайдер.
func imageLayout(value string) (string, error) {
	switch value {
	case "", LayoutSlider:
		return LayoutSlider, nil
	case LayoutGrid:
		return LayoutGrid, nil
	}
	return "", apperr.New("Вид картинок: сетка или слайдер")
}

// Виды картинок записи.
const (
	LayoutSlider = "slider"
	LayoutGrid   = "grid"
)

// Attachments — модули видео и музыки и сервис media сохраняют файлы записи.
type Attachments struct {
	Videos *video.Service
	Music  *music.Service
	Images *media.Client
}

// Create публикует запись. В сообществе публикуют администраторы и редакторы,
// участник предлагает запись на модерацию. Файлы сохраняются до записи в базу;
// если запись не удалась, они удаляются.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Post, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	layout, err := imageLayout(in.ImageLayout)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "post", ratelimit.Post, sess.ID); err != nil {
		return nil, err
	}
	description := strings.TrimSpace(in.Description)
	pollIn, err := s.pollInput(in.Poll)
	if err != nil {
		return nil, err
	}
	if description == "" && pollIn == nil && len(in.Images) == 0 && len(in.Videos) == 0 && len(in.Music) == 0 && len(in.MusicIDs) == 0 && len(in.VideoIDs) == 0 {
		return nil, apperr.New("У вас пустые поля")
	}
	if len(in.Music)+len(in.MusicIDs) > MaxTracks {
		return nil, apperr.New(fmt.Sprintf("К записи можно прикрепить не больше %d треков", MaxTracks))
	}
	if len(in.Images) > MaxImages {
		return nil, apperr.New(fmt.Sprintf("К записи можно прикрепить не больше %d картинок", MaxImages))
	}
	suggested := false
	var communityID *int
	if in.CommunityID != nil && *in.CommunityID != 0 {
		communityID = in.CommunityID
		canPublish, err := s.communities.CanPublish(ctx, *communityID, sess.ID)
		if err != nil {
			return nil, err
		}
		if !canPublish {
			banned, err := s.communities.IsBanned(ctx, *communityID, sess.ID)
			if err != nil {
				return nil, err
			}
			if banned {
				return nil, apperr.New("Вы в чёрном списке сообщества")
			}
			member, err := s.communities.IsMember(ctx, *communityID, sess.ID)
			if err != nil {
				return nil, err
			}
			if !member {
				return nil, apperr.New("Предлагать записи могут только участники сообщества")
			}
			suggested = true
		}
	}

	var storedVideos []video.Stored
	var storedTracks []postdb.InsertPostMusicParams
	var storedImages []media.SavedImage
	var newFiles []string
	cleanup := func() {
		for _, f := range newFiles {
			s.attach.Videos.Discard(f)
		}
		for _, img := range storedImages {
			s.discardImage(context.WithoutCancel(ctx), img)
		}
	}
	for _, up := range in.Images {
		save := s.attach.Images.SaveImage
		if in.Uncompressed {
			save = func(ctx context.Context, src io.Reader, dir string, _ bool) (media.SavedImage, error) {
				return s.attach.Images.SaveOriginal(ctx, src, dir)
			}
		}
		img, err := save(ctx, up.File, "posts/", false)
		if err != nil {
			cleanup()
			return nil, err
		}
		storedImages = append(storedImages, img)
	}
	for _, up := range in.Videos {
		v, err := s.attach.Videos.Store(ctx, up.File, up.Name)
		if err != nil {
			cleanup()
			return nil, err
		}
		storedVideos = append(storedVideos, v)
		// Общий файл (такой же ролик уже загружали) при ошибке не удаляется: он нужен другим
		if !v.Reused {
			newFiles = append(newFiles, v.File)
		}
	}
	for _, up := range in.Music {
		saved, reused, err := s.attach.Music.Store(ctx, up.File)
		if err != nil {
			cleanup()
			return nil, err
		}
		// Общий файл (такой же трек уже загружали) при ошибке не удаляется: он нужен другим
		if !reused {
			newFiles = append(newFiles, saved.File)
		}
		title := strings.TrimSpace(strings.TrimSuffix(up.Name, pathExt(up.Name)))
		if title == "" {
			title = "Без названия"
		}
		storedTracks = append(storedTracks, postdb.InsertPostMusicParams{Owner: sess.ID, Title: truncate(title, 100),
			Artist: "Неизвестный исполнитель", File: saved.File, Size: int(saved.Size)})
	}
	if len(in.MusicIDs) > 0 {
		own, err := s.attach.Music.OwnTracks(ctx, sess.ID, in.MusicIDs)
		if err != nil {
			cleanup()
			return nil, err
		}
		if len(own) != len(unique(in.MusicIDs)) {
			cleanup()
			return nil, apperr.New("Выберите треки из своей музыки")
		}
		for _, t := range own {
			storedTracks = append(storedTracks, postdb.InsertPostMusicParams{Owner: sess.ID, Title: t.Title, Artist: t.Artist,
				File: t.File, Size: t.Size})
		}
	}
	var picked []postdb.OwnVideosRow
	if len(in.VideoIDs) > 0 {
		if picked, err = s.q.OwnVideos(ctx, postdb.OwnVideosParams{Ids: in.VideoIDs, Owner: sess.ID}); err != nil {
			cleanup()
			return nil, err
		}
		if len(picked) != len(unique(in.VideoIDs)) {
			cleanup()
			return nil, apperr.New("Выберите видео из своей коллекции")
		}
	}

	var id int
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		id, err = q.InsertPost(ctx, postdb.InsertPostParams{Owner: sess.ID, Description: description,
			CommunityId: communityID, Suggested: suggested, ImageLayout: layout})
		if err != nil {
			return err
		}
		for _, img := range storedImages {
			if err := q.InsertPostImage(ctx, postdb.InsertPostImageParams{PostId: id, Medium: img.Medium, Small: img.Small,
				Vertical: img.Vertical, Type: img.Type, Original: img.Original, OriginalSize: originalSize(img),
				Width: img.Width, Height: img.Height}); err != nil {
				return err
			}
		}
		for _, v := range storedVideos {
			if err := q.InsertPostVideo(ctx, postdb.InsertPostVideoParams{OwnerId: sess.ID, PostId: &id, Title: v.Title,
				File: v.File, Size: v.Size, Type: v.Type, FileAv1: v.FileAv1, Transcode: v.Transcode, Hls: v.Hls}); err != nil {
				return err
			}
		}
		for _, v := range picked {
			if err := q.InsertPostVideo(ctx, postdb.InsertPostVideoParams{OwnerId: sess.ID, PostId: &id, Title: v.Title,
				File: v.File, Size: v.Size, Type: v.Type, FileAv1: v.FileAv1, Transcode: v.Transcode, Hls: v.Hls}); err != nil {
				return err
			}
		}
		for _, t := range storedTracks {
			t.PostId = &id
			if err := q.InsertPostMusic(ctx, t); err != nil {
				return err
			}
		}
		if err := s.saveMarks(ctx, q, id, sess.ID, description); err != nil {
			return err
		}
		if pollIn != nil {
			return s.polls.InsertTx(ctx, tx, id, *pollIn)
		}
		return nil
	})
	if err != nil {
		cleanup()
		return nil, err
	}
	if len(storedVideos) > 0 {
		s.attach.Videos.Nudge()
	}
	posts, err := s.hydrate(ctx, []int{id}, sess.ID)
	if err != nil || len(posts) == 0 {
		return nil, err
	}
	// Остальные узнают о новой записи: лента покажет кнопку, профиль автора добавит запись.
	// Предложенные и записи закрытых сообществ по сокету не рассылаются.
	if suggested && communityID != nil {
		s.communities.NotifyStaff(ctx, s.notify, *communityID, sess.ID, "community_suggest", &id)
	}
	// Предложенную запись упомянутые увидят только после одобрения — тогда и уведомление
	s.notifyMentions(ctx, id)
	if !suggested {
		closed := false
		if communityID != nil {
			canView, err := s.communities.CanView(ctx, *communityID, 0)
			closed = err != nil || !canView
		}
		if !closed {
			s.broadcast(ctx, sess.ID, communityID, "newPost", map[string]any{"post": forAll(posts[0])})
		}
	}
	return &posts[0], nil
}

func unique(ids []int) map[int]bool {
	set := map[int]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func pathExt(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return name[i:]
	}
	return ""
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// discardImage удаляет файлы картинки, если запись не удалась и такой же картинки нет у других записей
// (имя файла — хеш содержимого, одинаковые картинки делят файл).
func (s *Service) discardImage(ctx context.Context, img media.SavedImage) {
	if used, err := s.q.ImageFileUsed(ctx, img.Medium); err != nil || used {
		return
	}
	for _, f := range img.Paths() {
		s.removeStorageFile(f, ".webp")
	}
}

// originalSize — размер исходника, только если он сохранён.
func originalSize(img media.SavedImage) int {
	if img.Original == "" {
		return 0
	}
	return int(img.OriginalSize)
}
