package notify

import (
	"testing"

	"anidale/internal/content"
)

func TestPushText(t *testing.T) {
	post := 7
	cases := []struct {
		n    Notification
		want string
	}{
		{Notification{Type: "like"}, "оценил(а) ваш пост"},
		{Notification{Type: "comment", Text: "круто"}, "прокомментировал(а) ваш пост: «круто»"},
		{Notification{Type: "episode", Text: "Сериал, эпизод 3"}, "Вышла новая серия: Сериал, эпизод 3"},
		{Notification{Type: "community_accept", Text: "Клуб"}, "принял(а) вашу заявку в «Клуб»"},
		{Notification{Type: "community_accept", Text: "Клуб", PostID: &post}, "опубликовал(а) вашу запись в «Клуб»"},
		{Notification{Type: "track"}, "добавил(а) к себе ваш трек"},
	}
	for _, c := range cases {
		if got := Text(c.n); got != c.want {
			t.Errorf("%s: %q, ждали %q", c.n.Type, got, c.want)
		}
	}
}

func TestPushMessage(t *testing.T) {
	post := 5
	m := pushMessage(Notification{ID: 9, Type: "comment", Text: "ок", PostID: &post, Actor: content.Owner{ID: 3, Login: "neko"}})
	if m.Title != "neko" || m.Data["postId"] != "5" || m.Data["kind"] != "notification" || m.Tag != "n9" {
		t.Fatalf("push: %+v", m)
	}
	if e := pushMessage(Notification{ID: 1, Type: "episode", Actor: content.Owner{Login: "admin"}}); e.Title != "AniDale" {
		t.Fatalf("серия: заголовок %q", e.Title)
	}
}
