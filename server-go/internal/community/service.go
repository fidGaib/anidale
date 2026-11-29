package community

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/community/communitydb"
	"anidale/internal/content"
	"anidale/internal/notify"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/storage"
	searchindex "anidale/internal/search"
	"anidale/internal/user"
)

var (
	errNotFound     = apperr.New("Сообщество не найдено")
	errNoAccess     = apperr.New("Нет доступа")
	errNoUpdateData = apperr.New("Не предоставлены данные для обновления")
)

// Cleanup — что удалить вместе с сообществом. Записи, треки и видео живут в своих модулях,
// которые сами зависят от прав сообщества, поэтому подключаются после создания.
type Cleanup struct {
	Posts interface {
		RemoveForCommunity(ctx context.Context, id int) error
	}
	Tracks interface {
		RemoveCommunityTracks(ctx context.Context, id int) error
	}
	Videos interface {
		RemoveFilesIfUnused(ctx context.Context, files ...string)
	}
}

// Service — сообщества: каталог, страница, участники, заявки, чёрный список, роли, обсуждения.
type Service struct {
	// finder — полнотекстовый поиск (сервис search); nil или недоступен — поиск по подстроке
	finder *searchindex.Service
	*Access
	db      *pgxpool.Pool
	q       *communitydb.Queries
	users   *user.Service
	notify  *notify.Service
	limiter *ratelimit.Limiter
	files   *storage.Root
	log     *slog.Logger
	cleanup Cleanup
	images  *media.Client
}

// SetImages подключает сервис media: аватар и обложка сообщества.
func (s *Service) SetImages(images *media.Client) { s.images = images }

// saveImage — аватар или обложка сообщества: нужен только medium.
func (s *Service) saveImage(ctx context.Context, src io.Reader) (string, error) {
	img, err := s.images.SaveImage(ctx, src, "communities/", true)
	return img.Medium, err
}

func NewService(pool *pgxpool.Pool, access *Access, users *user.Service, notifications *notify.Service,
	limiter *ratelimit.Limiter, files *storage.Root, log *slog.Logger) *Service {
	return &Service{Access: access, db: pool, q: communitydb.New(pool), users: users, notify: notifications,
		limiter: limiter, files: files, log: log}
}

func (s *Service) SetCleanup(c Cleanup) { s.cleanup = c }

func page(limit, offset int) (take, skip int) { return min(max(limit, 1), maxPage), max(offset, 0) }

// NotifyStaff уведомляет администраторов и модераторов сообщества, кроме самого автора действия.
func (a *Access) NotifyStaff(ctx context.Context, n *notify.Service, communityID, actorID int, kind string, postID *int) {
	name, err := a.q.CommunityName(ctx, communityID)
	if err != nil {
		return
	}
	ids, err := a.q.StaffIDs(ctx, communitydb.StaffIDsParams{Community: communityID, Actor: actorID})
	if err != nil {
		return
	}
	for _, id := range ids {
		n.Notify(ctx, id, actorID, kind, notify.Data{PostID: postID, CommunityID: &communityID, Text: name})
	}
}

// ---------- Чтение ----------

// List — каталог: all, mine (где я участник) или managed (где у меня есть роль). Крупные сверху.
func (s *Service) List(ctx context.Context, search, filter *string, limit, offset int) ([]Community, error) {
	viewer := s.users.OptionalID(ctx)
	kind := "all"
	if filter != nil && (*filter == "mine" || *filter == "managed") {
		kind = *filter
	}
	if kind != "all" && viewer == 0 {
		return []Community{}, nil
	}
	needle := ""
	if search != nil {
		needle = cut(strings.TrimSpace(*search), 100)
	}
	take, skip := page(limit, offset)
	hits, indexed := s.finder.Hits(ctx, searchindex.Communities, needle)
	rows, err := s.q.ListCommunities(ctx, communitydb.ListCommunitiesParams{Viewer: viewer, Search: escapeLike(needle),
		Indexed: indexed, Hits: hits, Filter: kind, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Community, len(rows))
	for i, r := range rows {
		list[i] = view(card(r), viewer)
	}
	return list, nil
}

// CountByName — сколько сообществ находит поиск.
func (s *Service) CountByName(ctx context.Context, search string) (int, error) {
	search = strings.TrimSpace(search)
	hits, indexed := s.finder.Hits(ctx, searchindex.Communities, search)
	return s.q.CountCommunitiesByName(ctx, communitydb.CountCommunitiesByNameParams{Search: escapeLike(search),
		Indexed: indexed, Hits: hits})
}

// OfUser — сообщества человека для его профиля.
func (s *Service) OfUser(ctx context.Context, userID, limit int) (UserCommunities, error) {
	viewer := s.users.OptionalID(ctx)
	take, _ := page(limit, 0)
	rows, err := s.q.UserCommunities(ctx, communitydb.UserCommunitiesParams{Owner: userID, Viewer: viewer, Take: take})
	if err != nil {
		return UserCommunities{}, err
	}
	total, err := s.q.CountMemberships(ctx, userID)
	if err != nil {
		return UserCommunities{}, err
	}
	items := make([]Community, len(rows))
	for i, r := range rows {
		items[i] = view(card(r), viewer)
	}
	return UserCommunities{Total: total, Items: items}, nil
}

// Find — страница сообщества; nil, если его нет.
func (s *Service) Find(ctx context.Context, id int) (*Community, error) {
	return s.find(ctx, id, s.users.OptionalID(ctx))
}

func (s *Service) find(ctx context.Context, id, viewer int) (*Community, error) {
	row, err := s.q.CommunityByID(ctx, communitydb.CommunityByIDParams{ID: id, Viewer: viewer})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := view(row, viewer)
	links, err := s.q.CommunityLinks(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		c.Links = append(c.Links, Link{ID: l.ID, Title: l.Title, URL: l.Url})
	}
	contacts, err := s.q.CommunityContacts(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, ct := range contacts {
		c.Contacts = append(c.Contacts, Contact{User: content.Owner{ID: ct.ID, Login: ct.Login, Avatar: ct.Avatar}, Position: ct.Position})
	}
	if viewer != 0 {
		if c.HasRequested, err = s.q.HasRequested(ctx, communitydb.HasRequestedParams{CommunityId: id, UserId: viewer}); err != nil {
			return nil, err
		}
		if c.IsBanned, err = s.IsBanned(ctx, id, viewer); err != nil {
			return nil, err
		}
	}
	if c.CanModerate {
		if c.RequestsCount, err = s.q.CountRequests(ctx, id); err != nil {
			return nil, err
		}
		if c.SuggestedCount, err = s.q.CountSuggested(ctx, &id); err != nil {
			return nil, err
		}
	}
	return &c, nil
}

// mustFind — страница после изменения: сообщество точно есть.
func (s *Service) mustFind(ctx context.Context, id, viewer int) (*Community, error) {
	c, err := s.find(ctx, id, viewer)
	if err == nil && c == nil {
		err = errNotFound
	}
	return c, err
}

func (s *Service) row(ctx context.Context, id int) (communitydb.CommunityRowRow, error) {
	row, err := s.q.CommunityRow(ctx, id)
	if db.IsNoRows(err) {
		return row, errNotFound
	}
	return row, err
}

// Members — участники: старшие роли сверху, дальше по дате вступления.
func (s *Service) Members(ctx context.Context, id, limit, offset int) ([]Member, error) {
	viewer := s.users.OptionalID(ctx)
	c, err := s.row(ctx, id)
	if err != nil {
		return nil, err
	}
	if ok, err := s.CanView(ctx, id, viewer); err != nil || !ok {
		return []Member{}, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.Members(ctx, communitydb.MembersParams{Community: id, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Member, len(rows))
	for i, r := range rows {
		list[i] = Member{User: content.Owner{ID: r.ID, Login: r.Login, Avatar: r.Avatar}, Role: r.Role,
			IsOwner: r.ID == c.OwnerId, Date: r.Date}
	}
	return list, nil
}

// ---------- Создание и настройки ----------

func (s *Service) Create(ctx context.Context, name string, description *string, avatar io.Reader, isClosed *bool) (*Community, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "createCommunity", ratelimit.CreateCommunity, sess.ID); err != nil {
		return nil, err
	}
	clean, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	desc, err := cleanDescription(deref(description))
	if err != nil {
		return nil, err
	}
	avatarPath := ""
	if avatar != nil {
		if avatarPath, err = s.saveImage(ctx, avatar); err != nil {
			return nil, err
		}
	}
	var id int
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if id, err = q.InsertCommunity(ctx, communitydb.InsertCommunityParams{Name: clean, Description: desc,
			IsClosed: isClosed != nil && *isClosed, OwnerId: sess.ID, Avatar: avatarPath}); err != nil {
			return err
		}
		return q.AddMember(ctx, communitydb.AddMemberParams{CommunityId: id, UserId: sess.ID, Role: RoleAdmin, Rank: roleRank(RoleAdmin)})
	})
	if err != nil {
		s.removeImages(ctx, avatarPath)
		return nil, err
	}
	// Как и раньше, новое сообщество отдаётся карточкой: без ссылок, контактов и счётчиков заявок
	row, err := s.q.CommunityByID(ctx, communitydb.CommunityByIDParams{ID: id, Viewer: sess.ID})
	if err != nil {
		return nil, err
	}
	c := view(row, sess.ID)
	return &c, nil
}

// admin — текущий пользователь и то, что он администратор сообщества.
func (s *Service) admin(ctx context.Context, id int) (user.Session, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return sess, err
	}
	role, err := s.Role(ctx, id, sess.ID)
	if err != nil {
		return sess, err
	}
	if role != RoleAdmin {
		return sess, errNoAccess
	}
	return sess, nil
}

// moderator — текущий пользователь может разбирать заявки, предложку и чёрный список.
func (s *Service) moderator(ctx context.Context, id int) (user.Session, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return sess, err
	}
	ok, err := s.CanModerate(ctx, id, sess.ID)
	if err != nil {
		return sess, err
	}
	if !ok {
		return sess, errNoAccess
	}
	return sess, nil
}

func (s *Service) Update(ctx context.Context, id int, in UpdateInput) (*Community, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	current, err := s.row(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.admin(ctx, id); err != nil {
		return nil, err
	}
	p := communitydb.UpdateCommunityParams{ID: id, IsClosed: in.IsClosed}
	if in.Name != nil {
		name, err := cleanName(*in.Name)
		if err != nil {
			return nil, err
		}
		p.Name = &name
	}
	if in.Description != nil {
		desc, err := cleanDescription(*in.Description)
		if err != nil {
			return nil, err
		}
		p.Description = &desc
	}
	if in.Status != nil {
		status := cut(strings.TrimSpace(*in.Status), maxStatus)
		p.Status = &status
	}
	if in.Website != nil {
		site, err := cleanWebsite(*in.Website)
		if err != nil {
			return nil, err
		}
		p.Website = &site
	}
	if in.RemoveCover {
		empty := ""
		p.Cover = &empty
	}
	if p.Name == nil && p.Description == nil && p.Status == nil && p.Website == nil && p.IsClosed == nil && p.Cover == nil &&
		in.Avatar == nil && in.Cover == nil {
		return nil, errNoUpdateData
	}
	// Новые картинки сохраняются до записи в базу; если запись не удалась, они удаляются
	var fresh []string
	if in.Avatar != nil {
		avatar, err := s.saveImage(ctx, in.Avatar)
		if err != nil {
			return nil, err
		}
		p.Avatar, fresh = &avatar, append(fresh, avatar)
	}
	if in.Cover != nil {
		cover, err := s.saveImage(ctx, in.Cover)
		if err != nil {
			s.removeImages(ctx, fresh...)
			return nil, err
		}
		p.Cover, fresh = &cover, append(fresh, cover)
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.UpdateCommunity(ctx, p); err != nil {
			return err
		}
		// Сообщество открыли: все, кто ждал, становятся участниками
		if in.IsClosed != nil && !*in.IsClosed && current.IsClosed {
			if err := q.AcceptAllRequests(ctx, id); err != nil {
				return err
			}
			return q.DeleteRequests(ctx, id)
		}
		return nil
	})
	if err != nil {
		s.removeImages(ctx, fresh...)
		return nil, err
	}
	if p.Avatar != nil && current.Avatar != "" && current.Avatar != *p.Avatar {
		s.removeImages(ctx, current.Avatar)
	}
	if p.Cover != nil && current.Cover != "" && current.Cover != *p.Cover {
		s.removeImages(ctx, current.Cover)
	}
	return s.mustFind(ctx, id, sess.ID)
}

func (s *Service) SetLinks(ctx context.Context, id int, links []LinkInput) (*Community, error) {
	sess, err := s.admin(ctx, id)
	if err != nil {
		return nil, err
	}
	clean, err := cleanLinks(links)
	if err != nil {
		return nil, err
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeleteLinks(ctx, id); err != nil {
			return err
		}
		for i, l := range clean {
			if err := q.InsertLink(ctx, communitydb.InsertLinkParams{CommunityId: id, Title: l.Title, Url: l.URL, Position: i}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.mustFind(ctx, id, sess.ID)
}

// SetContacts — контакты сообщества: только его участники, по порядку, без повторов.
func (s *Service) SetContacts(ctx context.Context, id int, contacts []ContactInput) (*Community, error) {
	sess, err := s.admin(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(contacts) > maxContacts {
		return nil, apperr.Newf("Контактов не больше %d", maxContacts)
	}
	var unique []ContactInput
	var ids []int
	for _, c := range contacts {
		if !slices.Contains(ids, c.UserID) {
			ids = append(ids, c.UserID)
			unique = append(unique, c)
		}
	}
	found, err := s.q.CountMembersAmong(ctx, communitydb.CountMembersAmongParams{Community: id, Ids: ids})
	if err != nil {
		return nil, err
	}
	if found != len(ids) {
		return nil, apperr.New("Контактами могут быть только участники сообщества")
	}
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeleteContacts(ctx, id); err != nil {
			return err
		}
		for i, c := range unique {
			err := q.InsertContact(ctx, communitydb.InsertContactParams{CommunityId: id, UserId: c.UserID, Sort: i,
				Position: cut(strings.TrimSpace(deref(c.Position)), maxPosition)})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.mustFind(ctx, id, sess.ID)
}

// ---------- Вступление и выход ----------

// Join — в открытое сообщество сразу, в закрытое — заявкой, о которой узнают администраторы.
func (s *Service) Join(ctx context.Context, id int) (*Community, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "join", ratelimit.Join, sess.ID); err != nil {
		return nil, err
	}
	c, err := s.row(ctx, id)
	if err != nil {
		return nil, err
	}
	if banned, err := s.IsBanned(ctx, id, sess.ID); err != nil || banned {
		if err == nil {
			err = apperr.New("Вы в чёрном списке этого сообщества")
		}
		return nil, err
	}
	if c.IsClosed {
		member, err := s.IsMember(ctx, id, sess.ID)
		if err != nil {
			return nil, err
		}
		requested, err := s.q.HasRequested(ctx, communitydb.HasRequestedParams{CommunityId: id, UserId: sess.ID})
		if err != nil {
			return nil, err
		}
		if !member && !requested {
			if err := s.q.InsertRequest(ctx, communitydb.InsertRequestParams{CommunityId: id, UserId: sess.ID}); err != nil {
				return nil, err
			}
			s.NotifyStaff(ctx, s.notify, id, sess.ID, "community_request", nil)
		}
	} else if err := s.q.AddMember(ctx, communitydb.AddMemberParams{CommunityId: id, UserId: sess.ID, Role: RoleMember}); err != nil {
		return nil, err
	}
	return s.mustFind(ctx, id, sess.ID)
}

func (s *Service) Leave(ctx context.Context, id int) (*Community, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.row(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.OwnerId == sess.ID {
		return nil, apperr.New("Создатель не может выйти из сообщества: удалите его или передайте управление")
	}
	if err := s.forget(ctx, s.q, id, sess.ID); err != nil {
		return nil, err
	}
	return s.mustFind(ctx, id, sess.ID)
}

// forget убирает человека из участников, заявок и контактов.
func (s *Service) forget(ctx context.Context, q *communitydb.Queries, id, userID int) error {
	if err := q.RemoveMember(ctx, communitydb.RemoveMemberParams{CommunityId: id, UserId: userID}); err != nil {
		return err
	}
	if err := q.RemoveRequest(ctx, communitydb.RemoveRequestParams{CommunityId: id, UserId: userID}); err != nil {
		return err
	}
	return q.RemoveContact(ctx, communitydb.RemoveContactParams{CommunityId: id, UserId: userID})
}

// ---------- Заявки, приглашения, чёрный список ----------

func (s *Service) Requests(ctx context.Context, id, limit, offset int) ([]Member, error) {
	if _, err := s.moderator(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.Requests(ctx, communitydb.RequestsParams{Community: id, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Member, len(rows))
	for i, r := range rows {
		list[i] = Member{User: content.Owner{ID: r.ID, Login: r.Login, Avatar: r.Avatar}, Role: RoleMember, Date: r.Date}
	}
	return list, nil
}

func (s *Service) ResolveRequest(ctx context.Context, id, userID int, accept bool) (bool, error) {
	sess, err := s.moderator(ctx, id)
	if err != nil {
		return false, err
	}
	if _, err := s.q.TakeRequest(ctx, communitydb.TakeRequestParams{CommunityId: id, UserId: userID}); err != nil {
		if db.IsNoRows(err) {
			err = apperr.New("Заявка не найдена")
		}
		return false, err
	}
	if accept {
		if err := s.q.AddMember(ctx, communitydb.AddMemberParams{CommunityId: id, UserId: userID, Role: RoleMember}); err != nil {
			return false, err
		}
		name, _ := s.q.CommunityName(ctx, id)
		s.notify.Notify(ctx, userID, sess.ID, "community_accept", notify.Data{CommunityID: &id, Text: name})
	}
	return true, nil
}

// Invite — приглашение уведомлением. В закрытое сообщество приглашают только модераторы.
func (s *Service) Invite(ctx context.Context, id, targetID int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	c, err := s.row(ctx, id)
	if err != nil {
		return false, err
	}
	if member, err := s.IsMember(ctx, id, sess.ID); err != nil || !member {
		if err == nil {
			err = apperr.New("Приглашать могут только участники")
		}
		return false, err
	}
	if c.IsClosed {
		if ok, err := s.CanModerate(ctx, id, sess.ID); err != nil || !ok {
			if err == nil {
				err = apperr.New("В закрытое сообщество приглашают только администраторы")
			}
			return false, err
		}
	}
	if err := s.users.AssertExists(ctx, targetID); err != nil {
		return false, err
	}
	if member, err := s.IsMember(ctx, id, targetID); err != nil || member {
		if err == nil {
			err = apperr.New("Этот человек уже в сообществе")
		}
		return false, err
	}
	if banned, err := s.IsBanned(ctx, id, targetID); err != nil || banned {
		if err == nil {
			err = apperr.New("Этот человек в чёрном списке сообщества")
		}
		return false, err
	}
	s.notify.Notify(ctx, targetID, sess.ID, "community_invite", notify.Data{CommunityID: &id, Text: c.Name})
	return true, nil
}

// Ban — в чёрный список. Создателя нельзя; равного или старшего по роли может только создатель.
func (s *Service) Ban(ctx context.Context, id, userID int, reason *string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	c, err := s.row(ctx, id)
	if err != nil {
		return false, err
	}
	if _, err := s.moderator(ctx, id); err != nil {
		return false, err
	}
	if userID == c.OwnerId {
		return false, apperr.New("Создателя нельзя заблокировать")
	}
	actorRole, err := s.Role(ctx, id, sess.ID)
	if err != nil {
		return false, err
	}
	targetRole, err := s.Role(ctx, id, userID)
	if err != nil {
		return false, err
	}
	if targetRole != "" && sess.ID != c.OwnerId && roleRank(targetRole) >= roleRank(actorRole) {
		return false, apperr.New("Нельзя заблокировать участника с такой же или более высокой ролью")
	}
	if err := s.users.AssertExists(ctx, userID); err != nil {
		return false, err
	}
	text := cut(strings.TrimSpace(deref(reason)), maxBanReason)
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := s.forget(ctx, q, id, userID); err != nil {
			return err
		}
		return q.UpsertBan(ctx, communitydb.UpsertBanParams{CommunityId: id, UserId: userID, Reason: text})
	})
	return err == nil, err
}

func (s *Service) Unban(ctx context.Context, id, userID int) (bool, error) {
	if _, err := s.moderator(ctx, id); err != nil {
		return false, err
	}
	err := s.q.DeleteBan(ctx, communitydb.DeleteBanParams{CommunityId: id, UserId: userID})
	return err == nil, err
}

func (s *Service) Bans(ctx context.Context, id, limit, offset int) ([]Ban, error) {
	if _, err := s.moderator(ctx, id); err != nil {
		return nil, err
	}
	take, skip := page(limit, offset)
	rows, err := s.q.Bans(ctx, communitydb.BansParams{Community: id, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	list := make([]Ban, len(rows))
	for i, r := range rows {
		list[i] = Ban{User: content.Owner{ID: r.ID, Login: r.Login, Avatar: r.Avatar}, Reason: r.Reason, Date: r.Date}
	}
	return list, nil
}

// SetRole — роль участника. Роль администратора выдаёт и снимает только создатель.
func (s *Service) SetRole(ctx context.Context, id, targetID int, role string) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	c, err := s.row(ctx, id)
	if err != nil {
		return false, err
	}
	if !slices.Contains(Roles, role) {
		return false, apperr.New("Неизвестная роль")
	}
	if _, err := s.admin(ctx, id); err != nil {
		return false, err
	}
	if targetID == c.OwnerId {
		return false, apperr.New("Права создателя изменить нельзя")
	}
	member, err := s.q.Member(ctx, communitydb.MemberParams{CommunityId: id, UserId: targetID})
	if db.IsNoRows(err) {
		return false, apperr.New("Пользователь не состоит в сообществе")
	}
	if err != nil {
		return false, err
	}
	if (role == RoleAdmin || member.Role == RoleAdmin) && c.OwnerId != sess.ID {
		return false, apperr.New("Роль администратора выдаёт и снимает только создатель")
	}
	err = s.q.SetRole(ctx, communitydb.SetRoleParams{ID: member.ID, Role: role, Rank: roleRank(role)})
	return err == nil, err
}

// Remove — удалить сообщество целиком (только создатель): записи с файлами, треки, фото, видео, истории.
func (s *Service) Remove(ctx context.Context, id int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	c, err := s.row(ctx, id)
	if err != nil {
		return false, err
	}
	if c.OwnerId != sess.ID {
		return false, errNoAccess
	}
	posts, err := s.q.CommunityPostIDs(ctx, &id)
	if err != nil {
		return false, err
	}
	for _, postID := range posts {
		if err := s.cleanup.Posts.RemoveForCommunity(ctx, postID); err != nil {
			return false, err
		}
	}
	if err := s.cleanup.Tracks.RemoveCommunityTracks(ctx, id); err != nil {
		return false, err
	}
	photos, err := s.q.CommunityPhotoFiles(ctx, &id)
	if err != nil {
		return false, err
	}
	videos, err := s.q.CommunityVideoFiles(ctx, &id)
	if err != nil {
		return false, err
	}
	stories, err := s.q.CommunityStoryFiles(ctx, &id)
	if err != nil {
		return false, err
	}
	if err := s.q.DeleteCommunity(ctx, id); err != nil {
		return false, err
	}
	for _, st := range stories {
		s.removeImages(ctx, st.High, st.Medium, st.Small)
	}
	for _, ph := range photos {
		s.removeImages(ctx, ph.Medium, ph.Small)
	}
	var files []string
	for _, v := range videos {
		files = append(files, v.File, v.FileAv1, v.Hls)
	}
	s.cleanup.Videos.RemoveFilesIfUnused(ctx, files...)
	s.removeImages(ctx, c.Avatar, c.Cover)
	return true, nil
}

// removeImages удаляет файлы картинок, которые больше нигде не нужны: одинаковые картинки
// (одна аватарка у двух сообществ, одна картинка в двух историях) — общие файлы, имя — хеш содержимого.
// Если проверить не удалось, файл остаётся: лишний файл лучше пропавшей картинки.
func (s *Service) removeImages(ctx context.Context, paths ...string) {
	ctx = context.WithoutCancel(ctx)
	for _, p := range paths {
		if p == "" {
			continue
		}
		if used, err := s.q.ImageUsed(ctx, p); err != nil || used {
			continue
		}
		s.files.Remove(p, ".webp")
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// escapeLike экранирует % и _ в поиске: они ищутся как обычные символы.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// SetSearch подключает полнотекстовый поиск.
func (s *Service) SetSearch(finder *searchindex.Service) { s.finder = finder }
