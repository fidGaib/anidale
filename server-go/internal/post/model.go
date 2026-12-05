// Package post — записи: лента, стены, закладки, лайки, комментарии, просмотры, репосты.
package post

import (
	"time"

	"anidale/internal/content"
	"anidale/internal/poll"
)

// Post — запись со всем, что показывает карточка (тип Post в схеме).
type Post struct {
	ID            int             `json:"id"`
	Description   string          `json:"description"`
	Images        []content.Image `json:"images"`
	Videos        []content.Video `json:"videos"`
	Date          time.Time       `json:"date"`
	User          *content.Owner  `json:"user"`
	LikesCount    int             `json:"likesCount"`
	Liked         bool            `json:"liked"`
	CommentsCount int             `json:"commentsCount"`
	EditedAt      *time.Time      `json:"editedAt"`
	Pinned        bool            `json:"pinned"`
	Archived      bool            `json:"archived"`
	Views         int             `json:"views"`
	RepostsCount  int             `json:"repostsCount"`
	Bookmarked    bool            `json:"bookmarked"`
	// ImageLayout — как показывать картинки: slider или grid.
	ImageLayout string `json:"imageLayout"`
	// RepostOf — исходная запись; nil, если это не репост или оригинал удалён.
	RepostOf      *RepostSource           `json:"repostOf"`
	RepostDeleted bool                    `json:"repostDeleted"`
	Article       *content.ArticleCard    `json:"article"`
	Music         []content.Music         `json:"music"`
	Community     *content.CommunityBrief `json:"community"`
	// Mentions — кто упомянут в тексте (@логин); см. marks.go.
	Mentions []Mention `json:"mentions"`
	// Poll — опрос записи (модуль poll); nil, если опроса нет.
	Poll *poll.Poll `json:"poll"`

	owner       int
	repostOfID  *int
	communityID *int
}

// RepostSource — исходная запись репоста (без счётчиков).
type RepostSource struct {
	ID          int             `json:"id"`
	Description string          `json:"description"`
	Date        time.Time       `json:"date"`
	User        *content.Owner  `json:"user"`
	Images      []content.Image `json:"images"`
	Videos      []content.Video `json:"videos"`
	Mentions    []Mention       `json:"mentions"`
	Poll        *poll.Poll      `json:"poll"`
}

// Views — актуальный счётчик просмотров записи (тип PostViews).
type Views struct {
	ID    int
	Views int
}

// LikeState — лайк после нажатия и общее число лайков.
type LikeState struct {
	Liked      bool
	LikesCount int
}

// Comment — комментарий к записи. Ответы живут одной веткой под корневым комментарием (RootID),
// ParentID и ReplyTo — на какой комментарий и кому ответили.
type Comment struct {
	ID       int            `json:"id"`
	Text     string         `json:"text"`
	Date     time.Time      `json:"date"`
	PostID   int            `json:"postId"`
	User     *content.Owner `json:"user"`
	RootID   *int           `json:"rootId"`
	ParentID *int           `json:"parentId"`
	ReplyTo  *content.Owner `json:"replyTo"`
	EditedAt *time.Time     `json:"editedAt"`
	// Deleted — корень удалён, но ответы остались: текста и автора нет
	Deleted      bool      `json:"deleted"`
	RepliesCount int       `json:"repliesCount"`
	Replies      []Comment `json:"replies"`
	// Mentions — кто упомянут в тексте комментария.
	Mentions []Mention `json:"mentions"`
}

// Вид стены профиля: все записи, только свои без репостов или архив.
const (
	WallAll     = "all"
	WallOwn     = "own"
	WallArchive = "archive"
)
