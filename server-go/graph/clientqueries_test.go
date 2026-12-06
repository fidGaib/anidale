package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"anidale/graph/generated"
	"anidale/internal/anime"
	"anidale/internal/article"
	"anidale/internal/community"
	"anidale/internal/friend"
	"anidale/internal/message"
	"anidale/internal/moderation"
	"anidale/internal/music"
	"anidale/internal/photo"
	"anidale/internal/platform/filehash"
	"anidale/internal/platform/httpx"
	"anidale/internal/platform/seal"
	"anidale/internal/poll"
	"anidale/internal/post"
	"anidale/internal/privacy"
	"anidale/internal/social"
	"anidale/internal/story"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
	"anidale/internal/video"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

// logBuffer собирает журнал обработчика: в нём текст внутренних ошибок, которые клиенту не показываются.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.buf.String()
	b.buf.Reset()
	return s
}

type app struct {
	t       *testing.T
	handler http.Handler
	schema  *ast.Schema
	log     *logBuffer
	r       *Resolver
}

// newApp собирает сервер, как cmd/anidale, на временной базе, Redis в памяти и поддельном media.
func newApp(t *testing.T) *app {
	t.Helper()
	d := testsvc.New(t)
	pool := testenv.DB(t)
	images, _ := testsvc.Media(t, d.Files)
	images.UseCache(pool)
	d.Users.SetImages(images, d.Files)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelError}))

	animeService := anime.NewService(pool, d.Redis, d.Users, d.Files.Full(""), images, log)
	animeService.SetFiles(d.Files)
	animeService.SetImages(images)
	animeService.SetPlayback(true)
	animeService.SetNotifier(d.Notify)
	animeService.SetRealtime(d.Hub)
	videos := video.NewService(pool, d.Users, d.Access, d.Limiter, d.Files)
	videos.SetUploads(true)
	videos.SetTranscoder(nudgeNothing{})
	tracks := music.NewService(pool, d.Redis, d.Users, d.Access, d.Notify, d.Files, log)
	photos := photo.NewService(pool, d.Users, d.Access, d.Files, images, d.Limiter)
	posts := post.NewService(pool, d.Users, d.Access, d.Notify, d.Limiter, d.Files,
		post.Attachments{Videos: videos, Music: tracks, Images: images}, log)
	posts.SetRealtime(d.Hub)
	polls := poll.NewService(pool, d.Users, d.Limiter)
	polls.SetRealtime(d.Hub)
	polls.SetPosts(posts)
	posts.SetPolls(polls)
	tracks.SetRealtime(d.Hub)
	hashes := filehash.New(pool, d.Files, log)
	tracks.SetHashes(hashes)
	videos.SetHashes(hashes)
	videos.SetPosts(posts)
	tracks.SetPosts(posts)
	photos.SetPosts(posts)
	communities := community.NewService(pool, d.Access, d.Users, d.Notify, d.Limiter, d.Files, log)
	communities.SetImages(images)
	communities.SetCleanup(community.Cleanup{Posts: posts, Tracks: tracks, Videos: videos})
	friends := friend.NewService(pool, d.Redis, d.Users)
	priv := privacy.NewService(pool, d.Users, friends)
	friends.SetGuard(priv)
	posts.SetPrivacy(priv)
	messages := message.NewService(pool, d.Users, d.Hub, d.Limiter, d.Files, images, keys, log)
	messages.SetPrivacy(priv)
	r := &Resolver{
		Users: d.Users, Anime: animeService, Friends: friends, Posts: posts,
		Photos: photos, Videos: videos, Music: tracks, Privacy: priv,
		Messages:      messages,
		Notifications: d.Notify, Communities: communities,
		Articles: article.NewService(pool, d.Users, d.Access, posts, d.Limiter, d.Files, images, log),
		Stories:  story.NewService(pool, d.Users, d.Access, d.Hub, d.Files, images, d.Limiter, log),
		Polls:    polls,
	}
	r.Social = social.New(social.Config{VKClientID: "1", TelegramBotToken: "1:x", SiteURL: "http://localhost"}, d.Users, log)
	r.Moderation = moderation.New(pool, d.Users, posts, animeService, messages, d.Limiter, log)
	h := httpx.WithRequest(false, false)(NewHandler(r, false, log))
	return &app{t: t, handler: h, log: logs, r: r,
		schema: generated.NewExecutableSchema(generated.Config{Resolvers: r}).Schema()}
}

type nudgeNothing struct{}

func (nudgeNothing) Nudge() {}

type gqlError struct {
	Message    string         `json:"message"`
	Path       []any          `json:"path"`
	Extensions map[string]any `json:"extensions"`
}

type response struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors []gqlError                 `json:"errors"`
}

// do отправляет запрос; файлы (переменные типа File) уходят частями multipart, как у apollo-upload-client.
func (a *app) do(refresh, query string, vars map[string]any, files map[string][]byte) response {
	a.t.Helper()
	var req *http.Request
	if len(files) == 0 {
		body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
		req = httptest.NewRequest(http.MethodPost, "/graphql", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		ops, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
		_ = mw.WriteField("operations", string(ops))
		paths := make([]string, 0, len(files))
		for p := range files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		mapping := map[string][]string{}
		for i, p := range paths {
			mapping[fmt.Sprint(i)] = []string{p}
		}
		m, _ := json.Marshal(mapping)
		_ = mw.WriteField("map", string(m))
		for i, p := range paths {
			part, _ := mw.CreateFormFile(fmt.Sprint(i), "file.png")
			_, _ = part.Write(files[p])
		}
		_ = mw.Close()
		req = httptest.NewRequest(http.MethodPost, "/graphql", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
	}
	if refresh != "" {
		req.AddCookie(&http.Cookie{Name: "refreshToken", Value: refresh})
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	var res response
	raw, _ := io.ReadAll(rec.Body)
	if err := json.Unmarshal(raw, &res); err != nil {
		a.t.Fatalf("ответ не JSON (%d): %s", rec.Code, raw)
	}
	return res
}

// seeds — по одному объекту каждого вида: id подставляются в переменные запросов клиента.
type seeds struct {
	admin, other     testenv.User
	adminTok, other_ string
	ids              map[string]int
	party            string
}

func (a *app) seed() seeds {
	t := a.t
	s := seeds{admin: testenv.NewUser(t, testenv.Admin()), other: testenv.NewUser(t), ids: map[string]int{}}
	s.adminTok, s.other_ = testenv.RefreshToken(t, s.admin), testenv.RefreshToken(t, s.other)
	actx, octx := testenv.Ctx(t, s.admin), testenv.Ctx(t, s.other)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	p, err := a.r.Posts.Create(octx, post.CreateInput{Description: "запись для проверки",
		Images: []post.Upload{{File: testsvc.Image("картинка записи")}}})
	must(err)
	s.ids["post"] = p.ID
	s.ids["postImage"] = p.Images[0].ID
	pp, err := a.r.Posts.Create(octx, post.CreateInput{Poll: &poll.Input{Question: "Опрос для проверки", Options: []string{"Да", "Нет"}}})
	must(err)
	s.ids["poll"] = pp.Poll.ID
	s.ids["pollOption"] = pp.Poll.Options[0].ID
	c, err := a.r.Posts.AddComment(actx, p.ID, "комментарий", nil)
	must(err)
	s.ids["comment"] = c.ID
	cm, err := a.r.Communities.Create(actx, "Сообщество для проверки", nil, nil, nil)
	must(err)
	s.ids["community"] = cm.ID
	_, err = a.r.Communities.Join(octx, cm.ID)
	must(err)
	topic, err := a.r.Communities.CreateTopic(actx, cm.ID, "Тема", "Первое сообщение")
	must(err)
	s.ids["topic"] = topic.ID
	m, err := a.r.Messages.Send(actx, s.other.ID, ptr("привет"), nil, nil)
	must(err)
	s.ids["message"] = m.ID
	ph, err := a.r.Photos.Create(octx, testsvc.Image("фото"), "", nil)
	must(err)
	s.ids["photo"] = ph.ID
	v, err := a.r.Videos.Create(octx, strings.NewReader("\x00\x00\x00\x18ftypisomролик"), "clip.mp4", nil, nil)
	must(err)
	s.ids["video"] = v.ID
	tr, err := a.r.Music.Create(octx, "Трек", nil, strings.NewReader("ID3\x04\x00\x00\x00\x00\x00\x00трек"), nil)
	must(err)
	s.ids["music"] = tr.ID
	st, err := a.r.Stories.Create(octx, testsvc.Image("история"), "", nil, nil)
	must(err)
	s.ids["story"] = st.ID
	rel, err := a.r.Anime.SaveRelease(actx, anime.ReleaseInput{Title: "Релиз для проверки", Year: 2024, Season: "Осень",
		Type: "ТВ", AgeRating: "16+", Status: "ongoing", IsPublished: ptr(true), Genres: []string{"Экшен"},
		Poster: testsvc.Image("постер")})
	must(err)
	s.ids["release"] = rel.ID
	s.ids["genre"] = rel.Genres[0].ID
	ep, err := a.r.Anime.SaveEpisode(actx, anime.EpisodeInput{ReleaseID: rel.ID, Number: 1,
		Video: strings.NewReader("\x00\x00\x00\x18ftypisomсерия"), VideoName: "1.mp4"})
	must(err)
	s.ids["episode"] = ep.ID
	sch, err := a.r.Anime.SaveSchedule(actx, rel.ID, 2, time.Now().Add(48*time.Hour))
	must(err)
	s.ids["schedule"] = sch.ID
	ec, err := a.r.Anime.AddEpisodeComment(actx, ep.ID, "комментарий к серии")
	must(err)
	s.ids["episodeComment"] = ec.ID
	party, err := a.r.Anime.CreateWatchParty(actx, rel.ID, ep.ID)
	must(err)
	s.party = party.Code
	art, err := a.r.Articles.Create(actx, article.Input{Title: "Статья", Content: `[{"type":"p","text":"текст"}]`})
	must(err)
	s.ids["article"] = art.Article.ID
	return s
}

func ptr[T any](v T) *T { return &v }

// idFor — какой объект скорее всего имеет в виду переменная запроса name.
func (s seeds) idFor(op, name string) int {
	switch name {
	case "userId", "owner", "to":
		return s.other.ID
	case "postId":
		return s.ids["post"]
	case "pollId":
		return s.ids["poll"]
	case "optionId", "optionIds":
		return s.ids["pollOption"]
	case "communityId":
		return s.ids["community"]
	case "releaseId":
		return s.ids["release"]
	case "episodeId":
		return s.ids["episode"]
	case "topicId":
		return s.ids["topic"]
	case "messageId", "replyTo":
		return s.ids["message"]
	}
	for _, rule := range []struct{ part, kind string }{
		{"EPISODE_COMMENT", "episodeComment"}, {"COMMENT", "comment"}, {"DISCUSSION_MESSAGE", "topic"},
		{"DISCUSSION", "topic"}, {"TOPIC", "topic"}, {"MESSAGE", "message"}, {"ARTICLE", "article"},
		{"STORY", "story"}, {"PHOTO", "photo"}, {"VIDEO", "video"}, {"MUSIC", "music"}, {"GENRE", "genre"},
		{"SCHEDULE", "schedule"}, {"EPISODE", "episode"}, {"ANIME", "release"}, {"COMMUNITY", "community"},
		{"PROFILE", "user"}, {"USER", "user"}, {"FRIEND", "user"}, {"SUBSCRI", "user"}, {"PRESENCE", "user"},
	} {
		if strings.Contains(op, rule.part) {
			if rule.kind == "user" {
				return s.other.ID
			}
			return s.ids[rule.kind]
		}
	}
	return s.ids["post"]
}

// value — правдоподобное значение переменной по имени и типу; файлы — в files по пути variables.*.
func (a *app) value(s seeds, op, path, name string, typ *ast.Type, files map[string][]byte) any {
	if typ.Elem != nil {
		if name == "options" {
			return []any{"Да", "Нет"} // варианты опроса: меньше двух сервер не примет
		}
		item := a.value(s, op, path+".0", name, typ.Elem, files)
		if item == nil && typ.Elem.NamedType != "File" {
			return []any{}
		}
		// Список файлов — [null]: на место null multipart подставит файл
		return []any{item}
	}
	switch typ.NamedType {
	case "File":
		files[path] = []byte(testsvc.ImageMagic + "файл " + path)
		return nil
	case "Int":
		switch name {
		case "limit":
			return 10
		case "offset", "page":
			return 0
		case "score":
			return 8
		case "number", "episodeNumber":
			return 3
		case "year":
			return 2024
		case "beforeId":
			return nil
		}
		return s.idFor(op, name)
	case "Float":
		return 12.5
	case "Boolean":
		return name != "forEveryone"
	case "Date":
		return time.Now().Add(time.Hour).UnixMilli()
	case "String", "ID":
		switch name {
		case "code":
			return s.party
		case "email":
			return "nobody@example.com"
		case "status":
			if strings.Contains(path, "input.") {
				return "ongoing" // статус релиза
			}
			if strings.Contains(op, "ANIME") {
				return "watching"
			}
		case "season":
			return "Осень"
		case "type":
			if strings.Contains(path, "input.") {
				return "ТВ"
			}
			if strings.Contains(op, "NOTIFICATION") {
				return "like" // вид уведомлений
			}
			return nil
		case "ageRating":
			return "16+"
		case "role":
			return "editor"
		case "reason":
			return "spam"
		case "source":
			return "ALBUM"
		case "emoji":
			return "🔥"
		case "kind":
			return "all"
		case "sort", "filter":
			return nil
		case "website":
			return "anidale.ru"
		case "duration":
			return "24:00"
		case "url":
			return "https://example.com"
		case "content":
			return `[{"type":"p","text":"текст статьи"}]`
		case "profile", "friends", "messages", "comments":
			if op == "UPDATE_PRIVACY" {
				return "all" // приватность: all | friends | nobody
			}
		}
		return "Проверка " + name
	}
	def := a.schema.Types[typ.NamedType]
	if def == nil {
		a.t.Fatalf("%s: неизвестный тип %s", op, typ.NamedType)
	}
	switch def.Kind {
	case ast.Enum:
		return def.EnumValues[0].Name
	case ast.InputObject:
		obj := map[string]any{}
		for _, f := range def.Fields {
			v := a.value(s, op, path+"."+f.Name, f.Name, f.Type, files)
			if v != nil || f.Type.NonNull {
				obj[f.Name] = v
			}
		}
		return obj
	}
	return nil
}

// destructive — операции, после которых проверять остальные было бы не на чем; идут последними.
func destructive(name string) bool {
	for _, p := range []string{"REMOVE", "DELETE", "BAN_", "LEAVE", "SIGNOUT", "CHANGE_PASSWORD", "RESOLVE_POST_REPORTS",
		"BLOCK_USER"} {
		if strings.Contains(name, p) {
			return true
		}
	}
	return false
}

// Каждый запрос и мутация клиента проходят через настоящий обработчик GraphQL: ответ — данные или
// понятная пользователю ошибка, но не «Внутренняя ошибка сервера» и не расхождение со схемой.
func TestClientOperationsAgainstServer(t *testing.T) {
	raw, err := os.ReadFile("../../loadtest/queries.json")
	if err != nil {
		t.Skip("нет loadtest/queries.json:", err)
	}
	var queries map[string]string
	if err := json.Unmarshal(raw, &queries); err != nil {
		t.Fatal(err)
	}
	a := newApp(t)
	s := a.seed()
	a.log.take()

	names := make([]string, 0, len(queries))
	for name := range queries {
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool {
		di, dj := destructive(names[i]), destructive(names[j])
		if di != dj {
			return !di
		}
		if names[i] == "SIGNOUT" || names[j] == "SIGNOUT" {
			return names[j] == "SIGNOUT"
		}
		return names[i] < names[j]
	})

	ran, succeeded := 0, 0
	for _, name := range names {
		doc, gerr := gqlparser.LoadQuery(a.schema, queries[name])
		if gerr != nil {
			t.Errorf("%s: запрос клиента не проходит схему сервера: %v", name, gerr)
			continue
		}
		op := doc.Operations[0]
		vars := map[string]any{}
		files := map[string][]byte{}
		for _, v := range op.VariableDefinitions {
			if val := a.value(s, name, "variables."+v.Variable, v.Variable, v.Type, files); val != nil || v.Type.NonNull {
				vars[v.Variable] = val
			}
		}
		for _, tok := range []string{s.adminTok, ""} {
			who := "админ"
			if tok == "" {
				who = "гость"
			}
			res := a.do(tok, queries[name], vars, files)
			ran++
			for _, e := range res.Errors {
				if e.Message == "Внутренняя ошибка сервера" || strings.Contains(e.Message, "internal") {
					t.Errorf("%s (%s): внутренняя ошибка в %v\n%s", name, who, e.Path, a.log.take())
				}
				if code, _ := e.Extensions["code"].(string); code == "GRAPHQL_VALIDATION_FAILED" || code == "GRAPHQL_PARSE_FAILED" {
					t.Errorf("%s (%s): %s", name, who, e.Message)
				}
				if strings.Contains(e.Message, "cannot be null") || strings.Contains(e.Message, "must be defined") {
					t.Errorf("%s (%s): переменные: %s", name, who, e.Message)
				}
			}
			if tok != "" {
				if len(res.Errors) == 0 {
					succeeded++
				} else {
					t.Logf("%s: %s", name, res.Errors[0].Message)
				}
			}
			if files != nil && len(files) > 0 {
				// Файлы прочитаны первым запросом; гостю те же части не нужны
				break
			}
		}
	}
	t.Logf("запусков: %d; у админа без ошибок %d из %d операций клиента", ran, succeeded, len(queries))
	// Проверка не должна проходить вхолостую: большинство операций с правдоподобными данными выполняется
	if succeeded < len(queries)*3/4 {
		t.Errorf("без ошибок только %d из %d операций: данные для проверки не подходят", succeeded, len(queries))
	}
	_ = s.other_
}

// Ошибка разбора не выдаёт внутренности, а слишком глубокий запрос отклоняется до резолверов.
func TestErrorsAreSafe(t *testing.T) {
	a := newApp(t)
	res := a.do("", `{ nope }`, nil, nil)
	if len(res.Errors) == 0 || strings.Contains(res.Errors[0].Message, "pgx") {
		t.Errorf("неизвестное поле: %+v", res.Errors)
	}
	u := testenv.NewUser(t)
	tok := testenv.RefreshToken(t, u)
	res = a.do(tok, `mutation { removePost(id: -1) }`, nil, nil)
	if len(res.Errors) != 1 || res.Errors[0].Message != "Пост не найден" {
		t.Errorf("публичная ошибка: %+v", res.Errors)
	}
	res = a.do("", `mutation { removePost(id: 1) }`, nil, nil)
	if len(res.Errors) != 1 || res.Errors[0].Message != "Вы не авторизованы" {
		t.Errorf("гость: %+v", res.Errors)
	}
	_ = context.Background()
}
