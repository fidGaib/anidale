// Package message — личные сообщения: диалоги, история, поиск, ответы, пересылка, реакции,
// закреплённые, правка и удаление (у себя или у обоих), вложения. Новые события уходят по WebSocket.
package message

import (
	"time"

	"anidale/internal/content"
	"anidale/internal/platform/storage"
)

// Message — сообщение (тип Message). recipientId в таблице нет: он вычисляется по паре участников.
type Message struct {
	ID              int           `json:"id"`
	Text            string        `json:"text"`
	Date            time.Time     `json:"date"`
	SenderID        int           `json:"senderId"`
	RecipientID     int           `json:"recipientId"`
	EditedAt        *time.Time    `json:"editedAt"`
	ForwardedFrom   *string       `json:"forwardedFrom"`
	ForwardedFromID *int          `json:"forwardedFromId"`
	ReplyToID       *int          `json:"replyToId"`
	ReplyTo         *ReplyPreview `json:"replyTo"`
	Attachments     []Attachment  `json:"attachments"`
	Reactions       []Reaction    `json:"reactions"`
}

// Attachment — вложение: image (путь medium без расширения), audio или file.
type Attachment struct {
	ID    int    `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Size  int    `json:"size"`
	File  string `json:"file"`
	Thumb string `json:"thumb"`
	// Original — исходная картинка без сжатия (с расширением) или "".
	Original     string `json:"original"`
	OriginalSize int    `json:"originalSize"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	high         string
}

type Reaction struct {
	UserID int    `json:"userId"`
	Emoji  string `json:"emoji"`
}

// ReplyPreview — краткое содержимое сообщения, на которое ответили.
type ReplyPreview struct {
	ID             int     `json:"id"`
	SenderID       int     `json:"senderId"`
	Text           string  `json:"text"`
	AttachmentKind *string `json:"attachmentKind"`
	AttachmentName *string `json:"attachmentName"`
}

// ConversationItem — диалог в списке.
type ConversationItem struct {
	Muted       bool
	Archived    bool
	Pinned      bool
	User        content.Owner
	LastMessage *Message
	Unread      int
}

// Presence — в сети ли собеседник и когда был в последний раз.
type Presence struct {
	Online     bool
	LastSeenAt *time.Time
	// Hidden — человек скрыл, когда бывает в сети (показывается «был недавно»)
	Hidden bool
}

const (
	maxText      = 2000
	maxPage      = 50
	maxForward   = 10
	maxSelection = 30
	maxPinned    = 10
	// Один файл — до 2 ГБ (storage.MaxUserFile); сумму ограничивает только размер запроса (2100 МБ)
	maxAttachment = storage.MaxUserFile
	maxAttachN    = 10
)

// Реакции, которые можно ставить (как в панели клиента).
var allowedReactions = []string{"👍", "❤️", "😂", "😮", "😢", "🔥", "👎", "🎉"}

// pair — участники в каноническом порядке: меньший id всегда userA.
func pair(x, y int) (int, int) {
	if x < y {
		return x, y
	}
	return y, x
}
