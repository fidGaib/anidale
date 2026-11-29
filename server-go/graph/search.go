package graph

import (
	"context"
	"io"

	"github.com/99designs/gqlgen/graphql"
	"slices"
	"strings"

	"anidale/graph/model"
	articlesvc "anidale/internal/article"
	"anidale/internal/community"
	"anidale/internal/content"
	"anidale/internal/post"
)

const (
	maxSearchQuery = 100
	maxSearchPage  = 30
)

var searchTypes = []string{"all", "users", "posts", "music", "communities"}

// search — общий поиск по людям (логин), записям (текст), музыке (название, исполнитель) и сообществам.
// type = all — по нескольку первых результатов каждого раздела, иначе постранично только выбранный раздел.
// Счётчики разделов возвращаются всегда: по ним клиент рисует вкладки.
func (r *queryResolver) search(ctx context.Context, query string, typeArg *string, limit, page int) (*model.SearchResult, error) {
	q := []rune(strings.TrimSpace(query))
	if len(q) > maxSearchQuery {
		q = q[:maxSearchQuery]
	}
	needle := string(q)
	res := &model.SearchResult{Users: []model.User{}, Posts: []post.Post{}, Music: []content.Music{}, Communities: []community.Community{}}
	if needle == "" {
		return res, nil
	}
	kind := "all"
	if typeArg != nil && slices.Contains(searchTypes, *typeArg) {
		kind = *typeArg
	}
	take := min(max(limit, 1), maxSearchPage)
	pageNum := 0
	if kind != "all" {
		pageNum = max(page, 0)
	}
	var err error
	if res.UsersTotal, err = r.Users.CountByLogin(ctx, needle); err != nil {
		return nil, err
	}
	if res.PostsTotal, err = r.Posts.CountSearch(ctx, needle); err != nil {
		return nil, err
	}
	if res.MusicTotal, err = r.Music.Count(ctx, needle); err != nil {
		return nil, err
	}
	if res.CommunitiesTotal, err = r.Communities.CountByName(ctx, needle); err != nil {
		return nil, err
	}
	wants := func(section string) bool { return kind == "all" || kind == section }
	if wants("users") {
		offset := pageNum * take
		list, err := r.Users.List(ctx, &take, &offset, &needle)
		if err != nil {
			return nil, err
		}
		// Поиск людей: заблокировавшие зрителя не находятся, у закрытых страниц — только имя и аватар
		if res.Users, err = profileUsers(r.Privacy.Redact(ctx, list, true)); err != nil {
			return nil, err
		}
	}
	if wants("posts") {
		if res.Posts, err = r.Posts.Feed(ctx, take, pageNum, needle); err != nil {
			return nil, err
		}
	}
	if wants("music") {
		if res.Music, err = r.Music.Search(ctx, take, pageNum, needle); err != nil {
			return nil, err
		}
	}
	if wants("communities") {
		if res.Communities, err = r.Communities.List(ctx, &needle, nil, take, pageNum*take); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// Аргумент резолвера статьи называется article и закрывает пакет: перевод ввода — здесь.
func createArticleInput(in model.CreateArticle) articlesvc.Input {
	return articlesvc.Input{CommunityID: in.CommunityID, Title: in.Title, Content: in.Content,
		Cover: uploadReader(in.Cover), Images: readers(in.Images)}
}

func editArticleInput(in model.EditArticle) articlesvc.Input {
	return articlesvc.Input{Title: in.Title, Content: in.Content, Cover: uploadReader(in.Cover), Images: readers(in.Images),
		RemoveCover: boolOr(in.RemoveCover)}
}

func readers(list []graphql.Upload) []io.Reader {
	out := make([]io.Reader, len(list))
	for i, u := range list {
		out[i] = u.File
	}
	return out
}
