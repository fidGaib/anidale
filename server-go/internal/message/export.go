package message

import (
	"context"
	"time"
)

// ExportMessage — одно сообщение в выгрузке данных пользователя.
type ExportMessage struct {
	ID          int       `json:"id"`
	Date        time.Time `json:"date"`
	Mine        bool      `json:"mine"`
	Text        string    `json:"text,omitempty"`
	Attachments []string  `json:"attachments,omitempty"` // виды вложений: photo, video, audio, file…
	Edited      bool      `json:"edited,omitempty"`
}

// ExportConversation — диалог в выгрузке: собеседник и видимые пользователю сообщения, старые сверху.
type ExportConversation struct {
	ID       int             `json:"id"`
	Peer     string          `json:"peer"`
	PeerID   int             `json:"peerId"`
	Messages []ExportMessage `json:"messages"`
}

// Export — переписка пользователя для выгрузки «мои данные» (152-ФЗ): только его диалоги и только то,
// что он видит сам (без скрытых им и очищенных сообщений). Тексты расшифровываются.
func (s *Service) Export(ctx context.Context, userID int) ([]ExportConversation, error) {
	rows, err := s.db.Query(ctx, `
		SELECT c.id, u.id, u.login,
		       CASE WHEN c."userAId" = $1 THEN c."clearedA" ELSE c."clearedB" END
		FROM "Conversation" c
		JOIN "User" u ON u.id = CASE WHEN c."userAId" = $1 THEN c."userBId" ELSE c."userAId" END
		WHERE c."userAId" = $1 OR c."userBId" = $1
		ORDER BY c.id`, userID)
	if err != nil {
		return nil, err
	}
	type conv struct {
		ExportConversation
		cleared int
	}
	var convs []conv
	for rows.Next() {
		var c conv
		if err := rows.Scan(&c.ID, &c.PeerID, &c.Peer, &c.cleared); err != nil {
			rows.Close()
			return nil, err
		}
		convs = append(convs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]ExportConversation, 0, len(convs))
	for _, c := range convs {
		msgs, err := s.db.Query(ctx, `
			SELECT m.id, m.date, m."senderId" = $2, m.text, m."textSealed", m."editedAt" IS NOT NULL,
			       COALESCE((SELECT array_agg(a.kind ORDER BY a.id) FROM "Attachment" a WHERE a."messageId" = m.id), '{}')
			FROM "Message" m
			WHERE m."conversationId" = $1 AND m.id > $3 AND NOT ($2 = ANY(m."hiddenBy"))
			ORDER BY m.id`, c.ID, userID, c.cleared)
		if err != nil {
			return nil, err
		}
		c.Messages = []ExportMessage{}
		for msgs.Next() {
			var m ExportMessage
			var plain string
			var sealed []byte
			if err := msgs.Scan(&m.ID, &m.Date, &m.Mine, &plain, &sealed, &m.Edited, &m.Attachments); err != nil {
				msgs.Close()
				return nil, err
			}
			m.Text = s.open(sealed, plain, c.ID)
			c.Messages = append(c.Messages, m)
		}
		msgs.Close()
		if err := msgs.Err(); err != nil {
			return nil, err
		}
		if len(c.Messages) > 0 {
			out = append(out, c.ExportConversation)
		}
	}
	return out, nil
}
