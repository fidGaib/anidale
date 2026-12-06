package message

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/content"
	"anidale/internal/message/messagedb"
	"anidale/internal/music"
	"anidale/internal/platform/apperr"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/ratelimit"
	"anidale/internal/platform/seal"
	"anidale/internal/platform/storage"
	"anidale/internal/privacy"
	"anidale/internal/push"
	"anidale/internal/realtime"
	"anidale/internal/user"
	"strconv"
)

type Service struct {
	db      *pgxpool.Pool
	q       *messagedb.Queries
	users   *user.Service
	hub     *realtime.Hub
	limiter *ratelimit.Limiter
	files   *storage.Root
	images  *media.Client
	keys    *seal.Keys
	log     *slog.Logger
	// privacy — кто может писать и видеть «в сети»; nil — без ограничений
	privacy *privacy.Service
	// push — уведомление на телефон получателя; nil — только сокет
	push *push.Service
}

// SetPush подключает push-уведомления о новых сообщениях.
func (s *Service) SetPush(p *push.Service) { s.push = p }

// notifyPush — новое сообщение на телефон получателя, если диалог не приглушён. Текст сообщения
// в push не кладём: переписка хранится зашифрованной и не должна уходить через сервера Google.
func (s *Service) notifyPush(ctx context.Context, from, to int) {
	if !s.push.Enabled() {
		return
	}
	a, b := pair(from, to)
	var login string
	var muted bool
	err := s.db.QueryRow(ctx, `
		SELECT u.login, CASE WHEN c."userAId" = $2 THEN c."mutedA" ELSE c."mutedB" END
		FROM "User" u JOIN "Conversation" c ON c."userAId" = $3 AND c."userBId" = $4
		WHERE u.id = $1`, from, to, a, b).Scan(&login, &muted)
	if err != nil || muted {
		return
	}
	s.push.Send(to, push.Message{
		Title: login,
		Body:  "Новое сообщение",
		Tag:   "m" + strconv.Itoa(from),
		Data:  map[string]string{"kind": "message", "peerId": strconv.Itoa(from), "login": login},
	})
}

// SetPrivacy подключает чёрный список и настройки приватности.
func (s *Service) SetPrivacy(p *privacy.Service) { s.privacy = p }

// NewService — keys шифруют текст сообщений и имена вложений (файлы шифрует storage).
func NewService(pool *pgxpool.Pool, users *user.Service, hub *realtime.Hub, limiter *ratelimit.Limiter, files *storage.Root,
	images *media.Client, keys *seal.Keys, log *slog.Logger) *Service {
	return &Service{db: pool, q: messagedb.New(pool), users: users, hub: hub, limiter: limiter, files: files, images: images,
		keys: keys, log: log}
}

// scope — к чему привязана шифровка: к диалогу (перенести её в чужой диалог нельзя).
func scope(conversationID int) string { return fmt.Sprintf("conversation:%d", conversationID) }

// open — текст из базы: зашифрованный (sealed) или старый открытый. Нерасшифровываемый текст
// (потерян прежний ключ, подмена) показывается заглушкой, а не ломает всю переписку.
func (s *Service) open(sealed []byte, plain string, conversationID int) string {
	if sealed == nil {
		return plain
	}
	text, err := s.keys.Open(sealed, scope(conversationID))
	if err != nil {
		s.log.Error("не удалось расшифровать сообщение", "conversation", conversationID, "err", err)
		return "⚠ Не удалось расшифровать"
	}
	return text
}

// sealText — шифровка текста; пустой текст хранится как NULL (у сообщения только вложения).
func (s *Service) sealText(text string, conversationID int) []byte {
	if text == "" {
		return nil
	}
	return s.keys.Seal(text, scope(conversationID))
}

var errNotFound = apperr.New("Сообщение не найдено")

func runes(s string) int { return utf8.RuneCountInString(s) }

// ---------- Сборка сообщений ----------

// viewer — для кого собираются сообщения: оригиналы ответов, которые он очистил или скрыл, не показываются.
// Нулевой viewer — рассылка по сокету, без фильтра.
type viewer struct{ me, cleared int }

// load — сообщения по id в том же порядке, с вложениями, реакциями и превью ответов.
func (s *Service) load(ctx context.Context, ids []int, userA, userB int, v viewer) ([]Message, error) {
	if len(ids) == 0 {
		return []Message{}, nil
	}
	rows, err := s.q.MessagesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*Message, len(rows))
	var replyIDs []int
	for _, r := range rows {
		recipient := userA
		if r.SenderId == userA {
			recipient = userB
		}
		m := &Message{ID: r.ID, Text: s.open(r.TextSealed, r.Text, r.ConversationId), Date: r.Date, SenderID: r.SenderId, RecipientID: recipient,
			EditedAt: r.EditedAt, ForwardedFromID: r.FwdUserId, ReplyToID: r.ReplyToId,
			Attachments: []Attachment{}, Reactions: []Reaction{}}
		if r.FwdLogin != "" {
			login := r.FwdLogin
			m.ForwardedFrom = &login
		}
		if r.ReplyToId != nil {
			replyIDs = append(replyIDs, *r.ReplyToId)
		}
		byID[r.ID] = m
	}
	attachments, err := s.q.AttachmentsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	convOf := make(map[int]int, len(rows))
	for _, r := range rows {
		convOf[r.ID] = r.ConversationId
	}
	for _, a := range attachments {
		if m := byID[a.MessageId]; m != nil {
			m.Attachments = append(m.Attachments, Attachment{ID: a.ID, Kind: a.Kind,
				Name: s.open(a.NameSealed, a.Name, convOf[a.MessageId]), Size: a.Size,
				File: a.File, Thumb: a.Thumb, high: a.High, Original: a.Original, OriginalSize: a.OriginalSize,
				Width: a.Width, Height: a.Height})
		}
	}
	reactions, err := s.q.ReactionsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range reactions {
		if m := byID[r.MessageId]; m != nil {
			m.Reactions = append(m.Reactions, Reaction{UserID: r.UserId, Emoji: r.Emoji})
		}
	}
	if len(replyIDs) > 0 {
		previews, err := s.q.ReplyPreviews(ctx, messagedb.ReplyPreviewsParams{Ids: replyIDs, Viewer: v.me, Cleared: v.cleared})
		if err != nil {
			return nil, err
		}
		byReply := make(map[int]*ReplyPreview, len(previews))
		for _, p := range previews {
			text := []rune(s.open(p.TextSealed, p.Text, p.ConversationId))
			byReply[p.ID] = &ReplyPreview{ID: p.ID, SenderID: p.SenderId, Text: string(text[:min(len(text), 200)]),
				AttachmentKind: orNil(p.AttachmentKind),
				AttachmentName: orNil(s.open(p.AttachmentNameSealed, p.AttachmentName, p.ConversationId))}
		}
		for _, m := range byID {
			if m.ReplyToID != nil {
				m.ReplyTo = byReply[*m.ReplyToID]
			}
		}
	}
	list := make([]Message, 0, len(ids))
	for _, id := range ids {
		if m := byID[id]; m != nil {
			list = append(list, *m)
		}
	}
	return list, nil
}

func (s *Service) one(ctx context.Context, id, userA, userB int, v viewer) (*Message, error) {
	list, err := s.load(ctx, []int{id}, userA, userB, v)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// visible — сообщение, видимое пользователю: он участник диалога, не очистил и не скрыл его.
func (s *Service) visible(ctx context.Context, me, id int) (messagedb.MessageWithConversationRow, error) {
	row, err := s.q.MessageWithConversation(ctx, id)
	if db.IsNoRows(err) {
		return row, errNotFound
	}
	if err != nil {
		return row, err
	}
	if row.UserAId != me && row.UserBId != me {
		return row, errNotFound
	}
	if row.ID <= clearedFor(row, me) || slices.Contains(row.HiddenBy, me) {
		return row, errNotFound
	}
	return row, nil
}

func clearedFor(row messagedb.MessageWithConversationRow, me int) int {
	if me == row.UserAId {
		return row.ClearedA
	}
	return row.ClearedB
}

// ---------- Отправка ----------

// File — вложение из запроса.
type File struct {
	Reader      io.Reader
	Name        string
	Size        int64
	ContentType string
	// Uncompressed — картинку сохранить и исходным файлом, без сжатия.
	Uncompressed bool
}

type newMessage struct {
	text        string
	attachments []Attachment
	fwdUserID   *int
	fwdLogin    string
	replyToID   *int
}

// persist записывает сообщение, обновляет диалог и рассылает его участникам.
func (s *Service) persist(ctx context.Context, from, to int, data newMessage) (*Message, error) {
	a, b := pair(from, to)
	var id int
	err := db.InTx(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		conv, err := q.UpsertConversation(ctx, messagedb.UpsertConversationParams{UserAId: a, UserBId: b})
		if err != nil {
			return err
		}
		row, err := q.InsertMessage(ctx, messagedb.InsertMessageParams{ConversationId: conv.ID, SenderId: from,
			TextSealed: s.sealText(data.text, conv.ID),
			FwdUserId:  data.fwdUserID, FwdLogin: data.fwdLogin, ReplyToId: data.replyToID})
		if err != nil {
			return err
		}
		id = row.ID
		for _, att := range data.attachments {
			if err := q.InsertAttachment(ctx, messagedb.InsertAttachmentParams{MessageId: id, Kind: att.Kind,
				NameSealed: s.keys.Seal(att.Name, scope(conv.ID)),
				Size:       att.Size, File: att.File, Thumb: att.Thumb, High: att.high,
				Original: att.Original, OriginalSize: att.OriginalSize, Width: att.Width, Height: att.Height}); err != nil {
				return err
			}
		}
		return q.TouchConversation(ctx, messagedb.TouchConversationParams{MessageID: id, MessageAt: row.Date, SenderIsA: from == a, ID: conv.ID})
	})
	if err != nil {
		return nil, err
	}
	m, err := s.one(ctx, id, a, b, viewer{})
	if err != nil {
		return nil, err
	}
	// Получателю и остальным вкладкам отправителя
	s.hub.ToUsers(ctx, "newMessage", map[string]any{"message": m}, to, from)
	s.notifyPush(ctx, from, to)
	return m, nil
}

var unsafeName = regexp.MustCompile("[\x00-\x1f\x7f<>:\"/\\\\|?*]")

// sanitizeName — имя файла для показа: без путей и управляющих символов, ограниченной длины.
func sanitizeName(name string) string {
	clean := strings.TrimSpace(unsafeName.ReplaceAllString(name, ""))
	if runes(clean) > 120 {
		clean = string([]rune(clean)[:120])
	}
	if clean == "" {
		return "file"
	}
	return clean
}

// saveAttachment — картинка уходит в сервис media (webp и превью), аудио проверяется по сигнатуре,
// всё остальное — обычный файл без расширения, который отдаётся только на скачивание.
func (s *Service) saveAttachment(ctx context.Context, f File) (Attachment, error) {
	name := sanitizeName(f.Name)
	if f.Size > maxAttachment {
		return Attachment{}, apperr.New(fmt.Sprintf("Файл «%s» больше 2 ГБ", name))
	}
	if strings.HasPrefix(f.ContentType, "image/") {
		var img media.SavedImage
		var err error
		if f.Uncompressed {
			img, err = s.images.SaveOriginal(ctx, f.Reader, "messages/images/")
		} else {
			img, err = s.images.SaveImage(ctx, f.Reader, "messages/images/", false)
		}
		if err != nil {
			return Attachment{}, err
		}
		att := Attachment{Kind: "image", Name: name, Size: int(f.Size), File: img.Medium, Thumb: img.Small,
			Width: img.Width, Height: img.Height}
		if img.Original != "" {
			att.Original, att.OriginalSize = img.Original, int(img.OriginalSize)
		}
		return att, nil
	}
	tooLarge := fmt.Sprintf("Файл «%s» больше 2 ГБ", name)
	// Сначала первые байты: по ним решаем, аудио это или обычный файл
	head := make([]byte, 16)
	n, _ := io.ReadFull(f.Reader, head)
	head = head[:n]
	body := io.MultiReader(bytes.NewReader(head), f.Reader)
	// Видео: MP4 и WebM по первым байтам не отличить от аудио M4A и WebM, поэтому смотрим ещё и на тип
	// от браузера. Тип только выбирает ветку — сам файл всё равно проверяется по сигнатуре.
	if strings.HasPrefix(f.ContentType, "video/") {
		if _, isVideo := detectVideo(head); isVideo {
			saved, err := s.files.Save(body, "messages/video", maxAttachment, detectVideo, tooLarge, "Не удалось сохранить видео")
			if err != nil {
				return Attachment{}, err
			}
			s.files.PublishAsync(saved.File)
			return Attachment{Kind: "video", Name: name, Size: int(saved.Size), File: saved.File}, nil
		}
	}
	if _, isAudio := music.DetectAudio(head); isAudio {
		saved, err := s.files.Save(body, "messages/audio", maxAttachment, music.DetectAudio, tooLarge, "Не удалось сохранить аудио")
		if err != nil {
			return Attachment{}, err
		}
		s.files.PublishAsync(saved.File)
		return Attachment{Kind: "audio", Name: name, Size: int(saved.Size), File: saved.File}, nil
	}
	anyFile := func([]byte) (storage.Format, bool) { return storage.Format{}, true }
	saved, err := s.files.Save(body, "messages/files", maxAttachment, anyFile, tooLarge, "Не удалось сохранить файл")
	if err != nil {
		return Attachment{}, err
	}
	s.files.PublishAsync(saved.File)
	return Attachment{Kind: "file", Name: name, Size: int(saved.Size), File: saved.File}, nil
}

// detectVideo — видео во вложении: MP4 (кроме чистого аудио M4A) или WebM, по первым байтам.
func detectVideo(head []byte) (storage.Format, bool) {
	f, ok := media.Detect(head)
	if !ok || f.Ext == "ogv" {
		return storage.Format{}, false
	}
	if f.Ext == "mp4" && len(head) >= 12 && string(head[8:12]) == "M4A " {
		return storage.Format{}, false
	}
	return storage.Format{Ext: f.Ext, Type: f.Type}, true
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Send — новое сообщение. Файлы сохраняются до записи в базу; если хоть один не прошёл, остальные удаляются.
func (s *Service) Send(ctx context.Context, to int, text *string, files []File, replyTo *int) (*Message, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "message", ratelimit.Message, sess.ID); err != nil {
		return nil, err
	}
	if sess.ID == to {
		return nil, apperr.New("Нельзя написать самому себе")
	}
	clean := ""
	if text != nil {
		clean = strings.TrimSpace(*text)
	}
	if runes(clean) > maxText {
		return nil, apperr.New(fmt.Sprintf("Сообщение длиннее %d символов", maxText))
	}
	if len(files) > maxAttachN {
		return nil, apperr.New(fmt.Sprintf("Можно прикрепить не больше %d файлов", maxAttachN))
	}
	if clean == "" && len(files) == 0 {
		return nil, apperr.New("Сообщение пустое")
	}
	if err := s.users.AssertExists(ctx, to); err != nil {
		return nil, err
	}
	if err := s.privacy.CheckMessage(ctx, sess.ID, to); err != nil {
		return nil, err
	}
	// Отвечать можно на видимое сообщение именно этого диалога, а не на чужое по подставленному id
	if replyTo != nil {
		a, b := pair(sess.ID, to)
		orig, err := s.visible(ctx, sess.ID, *replyTo)
		if err != nil || orig.UserAId != a || orig.UserBId != b {
			return nil, apperr.New("Сообщение, на которое вы отвечаете, не найдено")
		}
	}
	var saved []Attachment
	for _, f := range files {
		att, err := s.saveAttachment(ctx, f)
		if err != nil {
			s.releaseNew(ctx, saved)
			return nil, err
		}
		saved = append(saved, att)
	}
	m, err := s.persist(ctx, sess.ID, to, newMessage{text: clean, attachments: saved, replyToID: replyTo})
	if err != nil {
		s.releaseNew(ctx, saved)
		return nil, err
	}
	return m, nil
}

// releaseNew удаляет файлы вложений, если сообщение не сохранилось. Одинаковые картинки делят файл
// с уже отправленными, поэтому удаляется только то, на что не ссылается ни одно сообщение.
func (s *Service) releaseNew(ctx context.Context, list []Attachment) {
	for _, a := range list {
		s.releaseFile(context.WithoutCancel(ctx), a.Kind, a.File, a.Thumb, a.Original)
	}
}

// ---------- Чтение ----------

func (s *Service) conversation(ctx context.Context, me, other int) (*messagedb.Conversation, error) {
	a, b := pair(me, other)
	conv, err := s.q.ConversationByPair(ctx, messagedb.ConversationByPairParams{UserAId: a, UserBId: b})
	if db.IsNoRows(err) {
		return nil, nil
	}
	return &conv, err
}

func clearedOf(c *messagedb.Conversation, me int) int {
	if me == c.UserAId {
		return c.ClearedA
	}
	return c.ClearedB
}

// List — сообщения диалога, новые сверху; before — подгрузка старых.
func (s *Service) List(ctx context.Context, other int, before *int, limit int) ([]Message, error) {
	return s.find(ctx, other, before, limit, "")
}

// Search — поиск по тексту среди видимых сообщений диалога.
func (s *Service) Search(ctx context.Context, other int, query string, before *int, limit int) ([]Message, error) {
	needle := strings.TrimSpace(query)
	if runes(needle) > 100 {
		needle = string([]rune(needle)[:100])
	}
	if needle == "" {
		if _, err := s.users.Current(ctx); err != nil {
			return nil, err
		}
		return []Message{}, nil
	}
	return s.find(ctx, other, before, limit, needle)
}

// mediaKinds — какие вложения показывает каждая вкладка панели диалога.
var mediaKinds = map[string][]string{
	"image": {"image"},
	"video": {"video"},
	"audio": {"audio"},
	"file":  {"file"},
}

// Media — сообщения диалога с вложениями вида kind (image, video, audio, file), новые сверху.
// Возвращаются сообщения целиком: клиент берёт из них вложения нужного вида, дату и автора.
func (s *Service) Media(ctx context.Context, other int, kind string, before *int, limit int) ([]Message, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	kinds, ok := mediaKinds[kind]
	if !ok {
		return nil, apperr.New("Неизвестный вид вложений")
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil || conv == nil {
		return []Message{}, err
	}
	cleared := clearedOf(conv, sess.ID)
	ids, err := s.q.MediaMessageIDs(ctx, messagedb.MediaMessageIDsParams{Conversation: conv.ID, Cleared: cleared, Before: before,
		Viewer: sess.ID, Kinds: kinds, Take: min(max(limit, 1), maxPage)})
	if err != nil {
		return nil, err
	}
	return s.load(ctx, ids, conv.UserAId, conv.UserBId, viewer{sess.ID, cleared})
}

func (s *Service) find(ctx context.Context, other int, before *int, limit int, search string) ([]Message, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil || conv == nil {
		return []Message{}, err
	}
	cleared := clearedOf(conv, sess.ID)
	take := min(max(limit, 1), maxPage)
	var ids []int
	if search == "" {
		ids, err = s.q.ListMessageIDs(ctx, messagedb.ListMessageIDsParams{Conversation: conv.ID, Cleared: cleared, Before: before,
			Viewer: sess.ID, Take: take})
	} else {
		ids, err = s.searchIDs(ctx, conv.ID, cleared, sess.ID, before, search, take)
	}
	if err != nil {
		return nil, err
	}
	return s.load(ctx, ids, conv.UserAId, conv.UserBId, viewer{sess.ID, cleared})
}

// Conversations — диалоги: закреплённые сверху, внутри групп свежие выше.
func (s *Service) Conversations(ctx context.Context) ([]ConversationItem, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.Conversations(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	items := make([]ConversationItem, 0, len(rows))
	for _, r := range rows {
		if r.LastID == 0 {
			continue // все сообщения скрыты пользователем
		}
		last, err := s.one(ctx, r.LastID, r.UserAId, r.UserBId, viewer{})
		if err != nil {
			return nil, err
		}
		if last == nil {
			continue
		}
		last.ReplyTo = nil
		items = append(items, ConversationItem{Muted: r.Muted, Archived: r.Archived, Pinned: r.Pinned,
			User: content.Owner{ID: r.PeerID, Login: r.PeerLogin, Avatar: r.PeerAvatar}, LastMessage: last, Unread: r.Unread})
	}
	slices.SortStableFunc(items, func(x, y ConversationItem) int {
		if x.Pinned != y.Pinned {
			if x.Pinned {
				return -1
			}
			return 1
		}
		return y.LastMessage.Date.Compare(x.LastMessage.Date)
	})
	return items, nil
}

// Pinned — закреплённые сообщения диалога, которые пользователь видит, в порядке закрепления.
func (s *Service) Pinned(ctx context.Context, other int) ([]Message, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil || conv == nil || len(conv.PinnedIds) == 0 {
		return []Message{}, err
	}
	cleared := clearedOf(conv, sess.ID)
	visible, err := s.q.VisiblePinned(ctx, messagedb.VisiblePinnedParams{Ids: conv.PinnedIds, Conversation: conv.ID,
		Cleared: cleared, Viewer: sess.ID})
	if err != nil {
		return nil, err
	}
	ordered := make([]int, 0, len(visible))
	for _, id := range conv.PinnedIds {
		if slices.Contains(visible, id) {
			ordered = append(ordered, id)
		}
	}
	return s.load(ctx, ordered, conv.UserAId, conv.UserBId, viewer{sess.ID, cleared})
}

// PeerRead — до какого сообщения дочитал собеседник (галочки «прочитано» у моих сообщений).
func (s *Service) PeerRead(ctx context.Context, other int) (int, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return 0, err
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil || conv == nil {
		return 0, err
	}
	if sess.ID == conv.UserAId {
		return conv.ReadB, nil
	}
	return conv.ReadA, nil
}

// Presence — в сети ли пользователь и когда был в последний раз.
func (s *Service) Presence(ctx context.Context, userID int) (*Presence, error) {
	if _, err := s.users.Current(ctx); err != nil {
		return nil, err
	}
	lastSeen, err := s.users.LastSeen(ctx, userID)
	if err != nil {
		return nil, err
	}
	// Скрытое «в сети» (или чёрный список): не в сети и без времени — клиент пишет «был недавно»
	hidden, err := s.privacy.OnlineHidden(ctx, s.users.OptionalID(ctx), []int{userID})
	if err != nil {
		return nil, err
	}
	if hidden[userID] {
		return &Presence{Hidden: true}, nil
	}
	return &Presence{Online: s.hub.IsOnline(ctx, userID), LastSeenAt: lastSeen}, nil
}

// ---------- Диалог ----------

// MarkRead — дочитал до конца; собеседник видит галочки.
func (s *Service) MarkRead(ctx context.Context, other int) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil || conv == nil {
		return err == nil, err
	}
	upTo, err := s.q.MarkRead(ctx, messagedb.MarkReadParams{IsA: sess.ID == conv.UserAId, ID: conv.ID})
	if err != nil {
		return false, err
	}
	s.hub.ToUsers(ctx, "messagesRead", map[string]int{"reader": sess.ID, "upTo": upTo}, other)
	return true, nil
}

// SetSettings — настройки диалога у себя: без звука, в архиве, закреплён в списке.
func (s *Service) SetSettings(ctx context.Context, other int, muted, archived, pinned *bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil {
		return false, err
	}
	if conv == nil {
		return false, apperr.New("Диалог не найден")
	}
	if err := s.q.SetConversationSettings(ctx, messagedb.SetConversationSettingsParams{IsA: sess.ID == conv.UserAId,
		Muted: muted, Archived: archived, Pinned: pinned, ID: conv.ID}); err != nil {
		return false, err
	}
	// Остальные вкладки пользователя обновят список
	s.hub.ToUsers(ctx, "conversationSettings", map[string]int{"userA": conv.UserAId, "userB": conv.UserBId}, sess.ID)
	return true, nil
}

// DeleteConversation — «у себя» скрывает историю только для вызвавшего; «у всех» стирает переписку
// и файлы у обоих. Когда очистили оба, переписка удаляется окончательно.
func (s *Service) DeleteConversation(ctx context.Context, other int, forEveryone bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	conv, err := s.conversation(ctx, sess.ID, other)
	if err != nil || conv == nil {
		return err == nil, err
	}
	payload := map[string]int{"userA": conv.UserAId, "userB": conv.UserBId}
	if forEveryone {
		if err := s.purge(ctx, conv.ID); err != nil {
			return false, err
		}
		s.hub.ToUsers(ctx, "conversationDeleted", payload, sess.ID, other)
		return true, nil
	}
	state, err := s.q.ClearHistory(ctx, messagedb.ClearHistoryParams{IsA: sess.ID == conv.UserAId, ID: conv.ID})
	if err != nil {
		return false, err
	}
	if state.ClearedA >= state.LastMessageId && state.ClearedB >= state.LastMessageId {
		if err := s.purge(ctx, conv.ID); err != nil {
			return false, err
		}
	}
	// Остальные вкладки вызвавшего тоже убирают диалог; собеседник ничего не замечает
	s.hub.ToUsers(ctx, "conversationDeleted", payload, sess.ID)
	return true, nil
}

// purge удаляет диалог (сообщения и вложения — каскадом) и файлы, которые больше нигде не нужны.
func (s *Service) purge(ctx context.Context, conversationID int) error {
	attachments, err := s.q.ConversationAttachments(ctx, conversationID)
	if err != nil {
		return err
	}
	if err := s.q.DeleteConversation(ctx, conversationID); err != nil {
		return err
	}
	for _, a := range attachments {
		s.releaseFile(ctx, a.Kind, a.File, a.Thumb, a.Original)
	}
	return nil
}

// releaseFile удаляет файл вложения, если на него больше не ссылается ни одно сообщение
// (пересылка не копирует файлы, а делает их общими).
// original — оригинал без сжатия по пути из базы (так надёжнее, чем искать <file>-orig.* в бакете).
func (s *Service) releaseFile(ctx context.Context, kind, file, thumb, original string) {
	if used, err := s.q.AttachmentFileUsed(ctx, file); err != nil || used {
		return
	}
	if kind == "image" {
		s.files.Remove(file, ".webp")
		s.files.Remove(thumb, ".webp")
		if strings.HasPrefix(original, "messages/") {
			s.files.Remove(original, "")
		}
		return
	}
	if strings.HasPrefix(file, "messages/") {
		s.files.Remove(file, "")
	}
}

// ---------- Отдельное сообщение ----------

// Edit — правка текста своего сообщения. Вложения не меняются.
func (s *Service) Edit(ctx context.Context, id int, text string) (*Message, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.visible(ctx, sess.ID, id)
	if err != nil {
		return nil, err
	}
	if row.SenderId != sess.ID {
		return nil, apperr.New("Редактировать можно только свои сообщения")
	}
	clean := strings.TrimSpace(text)
	if runes(clean) > maxText {
		return nil, apperr.New(fmt.Sprintf("Сообщение длиннее %d символов", maxText))
	}
	current, err := s.one(ctx, id, row.UserAId, row.UserBId, viewer{})
	if err != nil || current == nil {
		return nil, errNotFound
	}
	if clean == "" && len(current.Attachments) == 0 {
		return nil, apperr.New("Сообщение пустое")
	}
	now := time.Now().UTC()
	if err := s.q.EditMessage(ctx, messagedb.EditMessageParams{ID: id, TextSealed: s.sealText(clean, row.ConversationID),
		EditedAt: &now}); err != nil {
		return nil, err
	}
	m, err := s.one(ctx, id, row.UserAId, row.UserBId, viewer{})
	if err != nil {
		return nil, err
	}
	s.hub.ToUsers(ctx, "messageUpdated", map[string]any{"message": m}, row.UserAId, row.UserBId)
	return m, nil
}

// Delete — «у всех» стирает своё сообщение у обоих; иначе скрывает у вызвавшего,
// а когда скрыли оба, стирает окончательно.
func (s *Service) Delete(ctx context.Context, id int, forEveryone bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	row, err := s.visible(ctx, sess.ID, id)
	if err != nil {
		return false, err
	}
	payload := map[string]any{"userA": row.UserAId, "userB": row.UserBId, "ids": []int{id}}
	if forEveryone {
		if row.SenderId != sess.ID {
			return false, apperr.New("Удалить у всех можно только свои сообщения")
		}
		if err := s.erase(ctx, row); err != nil {
			return false, err
		}
		s.hub.ToUsers(ctx, "messagesDeleted", payload, row.UserAId, row.UserBId)
		return true, nil
	}
	hidden := row.HiddenBy
	if !slices.Contains(hidden, sess.ID) {
		hidden = append(hidden, sess.ID)
	}
	if slices.Contains(hidden, row.UserAId) && slices.Contains(hidden, row.UserBId) {
		// Скрыли оба: хранить незачем
		if err := s.erase(ctx, row); err != nil {
			return false, err
		}
	} else if err := s.q.HideMessage(ctx, messagedb.HideMessageParams{Viewer: sess.ID, ID: id}); err != nil {
		return false, err
	}
	s.hub.ToUsers(ctx, "messagesDeleted", payload, sess.ID)
	return true, nil
}

// erase стирает сообщение, освобождает файлы и приводит диалог в порядок: снимает закрепление
// и пересчитывает последнее сообщение. Если сообщений не осталось, диалог удаляется.
func (s *Service) erase(ctx context.Context, row messagedb.MessageWithConversationRow) error {
	m, err := s.one(ctx, row.ID, row.UserAId, row.UserBId, viewer{})
	if err != nil {
		return err
	}
	if err := s.q.DeleteMessage(ctx, row.ID); err != nil {
		return err
	}
	if m != nil {
		for _, a := range m.Attachments {
			s.releaseFile(ctx, a.Kind, a.File, a.Thumb, a.Original)
		}
	}
	last, err := s.q.LastMessage(ctx, row.ConversationID)
	if db.IsNoRows(err) {
		return s.q.DeleteConversation(ctx, row.ConversationID)
	}
	if err != nil {
		return err
	}
	state, err := s.q.RepairConversation(ctx, messagedb.RepairConversationParams{ID: row.ConversationID,
		LastMessageId: last.ID, LastMessageAt: last.Date, Removed: row.ID})
	if err != nil {
		return err
	}
	// Если все оставшиеся сообщения уже очищены обоими, диалог больше не нужен
	if state.ClearedA >= state.LastMessageId && state.ClearedB >= state.LastMessageId {
		return s.purge(ctx, row.ConversationID)
	}
	return nil
}

// normalize — уникальные id по возрастанию (порядок переписки), не больше 30.
func normalize(ids []int) ([]int, error) {
	list := slices.Clone(ids)
	slices.Sort(list)
	list = slices.Compact(list)
	if len(list) == 0 {
		return nil, apperr.New("Выберите сообщения")
	}
	if len(list) > maxSelection {
		return nil, apperr.New(fmt.Sprintf("Можно выбрать не больше %d сообщений", maxSelection))
	}
	return list, nil
}

// DeleteMany — для «у всех» сначала проверяем, что все свои: удаляется всё или ничего.
func (s *Service) DeleteMany(ctx context.Context, ids []int, forEveryone bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	list, err := normalize(ids)
	if err != nil {
		return false, err
	}
	for _, id := range list {
		row, err := s.visible(ctx, sess.ID, id)
		if err != nil {
			return false, err
		}
		if forEveryone && row.SenderId != sess.ID {
			return false, apperr.New("Удалить у всех можно только свои сообщения")
		}
	}
	for i, id := range list {
		if _, err := s.Delete(ctx, id, forEveryone); err != nil && i == 0 {
			// Диалог мог стереться целиком на предыдущем сообщении: остальные уже не существуют
			return false, err
		}
	}
	return true, nil
}

// Forward — копия сообщения в диалоги с каждым получателем. Файлы не копируются, а становятся общими.
func (s *Service) Forward(ctx context.Context, id int, to []int) ([]Message, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	return s.forward(ctx, sess.ID, id, to)
}

func (s *Service) forward(ctx context.Context, me, id int, to []int) ([]Message, error) {
	row, err := s.visible(ctx, me, id)
	if err != nil {
		return nil, err
	}
	var recipients []int
	for _, r := range to {
		if r != me && !slices.Contains(recipients, r) {
			recipients = append(recipients, r)
		}
	}
	if len(recipients) == 0 {
		return nil, apperr.New("Выберите, кому переслать")
	}
	if len(recipients) > maxForward {
		return nil, apperr.New(fmt.Sprintf("Можно переслать не больше чем %d получателям сразу", maxForward))
	}
	if n, err := s.q.CountUsers(ctx, recipients); err != nil || n != len(recipients) {
		if err != nil {
			return nil, err
		}
		return nil, apperr.New("Пользователь не найден")
	}
	for _, r := range recipients {
		if err := s.privacy.CheckMessage(ctx, me, r); err != nil {
			return nil, err
		}
	}
	original, err := s.one(ctx, id, row.UserAId, row.UserBId, viewer{})
	if err != nil || original == nil {
		return nil, errNotFound
	}
	// Автор оригинала: при пересылке пересланного сохраняется самый первый автор
	fwdID, fwdLogin := row.FwdUserId, row.FwdLogin
	if fwdID == nil {
		author := row.SenderId
		fwdID = &author
		if login, err := s.q.UserLogin(ctx, author); err == nil {
			fwdLogin = login
		}
	}
	sent := []Message{}
	for _, r := range recipients {
		m, err := s.persist(ctx, me, r, newMessage{text: original.Text, attachments: original.Attachments, fwdUserID: fwdID, fwdLogin: fwdLogin})
		if err != nil {
			return nil, err
		}
		sent = append(sent, *m)
	}
	return sent, nil
}

// ForwardMany — пересылка нескольких сообщений в порядке переписки, каждому получателю.
func (s *Service) ForwardMany(ctx context.Context, ids, to []int) ([]Message, error) {
	sess, err := s.users.RequireVerified(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.limiter.Throttle(ctx, "message", ratelimit.Message, sess.ID); err != nil {
		return nil, err
	}
	list, err := normalize(ids)
	if err != nil {
		return nil, err
	}
	// Доступ ко всем проверяем заранее, чтобы не переслать половину
	for _, id := range list {
		if _, err := s.visible(ctx, sess.ID, id); err != nil {
			return nil, err
		}
	}
	sent := []Message{}
	for _, id := range list {
		part, err := s.forward(ctx, sess.ID, id, to)
		if err != nil {
			return nil, err
		}
		sent = append(sent, part...)
	}
	return sent, nil
}

// React — своя реакция одна: новая заменяет прежнюю, повтор той же снимает её.
func (s *Service) React(ctx context.Context, id int, emoji *string) (*Message, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.visible(ctx, sess.ID, id)
	if err != nil {
		return nil, err
	}
	other := row.UserAId
	if other == sess.ID {
		other = row.UserBId
	}
	if err := s.privacy.CheckContact(ctx, sess.ID, other); err != nil {
		return nil, err
	}
	choice := ""
	if emoji != nil {
		choice = *emoji
	}
	if choice != "" && !slices.Contains(allowedReactions, choice) {
		return nil, apperr.New("Такая реакция недоступна")
	}
	current, err := s.one(ctx, id, row.UserAId, row.UserBId, viewer{})
	if err != nil || current == nil {
		return nil, errNotFound
	}
	mine := ""
	for _, r := range current.Reactions {
		if r.UserID == sess.ID {
			mine = r.Emoji
		}
	}
	if choice == "" || mine == choice {
		if mine != "" {
			if err := s.q.DeleteReaction(ctx, messagedb.DeleteReactionParams{MessageId: id, UserId: sess.ID}); err != nil {
				return nil, err
			}
		}
	} else if err := s.q.UpsertReaction(ctx, messagedb.UpsertReactionParams{MessageId: id, UserId: sess.ID, Emoji: choice}); err != nil {
		return nil, err
	}
	m, err := s.one(ctx, id, row.UserAId, row.UserBId, viewer{sess.ID, clearedFor(row, sess.ID)})
	if err != nil {
		return nil, err
	}
	s.hub.ToUsers(ctx, "messageReactions", map[string]any{"userA": row.UserAId, "userB": row.UserBId, "id": id,
		"reactions": m.Reactions}, row.UserAId, row.UserBId)
	return m, nil
}

// Pin закрепляет или открепляет сообщение (до 10 в диалоге, видно обоим).
func (s *Service) Pin(ctx context.Context, id int, pinned bool) (bool, error) {
	sess, err := s.users.Current(ctx)
	if err != nil {
		return false, err
	}
	row, err := s.visible(ctx, sess.ID, id)
	if err != nil {
		return false, err
	}
	ids := slices.Clone(row.PinnedIds)
	if pinned && !slices.Contains(ids, id) {
		if len(ids) >= maxPinned {
			return false, apperr.New(fmt.Sprintf("Можно закрепить не больше %d сообщений", maxPinned))
		}
		ids = append(ids, id)
	} else if !pinned {
		ids = slices.DeleteFunc(ids, func(x int) bool { return x == id })
	}
	if ids == nil {
		ids = []int{}
	}
	if err := s.q.SetPinnedIDs(ctx, messagedb.SetPinnedIDsParams{Ids: ids, ID: row.ConversationID}); err != nil {
		return false, err
	}
	s.hub.ToUsers(ctx, "messagePinned", map[string]any{"userA": row.UserAId, "userB": row.UserBId, "pinnedIds": ids},
		row.UserAId, row.UserBId)
	return true, nil
}

// Поиск: текст в базе зашифрован, поэтому сервер расшифровывает видимые сообщения диалога пачками,
// от новых к старым, пока не наберёт take совпадений. Просмотр ограничен searchScan сообщениями
// за запрос: дальше клиент подгружает следующую страницу (before) как обычно.
const (
	searchBatch = 500
	searchScan  = 20000
)

func (s *Service) searchIDs(ctx context.Context, conversation, cleared, me int, before *int, needle string, take int) ([]int, error) {
	needle = strings.ToLower(needle)
	var ids []int
	for scanned := 0; scanned < searchScan; scanned += searchBatch {
		rows, err := s.q.MessageTexts(ctx, messagedb.MessageTextsParams{Conversation: conversation, Cleared: cleared,
			Before: before, Viewer: me, Take: searchBatch})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if strings.Contains(strings.ToLower(s.open(r.TextSealed, r.Text, conversation)), needle) {
				if ids = append(ids, r.ID); len(ids) == take {
					return ids, nil
				}
			}
		}
		if len(rows) < searchBatch {
			break
		}
		last := rows[len(rows)-1].ID
		before = &last
	}
	return ids, nil
}

// SealLegacy дошифровывает сообщения и имена вложений, сохранённые до включения шифрования.
// Идёт пачками; строку, изменённую за это время (правка), не трогает — её запишет уже зашифрованной Edit.
func (s *Service) SealLegacy(ctx context.Context) (int, error) {
	total := 0
	for {
		rows, err := s.q.LegacyMessages(ctx, 500)
		if err != nil {
			return total, err
		}
		for _, r := range rows {
			if err := s.q.SealMessageText(ctx, messagedb.SealMessageTextParams{ID: r.ID,
				TextSealed: s.keys.Seal(r.Text, scope(r.ConversationId)), Text: r.Text}); err != nil {
				return total, err
			}
		}
		total += len(rows)
		if len(rows) < 500 {
			break
		}
	}
	for {
		rows, err := s.q.LegacyAttachments(ctx, 500)
		if err != nil {
			return total, err
		}
		for _, r := range rows {
			if err := s.q.SealAttachmentName(ctx, messagedb.SealAttachmentNameParams{ID: r.ID,
				NameSealed: s.keys.Seal(r.Name, scope(r.ConversationId)), Name: r.Name}); err != nil {
				return total, err
			}
		}
		total += len(rows)
		if len(rows) < 500 {
			return total, nil
		}
	}
}
