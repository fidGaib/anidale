package graph

import (
	"context"
	"io"

	"github.com/99designs/gqlgen/graphql"

	"anidale/graph/model"
	messagesvc "anidale/internal/message"
	postsvc "anidale/internal/post"
	usersvc "anidale/internal/user"
)

// Переводы из моделей сервисов в модели схемы. Отдельно от *.resolvers.go:
// gqlgen переписывает те файлы и уносит в конец всё, что не похоже на резолвер.

func profileUser(p usersvc.Profile) *model.User {
	created := p.CreatedAt
	return &model.User{
		ID:              p.ID,
		Email:           p.Email,
		Login:           p.Login,
		Avatar:          p.Avatar,
		Status:          &p.Status,
		City:            &p.City,
		Work:            &p.Work,
		Education:       &p.Education,
		About:           &p.About,
		Website:         &p.Website,
		BirthDate:       p.BirthDate,
		IsActivated:     p.IsActivated,
		CreatedAt:       &created,
		BackgroundImage: &p.BackgroundImage,
		IsDeleted:       p.Deleted,
	}
}

// profileUpdate — изменения профиля из входа GraphQL.
func profileUpdate(ctx context.Context, in *model.UpdateUser) usersvc.Update {
	u := usersvc.Update{
		Login:        in.Login,
		Status:       in.Status,
		City:         in.City,
		Work:         in.Work,
		Education:    in.Education,
		About:        in.About,
		Website:      in.Website,
		BirthDate:    in.BirthDate,
		SetBirthDate: in.BirthDate != nil || inputHasNull(ctx, "birthDate"),
	}
	if in.Avatar != nil {
		u.Avatar = in.Avatar.File
	}
	if in.BackgroundImage != nil {
		u.Cover = in.BackgroundImage.File
	}
	return u
}

func authUser(a usersvc.Auth) *model.User {
	u := profileUser(a.Profile)
	if a.TotpTicket != "" {
		u.TotpTicket = &a.TotpTicket
		return u
	}
	u.AccessToken = &a.AccessToken
	u.RefreshToken = &a.RefreshToken
	return u
}

// inputHasNull — клиент явно передал null в поле входного объекта из переменных (а не пропустил его).
// gqlgen и то и другое превращает в nil, а для «стереть дату рождения» разница важна.
func inputHasNull(ctx context.Context, field string) bool {
	oc := graphql.GetOperationContext(ctx)
	if oc == nil {
		return false
	}
	for _, v := range oc.Operation.VariableDefinitions {
		raw, ok := oc.Variables[v.Variable].(map[string]any)
		if !ok {
			continue
		}
		if value, present := raw[field]; present && value == nil {
			return true
		}
	}
	return false
}

// profileUsers — список профилей для полей типа [User!]!.
func profileUsers(list []usersvc.Profile, err error) ([]model.User, error) {
	if err != nil {
		return nil, err
	}
	users := make([]model.User, len(list))
	for i, p := range list {
		users[i] = *profileUser(p)
	}
	return users, nil
}

// str — значение необязательной строки или "".
func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// postInput — новая запись из входа GraphQL. Пустые элементы списков файлов пропускаются.
func postInput(in model.CreatePost) postsvc.CreateInput {
	uploads := func(list []*graphql.Upload) []postsvc.Upload {
		var out []postsvc.Upload
		for _, u := range list {
			if u != nil {
				out = append(out, postsvc.Upload{File: u.File, Name: u.Filename})
			}
		}
		return out
	}
	return postsvc.CreateInput{
		Description:  str(in.Description),
		Images:       uploads(in.Images),
		Uncompressed: boolOr(in.Uncompressed),
		Videos:       uploads(in.Videos),
		CommunityID:  in.CommunityID,
		Music:        uploads(in.Music),
		MusicIDs:     in.MusicIds,
		VideoIDs:     in.VideoIds,
		Poll:         pollInput(in.Poll),
		ImageLayout:  str(in.ImageLayout),
	}
}

// messageFiles — вложения сообщения из загрузок GraphQL.
func messageFiles(list []graphql.Upload, uncompressed bool) []messagesvc.File {
	files := make([]messagesvc.File, len(list))
	for i, u := range list {
		files[i] = messagesvc.File{Reader: u.File, Name: u.Filename, Size: u.Size, ContentType: u.ContentType,
			Uncompressed: uncompressed}
	}
	return files
}

// boolOr — значение необязательного флага или false.
func boolOr(b *bool) bool { return b != nil && *b }

// uploadReader — содержимое необязательной загрузки или nil.
func uploadReader(u *graphql.Upload) io.Reader {
	if u == nil {
		return nil
	}
	return u.File
}

// intOr — значение необязательного аргумента или def.
func intOr(v *int, def int) int {
	if v == nil {
		return def
	}
	return *v
}
