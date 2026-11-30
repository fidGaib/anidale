package post

import (
	"context"
	"strings"

	"anidale/internal/content"
	"anidale/internal/notify"
	"anidale/internal/post/postdb"
)

// NotifyMention — вид уведомления «вас упомянули в записи или комментарии».
const NotifyMention = "mention"

const (
	defaultSuggestions = 8
	maxSuggestions     = 20
)

// Mention — упоминание в тексте: логин, как он написан (в нижнем регистре), и кто это.
// Клиент делает ссылкой только те @логин из текста, что есть в этом списке.
type Mention struct {
	Login string        `json:"login"`
	User  content.Owner `json:"user"`
}

// resolved — упомянутые люди в порядке появления в тексте.
type resolved struct {
	ids    []int
	logins []string
}

// resolveMentions находит людей по вариантам логинов из текста (author — чьих друзей предпочесть при одинаковых логинах).
func resolveMentions(ctx context.Context, q *postdb.Queries, mentions [][]string, author int) (resolved, error) {
	out := resolved{ids: []int{}, logins: []string{}}
	var logins []string
	for _, variants := range mentions {
		logins = append(logins, variants...)
	}
	if len(logins) == 0 {
		return out, nil
	}
	rows, err := q.ResolveLogins(ctx, postdb.ResolveLoginsParams{Logins: logins, Author: author})
	if err != nil {
		return out, err
	}
	byLogin := make(map[string]int, len(rows))
	for _, r := range rows {
		byLogin[r.Login] = r.ID
	}
	seen := map[int]bool{}
	for _, variants := range mentions {
		// Самый длинный вариант, который есть среди пользователей: «@Admin[F.I.D.],» — это Admin[F.I.D.]
		for _, login := range variants {
			if id, ok := byLogin[login]; ok {
				if !seen[id] {
					seen[id] = true
					out.ids = append(out.ids, id)
					out.logins = append(out.logins, login)
				}
				break
			}
		}
	}
	return out, nil
}

// saveMarks сохраняет теги и упоминания текста записи (при создании и правке). Прежние теги заменяются,
// прежние упоминания гаснут, но помнят, что уведомление уже ушло.
func (s *Service) saveMarks(ctx context.Context, q *postdb.Queries, postID, author int, text string) error {
	marks := ParseMarks(text)
	if err := q.DeletePostTags(ctx, postID); err != nil {
		return err
	}
	if len(marks.Tags) > 0 {
		if err := q.InsertPostTags(ctx, postdb.InsertPostTagsParams{PostID: postID, Tags: marks.Tags}); err != nil {
			return err
		}
	}
	if err := q.DeactivatePostMentions(ctx, postID); err != nil {
		return err
	}
	people, err := resolveMentions(ctx, q, marks.MentionLogins, author)
	if err != nil || len(people.ids) == 0 {
		return err
	}
	return q.UpsertPostMentions(ctx, postdb.UpsertPostMentionsParams{PostID: postID, UserIds: people.ids, Logins: people.logins})
}

// notifyMentions уведомляет упомянутых в записи, кого ещё не уведомляли и кому запись видна.
// Кому не видна (архив, предложка, закрытое сообщество) — уведомление подождёт, пока запись не станет видна.
// Сбой не мешает самому действию: ошибка уходит в лог.
func (s *Service) notifyMentions(ctx context.Context, postID int) {
	pending, err := s.q.PendingPostMentions(ctx, postID)
	if err != nil || len(pending) == 0 {
		if err != nil {
			s.log.Error("не удалось прочитать упоминания", "post", postID, "err", err)
		}
		return
	}
	var owner int
	var text string
	if err := s.db.QueryRow(ctx, `SELECT owner, description FROM "Post" WHERE id = $1`, postID).Scan(&owner, &text); err != nil {
		s.log.Error("не удалось прочитать запись для упоминаний", "post", postID, "err", err)
		return
	}
	for _, userID := range pending {
		if userID != owner {
			a, err := s.access(ctx, postID, userID)
			if err != nil {
				s.log.Error("не удалось проверить доступ к записи", "post", postID, "err", err)
				continue
			}
			if !a.visible(userID) {
				continue
			}
		}
		// Сначала отметка, потом уведомление: параллельная правка не уведомит второй раз
		claimed, err := s.q.ClaimMentionNotice(ctx, postdb.ClaimMentionNoticeParams{PostId: postID, UserId: userID})
		if err != nil || claimed == 0 {
			continue
		}
		s.notify.Notify(ctx, userID, owner, NotifyMention, notify.Data{PostID: &postID, Text: text})
	}
}

// mentionsOfPosts — активные упоминания записей.
func (s *Service) mentionsOfPosts(ctx context.Context, ids []int) (map[int][]Mention, error) {
	out := map[int][]Mention{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.PostMentions(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.PostId] = append(out[r.PostId], Mention{Login: r.Login,
			User: content.Owner{ID: r.ID, Login: r.UserLogin, Avatar: r.Avatar}})
	}
	return out, nil
}

// mentionsOfComments — упоминания комментариев.
func (s *Service) mentionsOfComments(ctx context.Context, ids []int) (map[int][]Mention, error) {
	out := map[int][]Mention{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.CommentMentions(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.CommentId] = append(out[r.CommentId], Mention{Login: r.Login,
			User: content.Owner{ID: r.ID, Login: r.UserLogin, Avatar: r.Avatar}})
	}
	return out, nil
}

// orEmpty — список для поля [Mention!]!: nil не годится.
func orEmpty(list []Mention) []Mention {
	if list == nil {
		return []Mention{}
	}
	return list
}

// commentMentions сохраняет упоминания нового комментария и уведомляет упомянутых.
// Автора записи не уведомляем: он и так получает уведомление о комментарии.
func (s *Service) commentMentions(ctx context.Context, comment *Comment, postOwner int) {
	people, err := resolveMentions(ctx, s.q, ParseMarks(comment.Text).MentionLogins, comment.User.ID)
	if err == nil && len(people.ids) > 0 {
		err = s.q.InsertCommentMentions(ctx, postdb.InsertCommentMentionsParams{CommentID: comment.ID,
			UserIds: people.ids, Logins: people.logins})
	}
	if err != nil {
		s.log.Error("не удалось сохранить упоминания комментария", "comment", comment.ID, "err", err)
		return
	}
	byID := map[int]content.Owner{}
	if len(people.ids) > 0 {
		list, err := s.mentionsOfComments(ctx, []int{comment.ID})
		if err != nil {
			s.log.Error("не удалось прочитать упоминания комментария", "comment", comment.ID, "err", err)
		}
		comment.Mentions = orEmpty(list[comment.ID])
		for _, m := range comment.Mentions {
			byID[m.User.ID] = m.User
		}
	}
	for _, userID := range people.ids {
		if userID == comment.User.ID || userID == postOwner {
			continue
		}
		if ok, err := s.CanSee(ctx, comment.PostID, userID); err != nil || !ok {
			continue
		}
		s.notify.Notify(ctx, userID, comment.User.ID, NotifyMention, notify.Data{PostID: &comment.PostID, Text: comment.Text})
	}
}

// ByTag — записи с тегом, новые сверху. Права — как в общей ленте: без архива и предложенных,
// записи закрытых сообществ — только участникам. Не тег — пустой список.
func (s *Service) ByTag(ctx context.Context, tag string, limit, page int) ([]Post, error) {
	clean, ok := NormalizeTag(tag)
	if !ok {
		return []Post{}, nil
	}
	viewer := s.users.OptionalID(ctx)
	take, skip := pageOf(limit, page)
	ids, err := s.q.TagIDs(ctx, postdb.TagIDsParams{Tag: clean, Viewer: viewer, Take: take, Skip: skip})
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, ids, viewer)
}

// MentionSuggestions — подсказка при наборе @: люди, чей логин начинается с search; друзья первыми.
// Пустой search — друзья.
func (s *Service) MentionSuggestions(ctx context.Context, search string, limit *int) ([]content.Owner, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	take := defaultSuggestions
	if limit != nil {
		take = min(max(*limit, 1), maxSuggestions)
	}
	prefix := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(search), "@"))
	if runes(prefix) > maxLoginLength {
		return []content.Owner{}, nil
	}
	prefix = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix)
	rows, err := s.q.MentionCandidates(ctx, postdb.MentionCandidatesParams{Viewer: sess.ID, Prefix: prefix, Take: take})
	if err != nil {
		return nil, err
	}
	out := make([]content.Owner, len(rows))
	for i, r := range rows {
		out[i] = content.Owner{ID: r.ID, Login: r.Login, Avatar: r.Avatar}
	}
	return out, nil
}

// attachCommentMentions заполняет упоминания у комментариев и у ответов, пришедших вместе с ними.
func (s *Service) attachCommentMentions(ctx context.Context, comments []Comment) error {
	var ids []int
	for _, c := range comments {
		ids = append(ids, c.ID)
		for _, r := range c.Replies {
			ids = append(ids, r.ID)
		}
	}
	mentions, err := s.mentionsOfComments(ctx, ids)
	if err != nil {
		return err
	}
	for i := range comments {
		comments[i].Mentions = orEmpty(mentions[comments[i].ID])
		for j := range comments[i].Replies {
			r := &comments[i].Replies[j]
			r.Mentions = orEmpty(mentions[r.ID])
		}
	}
	return nil
}
