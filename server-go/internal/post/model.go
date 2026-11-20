// Package post — записи: лента, стены, закладки, лайки, комментарии, просмотры, репосты.
package post

import (
	"time"

	"anidale/internal/content"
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
	// RepostOf — исходная запись; nil, если это не репост или оригинал удалён.
	RepostOf      *RepostSource           `json:"repostOf"`
	RepostDeleted bool                    `json:"repostDeleted"`
	Article       *content.ArticleCard    `json:"article"`
	Music         []content.Music         `json:"music"`
	Community     *content.CommunityBrief `json:"community"`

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

// Comment — комментарий к записи.
type Comment struct {
	ID     int            `json:"id"`
	Text   string         `json:"text"`
	Date   time.Time      `json:"date"`
	PostID int            `json:"postId"`
	User   *content.Owner `json:"user"`
}

// Вид стены профиля: все записи, только свои без репостов или архив.
const (
	WallAll     = "all"
	WallOwn     = "own"
	WallArchive = "archive"
)
