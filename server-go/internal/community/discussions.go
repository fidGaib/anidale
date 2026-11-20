package community

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/community/communitydb"
	"anidale/internal/content"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/user"
)

// Topic — тема обсуждения с автором, числом сообщений и началом последнего.
type Topic struct {
	ID            int
	Title         string
	Pinned        bool
	Closed        bool
	Date          time.Time
	LastMessageAt time.Time
	CommunityID   int
	Author        content.Owner
	MessagesCount int
	LastText      string
}

type DiscussionMessage struct {
	ID      int
	Text    string
	Date    time.Time
	TopicID int
	Author  content.Owner
}

const (
	maxTopicTitle  = 120
	maxTopicText   = 3000
	maxTopicsPage  = 100
	maxMessagePage = 100
	lastTextLength = 100
)

var errTopicNotFound = apperr.New("Тема не найдена")

func topicView(r communitydb.TopicRow) Topic {
	return Topic{ID: r.ID, Title: r.Title, Pinned: r.Pinned, Closed: r.Closed, Date: r.Date, LastMessageAt: r.LastMessageAt,
		CommunityID: r.CommunityId, Author: content.Owner{ID: r.AuthorID, Login: r.AuthorLogin, Avatar: r.AuthorAvatar},
		MessagesCount: r.MessagesCount, LastText: cut(oneLine(r.LastText), lastTextLength)}
}

func cleanTopicTitle(value string) (string, error) {
	title := oneLine(value)
	if title == "" {
		return "", apperr.New("Введите название темы")
	}
	if runes(title) > maxTopicTitle {
		return "", apperr.Newf("Название темы длиннее %d символов", maxTopicTitle)
	}
	return title, nil
}

func cleanTopicText(value string) (string, error) {
	text := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n"))
	if text == "" {
		return "", apperr.New("Введите сообщение")
	}
	if runes(text) > maxTopicText {
		return "", apperr.Newf("Сообщение длиннее %d символов", maxTopicText)
	}
	return text, nil
}

// canWrite — писать в обсуждениях могут участники, которых нет в чёрном списке.
func (s *Service) canWrite(ctx context.Context, communityID, userID int) error {
	banned, err := s.IsBanned(ctx, communityID, userID)
	if err != nil {
		return err
	}
	if banned {
		return apperr.New("Вы в чёрном списке сообщества")
	}
	member, err := s.IsMember(ctx, communityID, userID)
	if err != nil {
		return err
	}
	if !member {
		return apperr.New("Писать в обсуждениях могут только участники сообщества")
	}
	return nil
}

// Topics — закреплённые сверху, дальше по времени последнего сообщения.
func (s *Service) Topics(ctx context.Context, communityID, limit, offset int) ([]Topic, error) {
	if ok, err := s.CanView(ctx, communityID, s.users.OptionalID(ctx)); err != nil || !ok {
		return []Topic{}, err
	}
	rows, err := s.q.Topics(ctx, communitydb.TopicsParams{Community: communityID, Take: min(max(limit, 1), maxTopicsPage),
		Skip: max(offset, 0)})
	if err != nil {
		return nil, err
	}
	list := make([]Topic, len(rows))
	for i, r := range rows {
		list[i] = topicView(communitydb.TopicRow(r))
	}
	return list, nil
}

func (s *Service) Topic(ctx context.Context, topicID int) (*Topic, error) {
	row, err := s.q.Topic(ctx, topicID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if ok, err := s.CanView(ctx, row.CommunityId, s.users.OptionalID(ctx)); err != nil || !ok {
		return nil, err
	}
	t := topicView(row)
	return &t, nil
}

// writer — проверенный пользователь, который не превысил частоту сообщений в обсуждениях.
func (s *Service) writer(ctx context.Context) (user.Session, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return sess, err
	}
	return sess, s.limiter.Throttle(ctx, "discussion", ratelimit.Discussion, sess.ID)
}

// CreateTopic — тема вместе с первым сообщением.
func (s *Service) CreateTopic(ctx context.Context, communityID int, title, text string) (*Topic, error) {
	sess, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.row(ctx, communityID); err != nil {
		return nil, err
	}
	if err := s.canWrite(ctx, communityID, sess.ID); err != nil {
		return nil, err
	}
	cleanTitle, err := cleanTopicTitle(title)
	if err != nil {
		return nil, err
	}
	cleanText, err := cleanTopicText(text)
	if err != nil {
		return nil, err
	}
	var id int
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if id, err = q.InsertTopic(ctx, communitydb.InsertTopicParams{Title: cleanTitle, CommunityId: communityID, AuthorId: sess.ID}); err != nil {
			return err
		}
		_, err := q.InsertDiscussionMessage(ctx, communitydb.InsertDiscussionMessageParams{TopicId: id, AuthorId: sess.ID, Text: cleanText})
		return err
	})
	if err != nil {
		return nil, err
	}
	row, err := s.q.Topic(ctx, id)
	if err != nil {
		return nil, err
	}
	t := topicView(row)
	return &t, nil
}

func (s *Service) Messages(ctx context.Context, topicID, limit, offset int) ([]DiscussionMessage, error) {
	topic, err := s.q.TopicRow(ctx, topicID)
	if db.IsNoRows(err) {
		return []DiscussionMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	if ok, err := s.CanView(ctx, topic.CommunityId, s.users.OptionalID(ctx)); err != nil || !ok {
		return []DiscussionMessage{}, err
	}
	rows, err := s.q.DiscussionMessages(ctx, communitydb.DiscussionMessagesParams{Topic: topicID,
		Take: min(max(limit, 1), maxMessagePage), Skip: max(offset, 0)})
	if err != nil {
		return nil, err
	}
	list := make([]DiscussionMessage, len(rows))
	for i, r := range rows {
		list[i] = DiscussionMessage{ID: r.ID, Text: r.Text, Date: r.Date, TopicID: r.TopicId,
			Author: content.Owner{ID: r.AuthorID, Login: r.AuthorLogin, Avatar: r.AuthorAvatar}}
	}
	return list, nil
}

// AddMessage — в закрытую тему пишут только модераторы.
func (s *Service) AddMessage(ctx context.Context, topicID int, text string) (*DiscussionMessage, error) {
	sess, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	topic, err := s.q.TopicRow(ctx, topicID)
	if db.IsNoRows(err) {
		return nil, errTopicNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.canWrite(ctx, topic.CommunityId, sess.ID); err != nil {
		return nil, err
	}
	if topic.Closed {
		if ok, err := s.CanModerate(ctx, topic.CommunityId, sess.ID); err != nil || !ok {
			if err == nil {
				err = apperr.New("Тема закрыта")
			}
			return nil, err
		}
	}
	clean, err := cleanTopicText(text)
	if err != nil {
		return nil, err
	}
	var row communitydb.InsertDiscussionMessageRow
	err = db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if row, err = q.InsertDiscussionMessage(ctx, communitydb.InsertDiscussionMessageParams{TopicId: topicID, AuthorId: sess.ID, Text: clean}); err != nil {
			return err
		}
		return q.TouchTopic(ctx, communitydb.TouchTopicParams{ID: topicID, LastMessageAt: time.Now().UTC()})
	})
	if err != nil {
		return nil, err
	}
	return &DiscussionMessage{ID: row.ID, Text: clean, Date: row.Date, TopicID: topicID,
		Author: content.Owner{ID: sess.ID, Login: sess.Login, Avatar: sess.Avatar}}, nil
}

// authorOrModerator — удалять может автор или модератор сообщества.
func (s *Service) authorOrModerator(ctx context.Context, authorID, communityID int) error {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return err
	}
	if authorID == sess.ID {
		return nil
	}
	ok, err := s.CanModerate(ctx, communityID, sess.ID)
	if err == nil && !ok {
		err = errNoAccess
	}
	return err
}

func (s *Service) RemoveMessage(ctx context.Context, messageID int) (bool, error) {
	if _, err := s.users.Current(ctx); err != nil {
		return false, err
	}
	m, err := s.q.DiscussionMessageRow(ctx, messageID)
	if db.IsNoRows(err) {
		return false, apperr.New("Сообщение не найдено")
	}
	if err != nil {
		return false, err
	}
	if err := s.authorOrModerator(ctx, m.AuthorId, m.CommunityId); err != nil {
		return false, err
	}
	err = s.q.DeleteDiscussionMessage(ctx, messageID)
	return err == nil, err
}

func (s *Service) RemoveTopic(ctx context.Context, topicID int) (bool, error) {
	if _, err := s.users.Current(ctx); err != nil {
		return false, err
	}
	t, err := s.q.TopicRow(ctx, topicID)
	if db.IsNoRows(err) {
		return false, errTopicNotFound
	}
	if err != nil {
		return false, err
	}
	if err := s.authorOrModerator(ctx, t.AuthorId, t.CommunityId); err != nil {
		return false, err
	}
	err = s.q.DeleteTopic(ctx, topicID)
	return err == nil, err
}

// SetTopicFlags — закрепить или закрыть тему: только модераторы.
func (s *Service) SetTopicFlags(ctx context.Context, topicID int, pinned, closed *bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	t, err := s.q.TopicRow(ctx, topicID)
	if db.IsNoRows(err) {
		return false, errTopicNotFound
	}
	if err != nil {
		return false, err
	}
	if ok, err := s.CanModerate(ctx, t.CommunityId, sess.ID); err != nil || !ok {
		if err == nil {
			err = errNoAccess
		}
		return false, err
	}
	err = s.q.SetTopicFlags(ctx, communitydb.SetTopicFlagsParams{ID: topicID, Pinned: pinned, Closed: closed})
	return err == nil, err
}
