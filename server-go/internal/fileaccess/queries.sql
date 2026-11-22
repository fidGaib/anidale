-- К чему относится файл хранилища. Картинки в базе хранятся без расширения (stem), остальные файлы — с ним.

-- name: PostImageByStem :one
SELECT "postId" FROM "PostImage" WHERE high = $1 OR medium = $1 OR small = $1 LIMIT 1;

-- name: PhotoByStem :one
SELECT "communityId" FROM "Photo" WHERE high = $1 OR medium = $1 OR small = $1 LIMIT 1;

-- name: StoryByStem :one
SELECT "communityId" FROM "Story" WHERE high = $1 OR medium = $1 OR small = $1 LIMIT 1;

-- name: VideoByFile :one
SELECT "postId", "communityId" FROM "Video" WHERE file = $1 OR "fileAv1" = $1 OR hls = $1 LIMIT 1;

-- name: MusicByFile :one
SELECT "postId", "communityId" FROM "Music" WHERE file = $1 LIMIT 1;

-- name: ArticleByImage :one
SELECT "postId" FROM "Article" WHERE cover = $1 OR "coverSmall" = $1 OR content LIKE '%' || $1 || '%' LIMIT 1;

-- Вложение сообщения видят только участники диалога. Пересланный файл общий для нескольких диалогов:
-- достаточно быть участником любого из них.
-- name: MessageFileVisible :one
SELECT EXISTS (
  SELECT 1 FROM "Attachment" a JOIN "Message" m ON m.id = a."messageId" JOIN "Conversation" c ON c.id = m."conversationId"
  WHERE (a.file = ANY(sqlc.arg(names)::text[]) OR a.thumb = ANY(sqlc.arg(names)::text[]) OR a.high = ANY(sqlc.arg(names)::text[]))
    AND (c."userAId" = sqlc.arg(viewer)::int OR c."userBId" = sqlc.arg(viewer)::int)
);
