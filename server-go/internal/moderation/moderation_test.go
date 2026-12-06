package moderation

import (
	"errors"
	"os"
	"testing"

	"anidale/internal/message"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/seal"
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

func TestReportFlow(t *testing.T) {
	d := testsvc.New(t)
	pool := testenv.DB(t)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	posts := post.NewService(pool, d.Users, d.Access, d.Notify, d.Limiter, d.Files, post.Attachments{}, testenv.Log())
	posts.SetRealtime(d.Hub)
	messages := message.NewService(pool, d.Users, d.Hub, d.Limiter, d.Files, nil, keys, testenv.Log())
	s := New(pool, d.Users, posts, nil, messages, d.Limiter, testenv.Log())

	author, reporter, stranger := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	admin := testenv.Ctx(t, testenv.NewUser(t, testenv.Admin()))
	actx, rctx := testenv.Ctx(t, author), testenv.Ctx(t, reporter)

	p, err := posts.Create(actx, post.CreateInput{Description: "пост"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := posts.AddComment(actx, p.ID, "плохой комментарий", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Проверки входа
	if _, err := s.Report(rctx, "post", c.ID, "spam"); err == nil {
		t.Error("принят неизвестный тип")
	}
	if _, err := s.Report(rctx, TargetComment, c.ID, "нет такой"); err == nil {
		t.Error("принята неизвестная причина")
	}
	if _, err := s.Report(actx, TargetComment, c.ID, "spam"); msg(err) != "Нельзя пожаловаться на себя" {
		t.Errorf("жалоба на себя: %v", err)
	}
	if _, err := s.Report(rctx, TargetComment, 1<<30, "spam"); msg(err) != "Не найдено" {
		t.Errorf("несуществующий объект: %v", err)
	}

	// Две жалобы на комментарий (повтор того же человека не удваивает)
	if _, err := s.Report(rctx, TargetComment, c.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Report(rctx, TargetComment, c.ID, "abuse"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Report(testenv.Ctx(t, stranger), TargetComment, c.ID, "abuse"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Report(rctx, TargetUser, author.ID, "spam"); err != nil {
		t.Fatal(err)
	}

	// Сообщение: жаловаться может только участник диалога, текст виден администратору
	m, err := messages.Send(actx, reporter.ID, ptr("личное оскорбление"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Report(testenv.Ctx(t, stranger), TargetMessage, m.ID, "abuse"); err == nil {
		t.Error("жалоба на чужое сообщение принята")
	}
	if _, err := s.Report(rctx, TargetMessage, m.ID, "abuse"); err != nil {
		t.Fatal(err)
	}

	// Админка
	if _, err := s.Reports(rctx, 20, 0); msg(err) != "Нет доступа" {
		t.Errorf("очередь не администратору: %v", err)
	}
	list, err := s.Reports(admin, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Target{}
	for _, tg := range list {
		got[tg.Type] = tg
	}
	if cm := got[TargetComment]; cm.ID != c.ID || cm.ReportsCount != 2 || cm.AuthorID != author.ID ||
		cm.Excerpt != "плохой комментарий" || len(cm.Reasons) != 1 || cm.Reasons[0].Reason != "abuse" {
		t.Errorf("жалобы на комментарий: %+v", cm)
	}
	if mm := got[TargetMessage]; mm.ID != m.ID || mm.Excerpt != "личное оскорбление" {
		t.Errorf("жалоба на сообщение: %+v", mm)
	}

	// Удаление комментария закрывает жалобы; профиль удалить нельзя
	if _, err := s.Resolve(admin, TargetUser, author.ID, ActionRemove); err == nil {
		t.Error("профиль «удалён»")
	}
	if ok, err := s.Resolve(admin, TargetComment, c.ID, ActionRemove); !ok || err != nil {
		t.Fatalf("удаление: %v", err)
	}
	var left int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM "Comment" WHERE id = $1`, c.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("комментарий не удалён: %d, %v", left, err)
	}
	if ok, err := s.Resolve(admin, TargetUser, author.ID, ActionDismiss); !ok || err != nil {
		t.Fatalf("отклонение: %v", err)
	}
	list, _ = s.Reports(admin, 50, 0)
	for _, tg := range list {
		if (tg.Type == TargetComment && tg.ID == c.ID) || (tg.Type == TargetUser && tg.ID == author.ID) {
			t.Errorf("закрытая жалоба в очереди: %+v", tg)
		}
	}
}

func ptr(s string) *string { return &s }
