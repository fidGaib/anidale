package community

import (
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"anidale/internal/community/communitydb"
	"anidale/internal/content"
	"anidale/internal/platform/apperr"
)

// Community — сообщество глазами просматривающего (тип Community).
type Community struct {
	ID             int
	Name           string
	Description    string
	Status         string
	Website        string
	Avatar         string
	Cover          string
	CreatedAt      time.Time
	OwnerID        int
	MembersCount   int
	IsClosed       bool
	CanView        bool
	HasRequested   bool
	IsBanned       bool
	RequestsCount  int
	SuggestedCount int
	Links          []Link
	Contacts       []Contact
	IsMember       bool
	// Role — роль просматривающего; "none" — не участник.
	Role           string
	IsAdmin        bool
	CanPublish     bool
	CanModerate    bool
	CanManagePosts bool
	IsOwner        bool
}

type Link struct {
	ID    int
	Title string
	URL   string
}

type Contact struct {
	User     content.Owner
	Position string
}

// Member — участник или заявка (у заявки роль member).
type Member struct {
	User    content.Owner
	Role    string
	IsOwner bool
	Date    time.Time
}

type Ban struct {
	User   content.Owner
	Reason string
	Date   time.Time
}

// UserCommunities — сообщества человека: сколько всего и первые из них.
type UserCommunities struct {
	Total int
	Items []Community
}

type LinkInput struct {
	Title string
	URL   string
}

type ContactInput struct {
	UserID   int
	Position *string
}

// UpdateInput — изменения настроек; nil — поле не трогать.
type UpdateInput struct {
	Name, Description, Status, Website *string
	IsClosed                           *bool
	Avatar, Cover                      io.Reader
	RemoveCover                        bool
}

const (
	maxName        = 60
	maxDescription = 2000
	maxStatus      = 140
	maxWebsite     = 200
	maxLinks       = 10
	maxLinkTitle   = 60
	maxBanReason   = 200
	maxContacts    = 10
	maxPosition    = 60
	maxPage        = 100
)

// Roles — роли от младшей к старшей; номер в списке — старшинство (rank).
var Roles = []string{RoleMember, RoleModerator, RoleEditor, RoleAdmin}

func roleRank(role string) int {
	for i, r := range Roles {
		if r == role {
			return i
		}
	}
	return 0
}

// card — общий вид строки карточки: все запросы карточек возвращают одинаковые колонки.
type card = communitydb.CommunityByIDRow

func view(row card, viewer int) Community {
	role := row.ViewerRole
	member := role != ""
	c := Community{
		ID: row.ID, Name: row.Name, Description: row.Description, Status: row.Status, Website: row.Website,
		Avatar: row.Avatar, Cover: row.Cover, CreatedAt: row.CreatedAt, OwnerID: row.OwnerId, IsClosed: row.IsClosed,
		MembersCount: row.MembersCount, IsMember: member, Role: role,
		IsAdmin:        role == RoleAdmin,
		CanPublish:     role == RoleAdmin || role == RoleEditor,
		CanModerate:    role == RoleAdmin || role == RoleModerator,
		CanManagePosts: role == RoleAdmin || role == RoleEditor || role == RoleModerator,
		IsOwner:        viewer != 0 && row.OwnerId == viewer,
		CanView:        !row.IsClosed || member,
		Links:          []Link{},
		Contacts:       []Contact{},
	}
	if !member {
		c.Role = "none"
	}
	return c
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// cut обрезает строку до n символов.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// oneLine — пробелы и переносы схлопываются в один пробел.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func cleanName(value string) (string, error) {
	name := oneLine(value)
	if name == "" {
		return "", apperr.New("Введите название сообщества")
	}
	if runes(name) > maxName {
		return "", apperr.Newf("Название длиннее %d символов", maxName)
	}
	return name, nil
}

func cleanDescription(value string) (string, error) {
	text := strings.TrimSpace(value)
	if runes(text) > maxDescription {
		return "", apperr.Newf("Описание длиннее %d символов", maxDescription)
	}
	return text, nil
}

var (
	httpScheme = regexp.MustCompile(`(?i)^https?://`)
	anyScheme  = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`)
)

// cleanWebsite — только http(s); адрес без схемы дополняется https://. "host:8080" схемой не считается.
func cleanWebsite(value string) (string, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return "", nil
	}
	isHTTP := httpScheme.MatchString(text)
	if loc := anyScheme.FindStringIndex(text); loc != nil && !isHTTP {
		rest := text[loc[1]:]
		if rest == "" || rest[0] < '0' || rest[0] > '9' {
			return "", apperr.New("Сайт должен начинаться с http:// или https://")
		}
	}
	if !isHTTP {
		text = "https://" + text
	}
	return cut(text, maxWebsite), nil
}

func cleanLinks(links []LinkInput) ([]LinkInput, error) {
	if len(links) > maxLinks {
		return nil, apperr.Newf("Ссылок не больше %d", maxLinks)
	}
	out := make([]LinkInput, 0, len(links))
	for _, l := range links {
		url, err := cleanWebsite(l.URL)
		if err != nil {
			return nil, err
		}
		if url == "" {
			continue
		}
		title := cut(oneLine(l.Title), maxLinkTitle)
		if title == "" {
			title = url
		}
		out = append(out, LinkInput{Title: title, URL: url})
	}
	return out, nil
}
