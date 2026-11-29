// Package community — сообщества: права участников (Access, нужен записям, фото и видео)
// и сам сервис сообществ (Service): каталог, участники, заявки, роли, чёрный список, обсуждения.
package community

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community/communitydb"
	"anidale/internal/platform/db"
)

// Роли участника от младшей к старшей.
const (
	RoleMember    = "member"
	RoleModerator = "moderator"
	RoleEditor    = "editor"
	RoleAdmin     = "admin"
)

type Access struct{ q *communitydb.Queries }

func NewAccess(pool *pgxpool.Pool) *Access { return &Access{q: communitydb.New(pool)} }

// Role — роль человека в сообществе; "" — не участник.
func (a *Access) Role(ctx context.Context, communityID, userID int) (string, error) {
	if userID == 0 {
		return "", nil
	}
	role, err := a.q.RoleOf(ctx, communitydb.RoleOfParams{CommunityId: communityID, UserId: userID})
	if db.IsNoRows(err) {
		return "", nil
	}
	return role, err
}

// CanPublish — публиковать от имени сообщества: записи, статьи, фото, видео, музыка.
func (a *Access) CanPublish(ctx context.Context, communityID, userID int) (bool, error) {
	role, err := a.Role(ctx, communityID, userID)
	return role == RoleAdmin || role == RoleEditor, err
}

// CanModerate — заявки, предложка, чёрный список, обсуждения.
func (a *Access) CanModerate(ctx context.Context, communityID, userID int) (bool, error) {
	role, err := a.Role(ctx, communityID, userID)
	return role == RoleAdmin || role == RoleModerator, err
}

// CanManageContent — править и удалять записи и файлы сообщества.
func (a *Access) CanManageContent(ctx context.Context, communityID, userID int) (bool, error) {
	role, err := a.Role(ctx, communityID, userID)
	return role == RoleAdmin || role == RoleEditor || role == RoleModerator, err
}

// CanView — сообщество видно целиком: оно открытое или просматривающий — его участник.
func (a *Access) CanView(ctx context.Context, communityID, viewerID int) (bool, error) {
	closed, err := a.q.IsClosed(ctx, communityID)
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil || !closed {
		return err == nil, err
	}
	role, err := a.Role(ctx, communityID, viewerID)
	return role != "", err
}

// IsMember — участник любой роли.
func (a *Access) IsMember(ctx context.Context, communityID, userID int) (bool, error) {
	role, err := a.Role(ctx, communityID, userID)
	return role != "", err
}

// IsBanned — человек в чёрном списке сообщества.
func (a *Access) IsBanned(ctx context.Context, communityID, userID int) (bool, error) {
	return a.q.IsBanned(ctx, communitydb.IsBannedParams{CommunityId: communityID, UserId: userID})
}
