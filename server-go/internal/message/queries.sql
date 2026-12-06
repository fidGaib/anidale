-- Запросы сообщений. Диалог — пара участников в каноническом порядке: меньший id всегда userA.
-- clearedA/clearedB — до какого сообщения участник очистил историю, readA/readB — до какого дочитал,
-- hiddenBy у сообщения — кто скрыл его у себя.

-- name: ConversationByPair :one
SELECT * FROM "Conversation" WHERE "userAId" = $1 AND "userBId" = $2;

-- name: UpsertConversation :one
INSERT INTO "Conversation" ("userAId", "userBId") VALUES ($1, $2)
ON CONFLICT ("userAId", "userBId") DO UPDATE SET "userAId" = EXCLUDED."userAId"
RETURNING *;

-- name: InsertMessage :one
INSERT INTO "Message" ("conversationId", "senderId", "textSealed", "fwdUserId", "fwdLogin", "replyToId")
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, date;

-- name: InsertAttachment :exec
INSERT INTO "Attachment" ("messageId", kind, name, "nameSealed", size, file, thumb, high, original, "originalSize", width, height)
VALUES ($1, $2, '', $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- После отправки: последнее сообщение, свои сообщения прочитаны автоматически, а диалог возвращается
-- из архива, если он не заглушён (как в Телеграме).
-- name: TouchConversation :exec
UPDATE "Conversation" SET
  "lastMessageId" = sqlc.arg(message_id)::int,
  "lastMessageAt" = sqlc.arg(message_at)::timestamp,
  "readA" = CASE WHEN sqlc.arg(sender_is_a)::boolean THEN sqlc.arg(message_id)::int ELSE "readA" END,
  "readB" = CASE WHEN sqlc.arg(sender_is_a)::boolean THEN "readB" ELSE sqlc.arg(message_id)::int END,
  "archivedA" = CASE WHEN "archivedA" AND NOT "mutedA" THEN false ELSE "archivedA" END,
  "archivedB" = CASE WHEN "archivedB" AND NOT "mutedB" THEN false ELSE "archivedB" END
WHERE id = sqlc.arg(id)::int;

-- name: MessagesByIDs :many
SELECT id, text, "textSealed", date, "senderId", "editedAt", "replyToId", "fwdUserId", "fwdLogin", "conversationId"
FROM "Message" WHERE id = ANY(sqlc.arg(ids)::int[]);

-- name: AttachmentsOf :many
SELECT id, "messageId", kind, name, "nameSealed", size, file, thumb, high, original, "originalSize", width, height FROM "Attachment"
WHERE "messageId" = ANY(sqlc.arg(ids)::int[]) ORDER BY id;

-- name: ReactionsOf :many
SELECT "messageId", "userId", emoji FROM "MessageReaction"
WHERE "messageId" = ANY(sqlc.arg(ids)::int[]) ORDER BY id;

-- Сообщения диалога, видимые пользователю, новые сверху; before — подгрузка старых.
-- name: ListMessageIDs :many
SELECT id FROM "Message"
WHERE "conversationId" = sqlc.arg(conversation)::int AND id > sqlc.arg(cleared)::int
  AND (sqlc.narg(before)::int IS NULL OR id < sqlc.narg(before)::int)
  AND NOT (sqlc.arg(viewer)::int = ANY("hiddenBy"))
ORDER BY id DESC
LIMIT sqlc.arg(take)::int;

-- Тексты для поиска: текст зашифрован, поэтому ищет сервер — расшифровывая видимые сообщения диалога
-- по порядку, новые сверху, пачками по take.
-- name: MessageTexts :many
SELECT id, text, "textSealed" FROM "Message"
WHERE "conversationId" = sqlc.arg(conversation)::int AND id > sqlc.arg(cleared)::int
  AND (sqlc.narg(before)::int IS NULL OR id < sqlc.narg(before)::int)
  AND NOT (sqlc.arg(viewer)::int = ANY("hiddenBy"))
  AND (text <> '' OR "textSealed" IS NOT NULL)
ORDER BY id DESC
LIMIT sqlc.arg(take)::int;

-- Оригиналы для ответов. viewer = 0 — без фильтра (рассылка по сокету).
-- name: ReplyPreviews :many
SELECT m.id, m."senderId", m."conversationId", m.text, m."textSealed",
       COALESCE((SELECT a.kind FROM "Attachment" a WHERE a."messageId" = m.id ORDER BY a.id LIMIT 1), '')::text AS attachment_kind,
       COALESCE((SELECT a.name FROM "Attachment" a WHERE a."messageId" = m.id ORDER BY a.id LIMIT 1), '')::text AS attachment_name,
       (SELECT a."nameSealed" FROM "Attachment" a WHERE a."messageId" = m.id ORDER BY a.id LIMIT 1) AS attachment_name_sealed
FROM "Message" m
WHERE m.id = ANY(sqlc.arg(ids)::int[])
  AND (sqlc.arg(viewer)::int = 0 OR (m.id > sqlc.arg(cleared)::int AND NOT (sqlc.arg(viewer)::int = ANY(m."hiddenBy"))));

-- Список диалогов: собеседник, последнее видимое сообщение и непрочитанные — одним запросом.
-- name: Conversations :many
SELECT c.id, c."userAId", c."userBId", c."lastMessageAt",
       CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."mutedA" ELSE c."mutedB" END::boolean AS muted,
       CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."archivedA" ELSE c."archivedB" END::boolean AS archived,
       CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."topA" ELSE c."topB" END::boolean AS pinned,
       u.id AS peer_id, u.login AS peer_login, u.avatar AS peer_avatar,
       COALESCE((SELECT max(m.id) FROM "Message" m WHERE m."conversationId" = c.id
          AND m.id > CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."clearedA" ELSE c."clearedB" END
          AND NOT (sqlc.arg(me)::int = ANY(m."hiddenBy"))), 0)::int AS last_id,
       (SELECT count(*) FROM "Message" m WHERE m."conversationId" = c.id AND m."senderId" <> sqlc.arg(me)::int
          AND m.id > GREATEST(
            CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."readA" ELSE c."readB" END,
            CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."clearedA" ELSE c."clearedB" END)
          AND NOT (sqlc.arg(me)::int = ANY(m."hiddenBy")))::int AS unread
FROM "Conversation" c
JOIN "User" u ON u.id = CASE WHEN c."userAId" = sqlc.arg(me)::int THEN c."userBId" ELSE c."userAId" END
WHERE (c."userAId" = sqlc.arg(me)::int AND c."lastMessageId" > c."clearedA")
   OR (c."userBId" = sqlc.arg(me)::int AND c."lastMessageId" > c."clearedB")
ORDER BY c."lastMessageAt" DESC
LIMIT 50;

-- name: MessageWithConversation :one
SELECT m.id, m."senderId", m."hiddenBy", m."fwdUserId", m."fwdLogin", m.text,
       c.id AS conversation_id, c."userAId", c."userBId", c."clearedA", c."clearedB", c."pinnedIds"
FROM "Message" m JOIN "Conversation" c ON c.id = m."conversationId"
WHERE m.id = $1;

-- name: SetConversationSettings :exec
UPDATE "Conversation" SET
  "mutedA"    = CASE WHEN sqlc.arg(is_a)::boolean THEN COALESCE(sqlc.narg(muted)::boolean, "mutedA") ELSE "mutedA" END,
  "mutedB"    = CASE WHEN sqlc.arg(is_a)::boolean THEN "mutedB" ELSE COALESCE(sqlc.narg(muted)::boolean, "mutedB") END,
  "archivedA" = CASE WHEN sqlc.arg(is_a)::boolean THEN COALESCE(sqlc.narg(archived)::boolean, "archivedA") ELSE "archivedA" END,
  "archivedB" = CASE WHEN sqlc.arg(is_a)::boolean THEN "archivedB" ELSE COALESCE(sqlc.narg(archived)::boolean, "archivedB") END,
  "topA"      = CASE WHEN sqlc.arg(is_a)::boolean THEN COALESCE(sqlc.narg(pinned)::boolean, "topA") ELSE "topA" END,
  "topB"      = CASE WHEN sqlc.arg(is_a)::boolean THEN "topB" ELSE COALESCE(sqlc.narg(pinned)::boolean, "topB") END
WHERE id = sqlc.arg(id)::int;

-- name: DeleteReaction :exec
DELETE FROM "MessageReaction" WHERE "messageId" = $1 AND "userId" = $2;

-- name: UpsertReaction :exec
INSERT INTO "MessageReaction" ("messageId", "userId", emoji) VALUES ($1, $2, $3)
ON CONFLICT ("messageId", "userId") DO UPDATE SET emoji = EXCLUDED.emoji;

-- name: MarkRead :one
UPDATE "Conversation" SET
  "readA" = CASE WHEN sqlc.arg(is_a)::boolean THEN "lastMessageId" ELSE "readA" END,
  "readB" = CASE WHEN sqlc.arg(is_a)::boolean THEN "readB" ELSE "lastMessageId" END
WHERE id = sqlc.arg(id)::int
RETURNING "lastMessageId";

-- name: EditMessage :exec
UPDATE "Message" SET text = '', "textSealed" = $2, "editedAt" = $3 WHERE id = $1;

-- Старые сообщения и вложения, сохранённые до шифрования (или другим ключом): их дошифровывает SealLegacy.
-- name: LegacyMessages :many
SELECT id, "conversationId", text FROM "Message"
WHERE "textSealed" IS NULL AND text <> '' ORDER BY id LIMIT sqlc.arg(take)::int;

-- name: SealMessageText :exec
UPDATE "Message" SET text = '', "textSealed" = $2 WHERE id = $1 AND text = $3;

-- name: LegacyAttachments :many
SELECT a.id, m."conversationId", a.name FROM "Attachment" a JOIN "Message" m ON m.id = a."messageId"
WHERE a."nameSealed" IS NULL AND a.name <> '' ORDER BY a.id LIMIT sqlc.arg(take)::int;

-- name: SealAttachmentName :exec
UPDATE "Attachment" SET name = '', "nameSealed" = $2 WHERE id = $1 AND name = $3;

-- name: HideMessage :exec
UPDATE "Message" SET "hiddenBy" = array_append("hiddenBy", sqlc.arg(viewer)::int)
WHERE id = sqlc.arg(id)::int AND NOT (sqlc.arg(viewer)::int = ANY("hiddenBy"));

-- name: DeleteMessage :exec
DELETE FROM "Message" WHERE id = $1;

-- name: LastMessage :one
SELECT id, date FROM "Message" WHERE "conversationId" = $1 ORDER BY id DESC LIMIT 1;

-- name: RepairConversation :one
UPDATE "Conversation" SET "lastMessageId" = $2, "lastMessageAt" = $3, "pinnedIds" = array_remove("pinnedIds", sqlc.arg(removed)::int)
WHERE id = $1
RETURNING "clearedA", "clearedB", "lastMessageId";

-- name: ClearHistory :one
UPDATE "Conversation" SET
  "clearedA" = CASE WHEN sqlc.arg(is_a)::boolean THEN "lastMessageId" ELSE "clearedA" END,
  "clearedB" = CASE WHEN sqlc.arg(is_a)::boolean THEN "clearedB" ELSE "lastMessageId" END
WHERE id = sqlc.arg(id)::int
RETURNING "clearedA", "clearedB", "lastMessageId";

-- name: DeleteConversation :exec
DELETE FROM "Conversation" WHERE id = $1;

-- name: ConversationAttachments :many
SELECT a.kind, a.file, a.thumb, a.original FROM "Attachment" a JOIN "Message" m ON m.id = a."messageId"
WHERE m."conversationId" = $1;

-- name: AttachmentFileUsed :one
SELECT EXISTS (SELECT 1 FROM "Attachment" WHERE file = $1);

-- name: SetPinnedIDs :exec
UPDATE "Conversation" SET "pinnedIds" = sqlc.arg(ids)::int[] WHERE id = sqlc.arg(id)::int;

-- Закреплённые, которые пользователь видит: не очищены и не скрыты им.
-- name: VisiblePinned :many
SELECT id FROM "Message"
WHERE id = ANY(sqlc.arg(ids)::int[]) AND "conversationId" = sqlc.arg(conversation)::int AND id > sqlc.arg(cleared)::int
  AND NOT (sqlc.arg(viewer)::int = ANY("hiddenBy"));

-- name: CountUsers :one
SELECT count(*)::int FROM "User" WHERE id = ANY(sqlc.arg(ids)::int[]);

-- name: UserLogin :one
SELECT login FROM "User" WHERE id = $1;

-- Сообщения диалога с вложениями нужных видов (фото, видео, музыка, файлы) для панели диалога, новые сверху.
-- name: MediaMessageIDs :many
SELECT m.id FROM "Message" m
WHERE m."conversationId" = sqlc.arg(conversation)::int AND m.id > sqlc.arg(cleared)::int
  AND (sqlc.narg(before)::int IS NULL OR m.id < sqlc.narg(before)::int)
  AND NOT (sqlc.arg(viewer)::int = ANY(m."hiddenBy"))
  AND EXISTS (SELECT 1 FROM "Attachment" a WHERE a."messageId" = m.id AND a.kind = ANY(sqlc.arg(kinds)::text[]))
ORDER BY m.id DESC
LIMIT sqlc.arg(take)::int;
