// Package graph — резолверы GraphQL. Логики здесь нет: резолвер разбирает аргументы,
// вызывает сервис модуля и переводит результат в модель схемы.
package graph

import (
	"anidale/internal/anime"
	"anidale/internal/article"
	"anidale/internal/clientlog"
	"anidale/internal/community"
	"anidale/internal/friend"
	"anidale/internal/message"
	"anidale/internal/moderation"
	"anidale/internal/music"
	"anidale/internal/notify"
	"anidale/internal/photo"
	"anidale/internal/poll"
	"anidale/internal/post"
	"anidale/internal/privacy"
	"anidale/internal/push"
	"anidale/internal/social"
	"anidale/internal/story"
	"anidale/internal/user"
	"anidale/internal/video"
)

//go:generate go run github.com/99designs/gqlgen generate

type Resolver struct {
	Users         *user.Service
	Anime         *anime.Service
	Friends       *friend.Service
	Posts         *post.Service
	Photos        *photo.Service
	Videos        *video.Service
	Music         *music.Service
	Messages      *message.Service
	Notifications *notify.Service
	Communities   *community.Service
	Articles      *article.Service
	Stories       *story.Service
	Privacy       *privacy.Service
	Polls         *poll.Service
	Push          *push.Service
	ClientLog     *clientlog.Service
	Moderation    *moderation.Service
	Social        *social.Service
}
