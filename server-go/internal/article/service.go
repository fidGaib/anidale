// Package article — статьи: длинные тексты с заголовками, списками, цитатами и картинками.
// Статья публикуется записью на стене (у записи текст — заголовок), поэтому создание и правка
// возвращают запись в обычном виде.
package article

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/article/articledb"
	"anidale/internal/community"
	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/storage"
	"anidale/internal/post"
	"anidale/internal/user"
)

// Article — статья целиком (тип Article).
type Article struct {
	ID       int
	Title    string
	Cover    string
	Content  string
	Date     time.Time
	EditedAt *time.Time
	PostID   int
	User     content.Owner
}

type Input struct {
	CommunityID *int
	Title       string
	Content     string
	// Cover — новая обложка (nil — не менять); Images — файлы, на которые ссылаются блоки картинок по номеру.
	Cover       io.Reader
	Images      []io.Reader
	RemoveCover bool
}

const dir = "articles/"

type Service struct {
	db          *pgxpool.Pool
	q           *articledb.Queries
	users       *user.Service
	communities *community.Access
	posts       *post.Service
	limiter     *ratelimit.Limiter
	files       *storage.Root
	images      *media.Client
	log         *slog.Logger
}

func NewService(pool *pgxpool.Pool, users *user.Service, communities *community.Access, posts *post.Service,
	limiter *ratelimit.Limiter, files *storage.Root, images *media.Client, log *slog.Logger) *Service {
	return &Service{db: pool, q: articledb.New(pool), users: users, communities: communities, posts: posts,
		limiter: limiter, files: files, images: images, log: log}
}

// saved — картинки, сохранённые для одной правки: при ошибке их файлы удаляются.
type saved []media.SavedImage

func (s *Service) discard(ctx context.Context, list saved) {
	for _, img := range list {
		s.removeImage(ctx, img.Medium, img.Small)
	}
}

// removeImage удаляет файлы картинки, если она не нужна другой статье: одинаковые картинки — общие файлы.
// Если проверить не удалось, файл остаётся: лишний файл лучше пропавшей картинки.
func (s *Service) removeImage(ctx context.Context, paths ...string) {
	ctx = context.WithoutCancel(ctx)
	for _, p := range paths {
		if p == "" {
			continue
		}
		if used, err := s.q.ArticleImageUsed(ctx, p); err != nil || used {
			continue
		}
		s.files.Remove(p, ".webp")
	}
}

// saveFiles сохраняет обложку и картинки, на которые ссылаются блоки, и подставляет их пути в блоки.
func (s *Service) saveFiles(ctx context.Context, in Input, blocks []Block) (cover *media.SavedImage, out saved, err error) {
	if in.Cover != nil {
		img, err := s.images.SaveImage(ctx, in.Cover, dir, false)
		if err != nil {
			return nil, nil, err
		}
		cover, out = &img, append(out, img)
	}
	for i := range blocks {
		if blocks[i].File == nil {
			continue
		}
		img, err := s.images.SaveImage(ctx, in.Images[*blocks[i].File], dir, false)
		if err != nil {
			s.discard(ctx, out)
			return nil, nil, err
		}
		out = append(out, img)
		blocks[i].Src, blocks[i].Small, blocks[i].File = img.Medium, img.Small, nil
	}
	return cover, out, nil
}

// Create — статья вместе с записью, которая её публикует.
func (s *Service) Create(ctx context.Context, in Input) (*post.Post, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "post", ratelimit.Post, sess.ID); err != nil {
		return nil, err
	}
	var communityID *int
	if in.CommunityID != nil && *in.CommunityID != 0 {
		communityID = in.CommunityID
		ok, err := s.communities.CanPublish(ctx, *communityID, sess.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.New("Публиковать статьи в сообществе могут только администраторы")
		}
	}
	title, err := cleanTitle(in.Title)
	if err != nil {
		return nil, err
	}
	blocks, err := parseContent(in.Content, len(in.Images), nil)
	if err != nil {
		return nil, err
	}
	cover, fresh, err := s.saveFiles(ctx, in, blocks)
	if err != nil {
		return nil, err
	}
	stored, err := json.Marshal(blocks)
	if err != nil {
		s.discard(ctx, fresh)
		return nil, err
	}
	params := articledb.InsertArticleParams{Title: title, Excerpt: makeExcerpt(blocks), Content: string(stored)}
	if cover != nil {
		params.Cover, params.CoverSmall = cover.Medium, cover.Small
	}
	var postID int
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if postID, err = q.InsertArticlePost(ctx, articledb.InsertArticlePostParams{Owner: sess.ID, CommunityId: communityID, Description: title}); err != nil {
			return err
		}
		params.PostId = postID
		return q.InsertArticle(ctx, params)
	})
	if err != nil {
		s.discard(ctx, fresh)
		return nil, err
	}
	return s.posts.Load(ctx, postID, sess.ID)
}

// Edit — правка статьи автором или редакцией сообщества. Картинки, которых больше нет в тексте, удаляются.
func (s *Service) Edit(ctx context.Context, id int, in Input) (*post.Post, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.q.ArticleForEdit(ctx, id)
	if db.IsNoRows(err) {
		return nil, apperr.New("Статья не найдена")
	}
	if err != nil {
		return nil, err
	}
	if a.Owner != sess.ID {
		allowed := false
		if a.CommunityId != nil {
			if allowed, err = s.communities.CanManageContent(ctx, *a.CommunityId, sess.ID); err != nil {
				return nil, err
			}
		}
		if !allowed {
			return nil, apperr.New("Нет доступа")
		}
	}
	title, err := cleanTitle(in.Title)
	if err != nil {
		return nil, err
	}
	previous := storedImages(a.Content)
	blocks, err := parseContent(in.Content, len(in.Images), previous)
	if err != nil {
		return nil, err
	}
	cover, fresh, err := s.saveFiles(ctx, in, blocks)
	if err != nil {
		return nil, err
	}
	stored, err := json.Marshal(blocks)
	if err != nil {
		s.discard(ctx, fresh)
		return nil, err
	}
	now := time.Now().UTC()
	dropCover := cover != nil || in.RemoveCover
	params := articledb.UpdateArticleParams{ID: id, Title: title, Excerpt: makeExcerpt(blocks),
		Content: string(stored), EditedAt: &now, DropCover: dropCover}
	if cover != nil {
		params.Cover, params.CoverSmall = cover.Medium, cover.Small
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.UpdateArticle(ctx, params); err != nil {
			return err
		}
		return q.UpdateArticlePost(ctx, articledb.UpdateArticlePostParams{ID: a.PostId, Description: title, EditedAt: &now})
	})
	if err != nil {
		s.discard(ctx, fresh)
		return nil, err
	}
	kept := map[string]bool{}
	for _, b := range blocks {
		if b.Type == "image" {
			kept[b.Src] = true
		}
	}
	for _, img := range previous {
		if !kept[img.Src] {
			s.removeImage(ctx, img.Src, img.Small)
		}
	}
	if dropCover && a.Cover != "" && (cover == nil || cover.Medium != a.Cover) {
		s.removeImage(ctx, a.Cover, a.CoverSmall)
	}
	return s.posts.Load(ctx, a.PostId, sess.ID)
}

// Find — статья целиком; nil, если её нет или она скрыта (чужая архивная, предложенная, закрытое сообщество).
func (s *Service) Find(ctx context.Context, id int) (*Article, error) {
	viewer := s.users.OptionalID(ctx)
	a, err := s.q.ArticleView(ctx, id)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if (a.Archived || a.Suggested) && a.Owner != viewer {
		return nil, nil
	}
	if a.CommunityId != nil {
		if ok, err := s.communities.CanView(ctx, *a.CommunityId, viewer); err != nil || !ok {
			return nil, err
		}
	}
	return &Article{ID: a.ID, Title: a.Title, Cover: a.Cover, Content: a.Content, Date: a.Date, EditedAt: a.EditedAt,
		PostID: a.PostId, User: content.Owner{ID: a.Owner, Login: a.OwnerLogin, Avatar: a.OwnerAvatar}}, nil
}
