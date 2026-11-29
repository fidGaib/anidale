package article

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"anidale/internal/platform/apperr"
	"anidale/internal/post"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

func msg(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Message
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestParseContent(t *testing.T) {
	existing := []StoredImage{{Src: "articles/aa/old", Small: "articles/aa/old-s"}}
	blocks, err := parseContent(`[
		{"type":"h","text":"  Заголовок  "},
		{"type":"p","text":"строка\r\nвторая"},
		{"type":"p","text":"   "},
		{"type":"list","items":["раз","","два"]},
		{"type":"image","file":0,"caption":"новая"},
		{"type":"image","src":"articles/aa/old","caption":"старая"}
	]`, 1, existing)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 5 {
		t.Fatalf("блоков %d, ждали 5 (пустой абзац выброшен): %+v", len(blocks), blocks)
	}
	if blocks[0].Text != "Заголовок" || blocks[1].Text != "строка\nвторая" || len(blocks[2].Items) != 2 ||
		blocks[3].File == nil || *blocks[3].File != 0 || blocks[4].Small != "articles/aa/old-s" {
		t.Errorf("блоки: %+v", blocks)
	}

	bad := map[string]string{
		`не json`:                        "Не удалось прочитать содержимое статьи",
		`[]`:                             "Статья пуста",
		`[{"type":"p","text":"  "}]`:     "Статья пуста",
		`[{"type":"script","text":"x"}]`: "Неизвестный тип блока статьи",
		`[{"type":"image","file":1}]`:    "Картинка не найдена среди загруженных файлов",
		`[{"type":"image","file":-1}]`:   "Картинка не найдена среди загруженных файлов",
		`[{"type":"image","file":0},{"type":"image","file":0}]`:          "Один файл нельзя использовать дважды",
		`[{"type":"image","src":"articles/чужая"}]`:                      "Картинка не найдена в статье",
		`[{"type":"p","text":"` + strings.Repeat("я", maxText+1) + `"}]`: "Абзац слишком длинный",
		`[{"type":"list","items":"не список"}]`:                          "Не удалось прочитать содержимое статьи",
	}
	for raw, want := range bad {
		if _, err := parseContent(raw, 1, existing); msg(err) != want {
			t.Errorf("%.40s…: ждали %q, получили %v", raw, want, err)
		}
	}
}

func TestExcerpt(t *testing.T) {
	blocks := []Block{{Type: "h", Text: "Заголовок"}, {Type: "quote", Text: "цитата"}, {Type: "p", Text: "  первый   абзац\nтекста "}}
	if got := makeExcerpt(blocks); got != "первый абзац текста" {
		t.Errorf("отрывок: %q", got)
	}
	if got := makeExcerpt(blocks[:2]); got != "цитата" {
		t.Errorf("без абзаца — цитата: %q", got)
	}
	long := makeExcerpt([]Block{{Type: "p", Text: strings.Repeat("слово ", 100)}})
	if r := []rune(long); len(r) > maxExcerpt || !strings.HasSuffix(long, "…") {
		t.Errorf("длинный отрывок: %d символов, %q", len(r), long[len(long)-10:])
	}
}

type fixture struct {
	d     testsvc.Deps
	s     *Service
	posts *post.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	images, _ := testsvc.Media(t, d.Files)
	posts := post.NewService(testenv.DB(t), d.Users, d.Access, d.Notify, d.Limiter, d.Files, post.Attachments{Images: images}, testenv.Log())
	posts.SetRealtime(d.Hub)
	return fixture{d: d, posts: posts,
		s: NewService(testenv.DB(t), d.Users, d.Access, posts, d.Limiter, d.Files, images, testenv.Log())}
}

func (f fixture) exists(t *testing.T, stem string) bool {
	t.Helper()
	ok, err := f.d.Files.Exists(context.Background(), stem+".webp")
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestCreateEditFind(t *testing.T) {
	f := newFixture(t)
	author, other := testenv.NewUser(t), testenv.NewUser(t)
	actx := testenv.Ctx(t, author)

	if _, err := f.s.Create(actx, Input{Title: "  ", Content: `[{"type":"p","text":"x"}]`}); msg(err) != "Введите заголовок статьи" {
		t.Errorf("без заголовка: %v", err)
	}
	p, err := f.s.Create(actx, Input{
		Title:   "Обзор сезона",
		Content: `[{"type":"p","text":"Лучшие тайтлы осени"},{"type":"image","file":0,"caption":"кадр"}]`,
		Cover:   testsvc.Image("обложка"),
		Images:  []io.Reader{testsvc.Image("кадр")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Article == nil || p.Article.Title != "Обзор сезона" || p.User.ID != author.ID {
		t.Fatalf("запись со статьёй: %+v", p)
	}
	a, err := f.s.Find(testenv.Guest(t), p.Article.ID)
	if err != nil || a == nil || a.Cover == "" || !strings.Contains(a.Content, `"caption":"кадр"`) {
		t.Fatalf("статья: %+v, %v", a, err)
	}
	frame := storedImages(a.Content)[0]
	if !f.exists(t, a.Cover) || !f.exists(t, frame.Src) {
		t.Fatal("файлы статьи не сохранены")
	}

	// Обычной правкой записи статью не изменить
	if _, err := f.posts.Edit(actx, p.ID, "текст"); msg(err) != "Статью можно править только в редакторе статей" {
		t.Errorf("правка как записи: %v", err)
	}
	if _, err := f.s.Edit(testenv.Ctx(t, other), a.ID, Input{Title: "взлом", Content: `[{"type":"p","text":"x"}]`}); msg(err) != "Нет доступа" {
		t.Errorf("правка чужой: %v", err)
	}
	// Правка: старая картинка выброшена из текста, обложка снята — их файлы удаляются
	edited, err := f.s.Edit(actx, a.ID, Input{Title: "Обзор сезона (обновлено)", Content: `[{"type":"p","text":"Новый текст"}]`, RemoveCover: true})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Article.Title != "Обзор сезона (обновлено)" {
		t.Errorf("заголовок после правки: %+v", edited.Article)
	}
	a2, _ := f.s.Find(testenv.Guest(t), a.ID)
	if a2.Cover != "" || a2.EditedAt == nil {
		t.Errorf("после правки: %+v", a2)
	}
	if f.exists(t, a.Cover) || f.exists(t, frame.Src) {
		t.Error("файлы, убранные из статьи, остались")
	}
	if _, err := f.s.Edit(actx, -1, Input{Title: "x", Content: `[{"type":"p","text":"x"}]`}); msg(err) != "Статья не найдена" {
		t.Errorf("несуществующая: %v", err)
	}
}

func TestCommunityArticle(t *testing.T) {
	f := newFixture(t)
	owner, member := testenv.NewUser(t), testenv.NewUser(t)
	octx, mctx := testenv.Ctx(t, owner), testenv.Ctx(t, member)
	communities := f.d.Communities(t)
	c, err := communities.Create(octx, "Журнал", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := communities.Join(mctx, c.ID); err != nil {
		t.Fatal(err)
	}
	in := Input{CommunityID: &c.ID, Title: "Колонка", Content: `[{"type":"p","text":"текст"}]`}
	if _, err := f.s.Create(mctx, in); err == nil || !strings.Contains(msg(err), "только администратор") {
		t.Errorf("участник опубликовал статью: %v", err)
	}
	p, err := f.s.Create(octx, in)
	if err != nil || p.Community == nil || p.Community.ID != c.ID {
		t.Fatalf("статья сообщества: %+v, %v", p, err)
	}
}
