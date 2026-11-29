// Package content — карточки, которые встречаются в нескольких модулях: автор, картинка поста,
// видео, трек, карточка статьи, сообщество. Привязаны к типам GraphQL в gqlgen.yml.
package content

import "time"

// Owner — автор: id, логин, аватар (тип Owner в схеме).
type Owner struct {
	ID     int    `json:"id"`
	Avatar string `json:"avatar"`
	Login  string `json:"login"`
}

// Image — картинка поста (тип PostImages). Пути без расширения, на диске — .webp.
type Image struct {
	ID       int       `json:"id"`
	High     string    `json:"high"`
	Medium   string    `json:"medium"`
	Small    string    `json:"small"`
	Vertical bool      `json:"vertical"`
	Type     string    `json:"type"`
	PostID   *int      `json:"postId"`
	Date     time.Time `json:"date"`
	// Saved — картинка в «Сохранённых» у текущего пользователя.
	Saved bool `json:"saved"`
	// Original — исходный файл без сжатия (с расширением) или "".
	Original     string `json:"original"`
	OriginalSize int    `json:"originalSize"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
}

// Video — видео пользователя или записи (тип Video).
type Video struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	File    string `json:"file"`
	FileAv1 string `json:"fileAv1"`
	// Hls — каталог HLS с лестницей качеств (av1.m3u8) или "", пока видео не нарезано.
	Hls     string     `json:"hls"`
	Size    int        `json:"size"`
	Type    string     `json:"type"`
	Date    time.Time  `json:"date"`
	PostID  *int       `json:"postId"`
	User    Owner      `json:"user"`
	Saved   bool       `json:"saved"`
	SavedAt *time.Time `json:"savedAt"`
}

// Music — трек (тип Music).
type Music struct {
	ID     int       `json:"id"`
	Title  string    `json:"title"`
	Artist string    `json:"artist"`
	File   string    `json:"file"`
	Size   int       `json:"size"`
	Image  string    `json:"image"`
	Date   time.Time `json:"date"`
	User   *Owner    `json:"user"`
}

// ArticleCard — статья, если запись — статья.
type ArticleCard struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Cover   string `json:"cover"`
	Excerpt string `json:"excerpt"`
}

// CommunityBrief — сообщество, на стене которого опубликована запись.
type CommunityBrief struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}
