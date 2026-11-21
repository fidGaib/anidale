// Package fileaccess — кому можно получить файл из хранилища.
//
// Правило одно: файл виден тому, кому виден объект, к которому он относится, — запись, сообщение,
// альбом, сообщество. Файл, о котором в базе нет записей, и неизвестная папка не отдаются.
// На проде файлы отдаёт nginx, а решение спрашивает у сервера (auth_request → /_storage-auth).
package fileaccess

import (
	"context"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community"
	"anidale/internal/fileaccess/fileaccessdb"
	"anidale/internal/platform/db"
	"anidale/internal/platform/storage"
	"anidale/internal/user"
)

// PublicDirs — папки, открытые всем: аватарки, обложки и аниме нужны даже на странице входа.
var PublicDirs = map[string]bool{"avatars": true, "covers": true, "communities": true, "files-site": true, "anime": true}

// PostVisibility — видна ли запись (её даёт модуль записей).
type PostVisibility interface {
	CanSee(ctx context.Context, postID, viewer int) (bool, error)
}

const cacheTTL = 30 * time.Second

type decision struct {
	ok    bool
	until time.Time
}

type Service struct {
	q           *fileaccessdb.Queries
	users       *user.Service
	communities *community.Access
	posts       PostVisibility

	mu        sync.Mutex
	decisions map[string]decision
}

func NewService(pool *pgxpool.Pool, users *user.Service, communities *community.Access, posts PostVisibility) *Service {
	return &Service{q: fileaccessdb.New(pool), users: users, communities: communities, posts: posts, decisions: map[string]decision{}}
}

// stem — путь без расширения и без суффикса варианта (-480, -960, оригинал -orig): в базе картинки хранятся именно так.
func stem(rel string) string {
	if ext := path.Ext(rel); ext != "" {
		rel = strings.TrimSuffix(rel, ext)
	}
	for _, suffix := range []string{"-480", "-960", "-orig"} {
		if strings.HasSuffix(rel, suffix) {
			return strings.TrimSuffix(rel, suffix)
		}
	}
	return rel
}

// Allowed — можно ли просматривающему (0 — гость) получить файл rel. Решение кэшируется на 30 секунд:
// на странице с десятками картинок база не опрашивается на каждый файл заново.
func (s *Service) Allowed(ctx context.Context, rel string, viewer int) bool {
	key := strconv.Itoa(viewer) + ":" + rel
	now := time.Now()
	s.mu.Lock()
	if d, ok := s.decisions[key]; ok && d.until.After(now) {
		s.mu.Unlock()
		return d.ok
	}
	s.mu.Unlock()

	ok, err := s.decide(ctx, rel, viewer)
	if err != nil {
		return false
	}
	s.mu.Lock()
	if len(s.decisions) > 5000 {
		s.decisions = map[string]decision{}
	}
	s.decisions[key] = decision{ok: ok, until: now.Add(cacheTTL)}
	s.mu.Unlock()
	return ok
}

func (s *Service) decide(ctx context.Context, rel string, viewer int) (bool, error) {
	parts := strings.SplitN(rel, "/", 3)
	dir := parts[0]
	if dir == "anime" && len(parts) > 1 && parts[1] == "incoming" {
		return false, nil // загрузки, ещё не привязанные к серии
	}
	if PublicDirs[dir] {
		return true, nil
	}
	notFound := func(err error) (bool, error) {
		if db.IsNoRows(err) {
			return false, nil
		}
		return false, err
	}
	switch dir {
	case "messages":
		if viewer == 0 {
			return false, nil
		}
		row, err := s.q.MessageFileParticipants(ctx, []string{rel, stem(rel)})
		if err != nil {
			return notFound(err)
		}
		return row.UserAId == viewer || row.UserBId == viewer, nil
	case "posts":
		postID, err := s.q.PostImageByStem(ctx, stem(rel))
		if err != nil {
			return notFound(err)
		}
		return s.posts.CanSee(ctx, postID, viewer)
	case "photos":
		communityID, err := s.q.PhotoByStem(ctx, stem(rel))
		if err != nil {
			return notFound(err)
		}
		return s.communityFile(ctx, communityID, viewer)
	case "stories":
		communityID, err := s.q.StoryByStem(ctx, stem(rel))
		if err != nil {
			return notFound(err)
		}
		return s.communityFile(ctx, communityID, viewer)
	case "videos":
		key := rel
		// Сегменты и плейлисты HLS проверяются по каталогу видео: videos/hls/<uuid>
		if len(parts) == 3 && parts[1] == "hls" {
			key = "videos/hls/" + strings.SplitN(parts[2], "/", 2)[0]
		}
		row, err := s.q.VideoByFile(ctx, key)
		if err != nil {
			return notFound(err)
		}
		return s.postAndCommunity(ctx, row.PostId, row.CommunityId, viewer)
	case "music":
		row, err := s.q.MusicByFile(ctx, rel)
		if err != nil {
			return notFound(err)
		}
		return s.postAndCommunity(ctx, row.PostId, row.CommunityId, viewer)
	case "articles":
		postID, err := s.q.ArticleByImage(ctx, stem(rel))
		if err != nil {
			return notFound(err)
		}
		return s.posts.CanSee(ctx, postID, viewer)
	}
	return false, nil
}

func (s *Service) communityFile(ctx context.Context, communityID *int, viewer int) (bool, error) {
	if communityID == nil {
		return true, nil
	}
	return s.communities.CanView(ctx, *communityID, viewer)
}

func (s *Service) postAndCommunity(ctx context.Context, postID, communityID *int, viewer int) (bool, error) {
	if postID != nil {
		if ok, err := s.posts.CanSee(ctx, *postID, viewer); err != nil || !ok {
			return false, err
		}
	}
	return s.communityFile(ctx, communityID, viewer)
}

// relFromURL — путь файла из адреса /storage/…; "" — адрес не похож на файл хранилища.
func relFromURL(raw string) string {
	p := strings.SplitN(raw, "?", 2)[0]
	if !strings.HasPrefix(p, "/storage/") {
		return ""
	}
	decoded, err := url.PathUnescape(strings.TrimPrefix(p, "/storage/"))
	if err != nil {
		return ""
	}
	return storage.Clean(decoded)
}

// AuthHandler — /_storage-auth для nginx (auth_request): 204 — отдавать файл, 403 — нет.
// Исходный адрес приходит в X-Original-URI, куки входа — с запросом. Отвечает только самому компьютеру.
func (s *Service) AuthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		rel := relFromURL(r.Header.Get("X-Original-URI"))
		if rel == "" || !s.Allowed(r.Context(), rel, s.users.OptionalID(r.Context())) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// FileHandler — /storage/… при разработке, когда файлы отдаёт сам сервер, а не nginx.
// Файла нет на диске, но есть бакет — перенаправление туда (права уже проверены).
func (s *Service) FileHandler(files *storage.Root) http.Handler {
	root := files.Full(".")
	// Плейлисты и сегменты HLS: без этого Safari не узнает плейлист, а остальные получат text/plain
	_ = mime.AddExtensionType(".m3u8", "application/vnd.apple.mpegurl")
	_ = mime.AddExtensionType(".m4s", "video/iso.segment")
	_ = mime.AddExtensionType(".avif", "image/avif")
	server := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := relFromURL(r.URL.Path)
		if rel == "" || !s.Allowed(r.Context(), rel, s.users.OptionalID(r.Context())) {
			http.NotFound(w, r)
			return
		}
		// Каталоги не листаем: у файла в пути всегда есть точка-расширение
		if path.Ext(rel) == "" {
			http.NotFound(w, r)
			return
		}
		if _, err := os.Stat(files.Full(rel)); err != nil {
			if u := files.PublicURL(rel); u != "" {
				http.Redirect(w, r, u, http.StatusFound)
				return
			}
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + rel
		server.ServeHTTP(w, r2)
	})
}
