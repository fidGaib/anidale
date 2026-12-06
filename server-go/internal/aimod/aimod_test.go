package aimod

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"anidale/internal/platform/telegram"
	"anidale/internal/post"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

// fake — нарушение, если в тексте есть «купи»; «ошибка» — сбой сервиса.
type fake struct {
	mu   sync.Mutex
	seen []string
}

func (f *fake) Classify(_ context.Context, text string) (Verdict, error) {
	f.mu.Lock()
	f.seen = append(f.seen, text)
	f.mu.Unlock()
	if strings.Contains(text, "ошибка") {
		return Verdict{}, io.ErrUnexpectedEOF
	}
	if strings.Contains(strings.ToLower(text), "купи") {
		return Verdict{Violation: true, Category: "spam", Reason: "реклама"}, nil
	}
	return Verdict{}, nil
}

func TestWorker(t *testing.T) {
	d := testsvc.New(t)
	pool := testenv.DB(t)
	posts := post.NewService(pool, d.Users, d.Access, d.Notify, d.Limiter, d.Files, post.Attachments{}, testenv.Log())
	posts.SetRealtime(d.Hub)
	ctx := t.Context()
	// Очередь общая для всех тестов базы — начинаем с чистой
	if _, err := pool.Exec(ctx, `DELETE FROM "AiCheck"`); err != nil {
		t.Fatal(err)
	}

	var sent []string
	var mu sync.Mutex
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		sent = append(sent, r.FormValue("text"))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tg.Close()

	author := testenv.NewUser(t)
	actx := testenv.Ctx(t, author)
	spam, err := posts.Create(actx, post.CreateInput{Description: "Купи подписку дёшево"})
	if err != nil {
		t.Fatal(err)
	}
	clean, err := posts.Create(actx, post.CreateInput{Description: "Посмотрел новую серию, отлично"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := posts.AddComment(actx, clean.ID, "купи у меня аккаунт", nil)
	if err != nil {
		t.Fatal(err)
	}
	broken, err := posts.AddComment(actx, clean.ID, "тут ошибка сервиса", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.AddComment(actx, clean.ID, "ок", nil); err != nil {
		t.Fatal(err)
	}

	f := &fake{}
	w := New(pool, f, telegram.NewForTest("t", "1", tg.URL, tg.Client()), "https://anidale.ru", testenv.Log())
	for range maxAttempts {
		if err := w.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}

	var postReports, commentReports int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM "PostReport" WHERE "postId" = $1 AND source = 'ai' AND reason = 'spam' AND note = 'реклама' AND "userId" IS NULL`, spam.ID).Scan(&postReports); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM "Report" WHERE "targetType" = 'comment' AND "targetId" = $1 AND source = 'ai' AND "authorId" = $2`, c.ID, author.ID).Scan(&commentReports); err != nil {
		t.Fatal(err)
	}
	if postReports != 1 || commentReports != 1 {
		t.Errorf("жалобы ИИ: на пост %d, на комментарий %d", postReports, commentReports)
	}
	var clean2 int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM "PostReport" WHERE "postId" = $1`, clean.ID).Scan(&clean2)
	if clean2 != 0 {
		t.Error("жалоба на нормальный пост")
	}
	// «ок» короче порога — не отправлялся; упавшая проверка осталась с исчерпанными попытками
	for _, s := range f.seen {
		if s == "ок" {
			t.Error("короткий текст ушёл на проверку")
		}
	}
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT attempts FROM "AiCheck" WHERE "targetType" = 'comment' AND "targetId" = $1`, broken.ID).Scan(&attempts); err != nil || attempts != maxAttempts {
		t.Errorf("попытки упавшей проверки: %d, %v", attempts, err)
	}
	mu.Lock()
	if len(sent) != 2 || !strings.Contains(sent[0]+sent[1], "Спам — реклама") {
		t.Errorf("Telegram: %q", sent)
	}
	mu.Unlock()

	// Правка текста — снова в очередь; повторной жалобы ИИ, пока старая открыта, нет
	if _, err := pool.Exec(ctx, `UPDATE "Post" SET description = 'Купи ещё' WHERE id = $1`, spam.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM "PostReport" WHERE "postId" = $1 AND source = 'ai'`, spam.ID).Scan(&postReports)
	if postReports != 1 {
		t.Errorf("дубль жалобы ИИ: %d", postReports)
	}
}

func TestParseVerdict(t *testing.T) {
	cases := map[string]Verdict{
		`{"violation": true, "category": "spam", "reason": "реклама"}`:                    {true, "spam", "реклама"},
		"```json\n{\"violation\": true, \"category\": \"ABUSE\", \"reason\": \"x\"}\n```": {true, "abuse", "x"},
		`{"violation": true, "category": "weird", "reason": "?"}`:                         {true, "other", "?"},
		`{"violation": false, "category": "none", "reason": ""}`:                          {},
		`не знаю`: {},
	}
	for in, want := range cases {
		if got := ParseVerdict(in); got != want {
			t.Errorf("%q: %+v, ждали %+v", in, got, want)
		}
	}
}
