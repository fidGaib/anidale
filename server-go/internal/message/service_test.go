package message

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/seal"
	"anidale/internal/platform/storage"
	"anidale/internal/realtime"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

type fixture struct {
	s     *Service
	files *storage.Root
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := testsvc.New(t)
	keys, err := seal.New(testenv.MessageKey)
	if err != nil {
		t.Fatal(err)
	}
	files := storage.New(t.TempDir(), testenv.Log())
	hub := realtime.NewHub(d.Redis, testenv.Log())
	return fixture{s: NewService(testenv.DB(t), d.Users, hub, d.Limiter, files, nil, keys, testenv.Log()), files: files}
}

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

func text(v string) *string { return &v }

func send(t *testing.T, s *Service, ctx context.Context, to int, body string) *Message {
	t.Helper()
	m, err := s.Send(ctx, to, text(body), nil, nil)
	if err != nil {
		t.Fatalf("отправка %q: %v", body, err)
	}
	return m
}

func texts(list []Message) []string {
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = m.Text
	}
	return out
}

func TestSendAndList(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)

	cases := []struct {
		name string
		ctx  context.Context
		to   int
		body *string
		want string
	}{
		{"себе", actx, a.ID, text("hi"), "Нельзя написать самому себе"},
		{"пустое", actx, b.ID, text("   "), "Сообщение пустое"},
		{"без текста", actx, b.ID, nil, "Сообщение пустое"},
		{"длинное", actx, b.ID, text(strings.Repeat("я", maxText+1)), "длиннее"},
		{"нет получателя", actx, -1, text("hi"), "Пользователь не найден"},
		{"неподтверждённая почта", testenv.Ctx(t, testenv.NewUser(t, testenv.Unverified())), b.ID, text("hi"), "Подтвердите адрес почты"},
	}
	for _, c := range cases {
		if _, err := f.s.Send(c.ctx, c.to, c.body, nil, nil); !strings.Contains(msg(err), c.want) {
			t.Errorf("%s: ждали %q, получили %v", c.name, c.want, err)
		}
	}

	first := send(t, f.s, actx, b.ID, "  привет  ")
	if first.Text != "привет" || first.SenderID != a.ID || first.RecipientID != b.ID {
		t.Errorf("сообщение: %+v", first)
	}
	send(t, f.s, bctx, a.ID, "и тебе")
	third := send(t, f.s, actx, b.ID, "как дела?")

	// История — от новых к старым, одинаковая у обоих
	for name, ctx := range map[string]context.Context{"a": actx, "b": bctx} {
		list, err := f.s.List(ctx, map[string]int{"a": b.ID, "b": a.ID}[name], nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := texts(list); !slices.Equal(got, []string{"как дела?", "и тебе", "привет"}) {
			t.Errorf("история у %s: %v", name, got)
		}
	}
	// Страница до сообщения
	older, err := f.s.List(actx, b.ID, &third.ID, 1)
	if err != nil || !slices.Equal(texts(older), []string{"и тебе"}) {
		t.Errorf("страница до третьего: %v, %v", texts(older), err)
	}
	// Посторонний диалог не видит
	if list, _ := f.s.List(testenv.Ctx(t, testenv.NewUser(t)), a.ID, nil, 10); len(list) != 0 {
		t.Errorf("посторонний видит: %v", texts(list))
	}
	if _, err := f.s.List(testenv.Guest(t), a.ID, nil, 10); !errors.Is(err, apperr.Unauthorized) {
		t.Errorf("гость: %v", err)
	}

	// Поиск по тексту
	found, err := f.s.Search(actx, b.ID, "дела", nil, 10)
	if err != nil || !slices.Equal(texts(found), []string{"как дела?"}) {
		t.Errorf("поиск: %v, %v", texts(found), err)
	}
	if found, _ := f.s.Search(actx, b.ID, "   ", nil, 10); len(found) != 0 {
		t.Errorf("пустой поиск: %v", texts(found))
	}
}

// Текст лежит в базе зашифрованным и привязан к диалогу.
func TestTextIsSealed(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	m := send(t, f.s, testenv.Ctx(t, a), b.ID, "секретный текст")

	var plain string
	var sealed []byte
	if err := testenv.DB(t).QueryRow(context.Background(),
		`SELECT text, "textSealed" FROM "Message" WHERE id = $1`, m.ID).Scan(&plain, &sealed); err != nil {
		t.Fatal(err)
	}
	if plain != "" || len(sealed) == 0 || strings.Contains(string(sealed), "секретный") {
		t.Errorf("в базе открытый текст: %q, %d байт шифра", plain, len(sealed))
	}
	// Подменённый шифр показывается заглушкой, а не роняет переписку
	if got := f.s.open([]byte("мусор"), "", 1); !strings.Contains(got, "Не удалось расшифровать") {
		t.Errorf("подмена: %q", got)
	}
}

func TestConversationsReadAndSettings(t *testing.T) {
	f := newFixture(t)
	me, x, y := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	ctx := testenv.Ctx(t, me)
	send(t, f.s, testenv.Ctx(t, x), me.ID, "от x")
	send(t, f.s, testenv.Ctx(t, x), me.ID, "ещё от x")
	send(t, f.s, testenv.Ctx(t, y), me.ID, "от y")

	list, err := f.s.Conversations(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("диалоги: %d, %v", len(list), err)
	}
	// Свежие сверху, счётчик непрочитанных
	if list[0].User.ID != y.ID || list[1].User.ID != x.ID || list[1].Unread != 2 || list[1].LastMessage.Text != "ещё от x" {
		t.Errorf("порядок/непрочитанные: %+v / %+v", list[0], list[1])
	}

	if ok, err := f.s.MarkRead(ctx, x.ID); !ok || err != nil {
		t.Fatal(err)
	}
	list, _ = f.s.Conversations(ctx)
	for _, c := range list {
		if c.User.ID == x.ID && c.Unread != 0 {
			t.Errorf("после прочтения: %d", c.Unread)
		}
	}
	if read, err := f.s.PeerRead(testenv.Ctx(t, x), me.ID); err != nil || read == 0 {
		t.Errorf("x не видит, что прочитано: %d, %v", read, err)
	}

	// Закреплённый диалог — первым, даже если старше
	if _, err := f.s.SetSettings(ctx, x.ID, nil, nil, text2bool(true)); err != nil {
		t.Fatal(err)
	}
	list, _ = f.s.Conversations(ctx)
	if list[0].User.ID != x.ID || !list[0].Pinned {
		t.Errorf("закреплённый не первый: %+v", list[0])
	}
	if _, err := f.s.SetSettings(ctx, testenv.NewUser(t).ID, nil, nil, text2bool(true)); msg(err) != "Диалог не найден" {
		t.Errorf("настройки несуществующего диалога: %v", err)
	}
}

func text2bool(v bool) *bool { return &v }

func TestEditDeleteReply(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)
	orig := send(t, f.s, actx, b.ID, "оригинал")

	// Править можно только своё
	if _, err := f.s.Edit(bctx, orig.ID, "чужое"); msg(err) != "Редактировать можно только свои сообщения" {
		t.Errorf("правка чужого: %v", err)
	}
	if _, err := f.s.Edit(actx, orig.ID, "  "); msg(err) != "Сообщение пустое" {
		t.Errorf("правка в пустое: %v", err)
	}
	edited, err := f.s.Edit(actx, orig.ID, "исправлено")
	if err != nil || edited.Text != "исправлено" || edited.EditedAt == nil {
		t.Fatalf("правка: %+v, %v", edited, err)
	}

	// Ответ — с превью оригинала; на сообщение из чужого диалога ответить нельзя
	reply, err := f.s.Send(bctx, a.ID, text("ответ"), nil, &orig.ID)
	if err != nil || reply.ReplyTo == nil || reply.ReplyTo.Text != "исправлено" {
		t.Fatalf("ответ: %+v, %v", reply, err)
	}
	stranger := testenv.NewUser(t)
	if _, err := f.s.Send(testenv.Ctx(t, stranger), a.ID, text("влез"), nil, &orig.ID); !strings.Contains(msg(err), "не найдено") {
		t.Errorf("ответ на чужое: %v", err)
	}

	// Удаление у себя: у собеседника остаётся
	if _, err := f.s.Delete(bctx, orig.ID, true); msg(err) != "Удалить у всех можно только свои сообщения" {
		t.Errorf("удаление чужого у всех: %v", err)
	}
	if ok, err := f.s.Delete(bctx, orig.ID, false); !ok || err != nil {
		t.Fatal(err)
	}
	bl, _ := f.s.List(bctx, a.ID, nil, 10)
	al, _ := f.s.List(actx, b.ID, nil, 10)
	if slices.Contains(texts(bl), "исправлено") || !slices.Contains(texts(al), "исправлено") {
		t.Errorf("после удаления у себя: у b %v, у a %v", texts(bl), texts(al))
	}
	// Тот, кто скрыл оригинал, не видит его в превью ответа
	for _, m := range bl {
		if m.ID == reply.ID && m.ReplyTo != nil {
			t.Error("превью скрытого сообщения видно")
		}
	}

	// Удаление у всех
	if ok, err := f.s.Delete(actx, orig.ID, true); !ok || err != nil {
		t.Fatal(err)
	}
	al, _ = f.s.List(actx, b.ID, nil, 10)
	if slices.Contains(texts(al), "исправлено") {
		t.Error("удалённое у всех осталось")
	}
	if _, err := f.s.Edit(actx, orig.ID, "поздно"); err == nil {
		t.Error("удалённое сообщение правится")
	}
}

func TestReactPinForward(t *testing.T) {
	f := newFixture(t)
	a, b, c := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)
	m := send(t, f.s, actx, b.ID, "оцени")

	if _, err := f.s.React(bctx, m.ID, text("🦄")); msg(err) != "Такая реакция недоступна" {
		t.Errorf("чужая реакция: %v", err)
	}
	got, err := f.s.React(bctx, m.ID, text("🔥"))
	if err != nil || len(got.Reactions) != 1 || got.Reactions[0] != (Reaction{UserID: b.ID, Emoji: "🔥"}) {
		t.Fatalf("реакция: %+v, %v", got, err)
	}
	// Другая реакция заменяет, та же — снимает
	got, _ = f.s.React(bctx, m.ID, text("👍"))
	if len(got.Reactions) != 1 || got.Reactions[0].Emoji != "👍" {
		t.Errorf("замена: %+v", got.Reactions)
	}
	got, _ = f.s.React(bctx, m.ID, text("👍"))
	if len(got.Reactions) != 0 {
		t.Errorf("снятие: %+v", got.Reactions)
	}
	if _, err := f.s.React(testenv.Ctx(t, c), m.ID, text("👍")); err == nil {
		t.Error("посторонний поставил реакцию")
	}

	// Закреп: виден обоим, снимается
	if ok, err := f.s.Pin(bctx, m.ID, true); !ok || err != nil {
		t.Fatal(err)
	}
	if pinned, _ := f.s.Pinned(actx, b.ID); len(pinned) != 1 || pinned[0].ID != m.ID {
		t.Errorf("закреплённые: %v", texts(pinned))
	}
	if _, err := f.s.Pin(actx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	if pinned, _ := f.s.Pinned(bctx, a.ID); len(pinned) != 0 {
		t.Errorf("после снятия: %v", texts(pinned))
	}

	// Пересылка: у копии — автор оригинала; себя и повторы из получателей убираем
	if _, err := f.s.Forward(bctx, m.ID, []int{b.ID}); msg(err) != "Выберите, кому переслать" {
		t.Errorf("пересылка себе: %v", err)
	}
	if _, err := f.s.Forward(bctx, m.ID, []int{-7}); msg(err) != "Пользователь не найден" {
		t.Errorf("пересылка несуществующему: %v", err)
	}
	sent, err := f.s.Forward(bctx, m.ID, []int{c.ID, c.ID, b.ID})
	if err != nil || len(sent) != 1 {
		t.Fatalf("пересылка: %d, %v", len(sent), err)
	}
	if sent[0].RecipientID != c.ID || sent[0].ForwardedFromID == nil || *sent[0].ForwardedFromID != a.ID ||
		sent[0].ForwardedFrom == nil || *sent[0].ForwardedFrom != a.Login || sent[0].Text != "оцени" {
		t.Errorf("копия: %+v", sent[0])
	}
	// Пересылка пересланного сохраняет первоначального автора
	again, err := f.s.Forward(testenv.Ctx(t, c), sent[0].ID, []int{a.ID})
	if err != nil || *again[0].ForwardedFromID != a.ID {
		t.Errorf("вторая пересылка: %+v, %v", again, err)
	}
}

func TestAttachmentsAndPurge(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)
	body := "обычный текстовый файл"
	m, err := f.s.Send(actx, b.ID, nil, []File{{Reader: strings.NewReader(body), Name: "notes.txt", Size: int64(len(body))}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Kind != "file" || m.Attachments[0].Name != "notes.txt" {
		t.Fatalf("вложение: %+v", m.Attachments)
	}
	file := m.Attachments[0].File
	r, err := f.files.Open(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	r.Close()
	if string(data) != body {
		t.Errorf("файл: %q", data)
	}

	// Слишком много файлов сразу
	many := make([]File, maxAttachN+1)
	for i := range many {
		many[i] = File{Reader: strings.NewReader("x"), Name: "x.txt", Size: 1}
	}
	if _, err := f.s.Send(actx, b.ID, nil, many, nil); !strings.Contains(msg(err), "не больше") {
		t.Errorf("лишние файлы: %v", err)
	}

	// Очистка у одного — файл на месте; у обоих — диалог и файл удаляются
	if _, err := f.s.DeleteConversation(actx, b.ID, false); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.List(actx, b.ID, nil, 10); len(list) != 0 {
		t.Errorf("история после очистки: %v", texts(list))
	}
	if list, _ := f.s.List(bctx, a.ID, nil, 10); len(list) != 1 {
		t.Errorf("у собеседника пропало: %v", texts(list))
	}
	if _, err := f.s.DeleteConversation(bctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.files.Exists(context.Background(), file); ok {
		t.Error("файл пережил удаление диалога у обоих")
	}
}

func TestMedia(t *testing.T) {
	f := newFixture(t)
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)
	file := func(name, body string) []File {
		return []File{{Reader: strings.NewReader(body), Name: name, Size: int64(len(body))}}
	}
	send(t, f.s, actx, b.ID, "без вложений")
	first, err := f.s.Send(actx, b.ID, nil, file("a.txt", "первый"), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.s.Send(bctx, a.ID, text("второй файл"), file("b.txt", "второй"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := func(list []Message) []int {
		out := make([]int, 0, len(list))
		for _, m := range list {
			out = append(out, m.ID)
		}
		return out
	}

	// Только сообщения с файлами, новые сверху, у обоих участников
	got, err := f.s.Media(actx, b.ID, "file", nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{second.ID, first.ID}; !slices.Equal(ids(got), want) {
		t.Errorf("файлы: %v, нужно %v", ids(got), want)
	}
	if got, _ := f.s.Media(bctx, a.ID, "file", nil, 10); len(got) != 2 {
		t.Errorf("у собеседника: %v", ids(got))
	}
	// Подгрузка старых и пустые вкладки
	if got, _ := f.s.Media(actx, b.ID, "file", &second.ID, 10); !slices.Equal(ids(got), []int{first.ID}) {
		t.Errorf("до второго: %v", ids(got))
	}
	if got, _ := f.s.Media(actx, b.ID, "image", nil, 10); len(got) != 0 {
		t.Errorf("фото нет, а пришло: %v", ids(got))
	}
	if _, err := f.s.Media(actx, b.ID, "secret", nil, 10); !strings.Contains(msg(err), "Неизвестный") {
		t.Errorf("неизвестный вид: %v", err)
	}

	// Скрытое у себя и очищенная история в панели не видны
	if _, err := f.s.Delete(actx, second.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Media(actx, b.ID, "file", nil, 10); !slices.Equal(ids(got), []int{first.ID}) {
		t.Errorf("после скрытия: %v", ids(got))
	}
	if _, err := f.s.DeleteConversation(actx, b.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Media(actx, b.ID, "file", nil, 10); len(got) != 0 {
		t.Errorf("после очистки: %v", ids(got))
	}
	if got, _ := f.s.Media(bctx, a.ID, "file", nil, 10); len(got) != 2 {
		t.Errorf("у собеседника после моей очистки: %v", ids(got))
	}
}

func TestExport(t *testing.T) {
	f := newFixture(t)
	a, b, c := testenv.NewUser(t), testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)
	send(t, f.s, actx, b.ID, "привет")
	send(t, f.s, bctx, a.ID, "и тебе")
	send(t, f.s, testenv.Ctx(t, c), b.ID, "чужой диалог")

	got, err := f.s.Export(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].PeerID != b.ID {
		t.Fatalf("диалоги a: %+v, нужен один — с b", got)
	}
	m := got[0].Messages
	if len(m) != 2 || m[0].Text != "привет" || !m[0].Mine || m[1].Text != "и тебе" || m[1].Mine {
		t.Fatalf("сообщения расшифрованы и по порядку: %+v", m)
	}
}
