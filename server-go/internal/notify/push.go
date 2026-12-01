package notify

import (
	"strconv"

	"anidale/internal/push"
)

// SetPush подключает push-уведомления на телефоны; без него уведомления идут только по сокету.
func (s *Service) SetPush(p *push.Service) { s.push = p }

// Text — текст уведомления без имени автора, как в приложении и на сайте.
func Text(n Notification) string {
	quoted := func(prefix, suffix string) string {
		if n.Text == "" {
			return prefix
		}
		return prefix + suffix
	}
	name := "сообщество"
	if n.Text != "" {
		name = "«" + n.Text + "»"
	}
	switch n.Type {
	case "episode":
		return quoted("Вышла новая серия", ": "+n.Text)
	case "reply":
		return quoted("ответил(а) на ваш комментарий", ": «"+n.Text+"»")
	case "mention":
		return quoted("упомянул(а) вас", ": «"+n.Text+"»")
	case "comment":
		return quoted("прокомментировал(а) ваш пост", ": «"+n.Text+"»")
	case "community_request":
		return "хочет вступить в " + name
	case "community_suggest":
		return "предложил(а) запись в " + name
	case "community_invite":
		return "приглашает вас в сообщество " + name
	case "community_accept":
		if n.PostID != nil {
			return "опубликовал(а) вашу запись в " + name
		}
		return "принял(а) вашу заявку в " + name
	case "repost":
		return "поделился(ась) вашим постом"
	case "track":
		return quoted("добавил(а) к себе ваш трек", " «"+n.Text+"»")
	default:
		return "оценил(а) ваш пост"
	}
}

// pushMessage — уведомление в шторку: кто и что; в data — куда вести по нажатию.
func pushMessage(n Notification) push.Message {
	title := n.Actor.Login
	if n.Type == "episode" || title == "" {
		title = "AniDale"
	}
	data := map[string]string{"kind": "notification", "type": n.Type, "id": strconv.Itoa(n.ID), "actorId": strconv.Itoa(n.Actor.ID)}
	put := func(k string, v *int) {
		if v != nil {
			data[k] = strconv.Itoa(*v)
		}
	}
	put("postId", n.PostID)
	put("communityId", n.CommunityID)
	put("releaseId", n.ReleaseID)
	put("episodeId", n.EpisodeID)
	return push.Message{Title: title, Body: Text(n), Tag: "n" + strconv.Itoa(n.ID), Data: data}
}
