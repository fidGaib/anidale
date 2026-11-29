-- Запросы фото. Фото профиля — снимки из его записей (без записей сообществ, чужим без архива)
-- и отдельный альбом.

-- name: CountProfilePhotos :one
SELECT (
  (SELECT count(*) FROM "PostImage" i JOIN "Post" p ON p.id = i."postId"
   WHERE p.owner = sqlc.arg(owner)::int AND p."communityId" IS NULL
     AND (sqlc.arg(owner)::int = sqlc.arg(viewer)::int OR NOT p.archived))::int
  + (SELECT count(*) FROM "Photo" WHERE "userId" = sqlc.arg(owner)::int AND "communityId" IS NULL))::int AS total;

-- Фото профиля одним запросом: альбом и снимки из записей, свежие сверху.
-- name: ProfilePhotos :many
SELECT * FROM (
  SELECT ph.id, 'ALBUM'::text AS source, NULL::int AS post_id, ph."userId" AS owner_id, ph.high, ph.medium, ph.small,
         ph.vertical, ph.type, ph.date,
         EXISTS (SELECT 1 FROM "SavedPhoto" s WHERE s."photoId" = ph.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
  FROM "Photo" ph
  WHERE ph."userId" = sqlc.arg(owner)::int AND ph."communityId" IS NULL
  UNION ALL
  SELECT i.id, 'POST'::text, i."postId", p.owner, i.high, i.medium, i.small, i.vertical, i.type, i.date,
         EXISTS (SELECT 1 FROM "SavedPhoto" s WHERE s."postImageId" = i.id AND s."userId" = sqlc.arg(viewer)::int)
  FROM "PostImage" i JOIN "Post" p ON p.id = i."postId"
  WHERE p.owner = sqlc.arg(owner)::int AND p."communityId" IS NULL
    AND (sqlc.arg(owner)::int = sqlc.arg(viewer)::int OR NOT p.archived)
) photos
ORDER BY date DESC, id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Сохранённые фото: снимки из архивных записей пропадают и отсюда.
-- name: SavedPhotos :many
SELECT s.date AS saved_at,
       COALESCE(i.id, ph.id)::int AS id,
       (CASE WHEN i.id IS NOT NULL THEN 'POST' ELSE 'ALBUM' END)::text AS source,
       i."postId" AS post_id,
       COALESCE(p.owner, ph."userId")::int AS owner_id,
       COALESCE(i.high, ph.high)::text AS high, COALESCE(i.medium, ph.medium)::text AS medium,
       COALESCE(i.small, ph.small)::text AS small, COALESCE(i.vertical, ph.vertical)::boolean AS vertical,
       COALESCE(i.type, ph.type)::text AS type, COALESCE(i.date, ph.date)::timestamp AS date
FROM "SavedPhoto" s
LEFT JOIN "PostImage" i ON i.id = s."postImageId"
LEFT JOIN "Post" p ON p.id = i."postId"
LEFT JOIN "Photo" ph ON ph.id = s."photoId"
WHERE s."userId" = sqlc.arg(viewer)::int
  AND ((s."postImageId" IS NOT NULL AND i.id IS NOT NULL AND NOT p.archived) OR (s."photoId" IS NOT NULL AND ph.id IS NOT NULL))
ORDER BY s.date DESC, s.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: AlbumPhoto :one
SELECT id, "userId", "communityId", high, medium, small FROM "Photo" WHERE id = $1;

-- name: DeleteAlbumPhoto :exec
DELETE FROM "Photo" WHERE id = $1;

-- name: PostImageOwner :one
SELECT i."postId", p.owner, p.archived FROM "PostImage" i JOIN "Post" p ON p.id = i."postId" WHERE i.id = $1;

-- name: SavePostImage :exec
INSERT INTO "SavedPhoto" ("userId", "postImageId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: UnsavePostImage :exec
DELETE FROM "SavedPhoto" WHERE "userId" = $1 AND "postImageId" = $2;

-- name: SaveAlbumPhoto :exec
INSERT INTO "SavedPhoto" ("userId", "photoId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: UnsaveAlbumPhoto :exec
DELETE FROM "SavedPhoto" WHERE "userId" = $1 AND "photoId" = $2;

-- Фото сообщества: снимки из опубликованных записей стены и альбом сообщества.
-- name: CommunityPhotos :many
SELECT * FROM (
  SELECT ph.id, 'ALBUM'::text AS source, NULL::int AS post_id, ph."userId" AS owner_id, ph.high, ph.medium, ph.small,
         ph.vertical, ph.type, ph.date,
         EXISTS (SELECT 1 FROM "SavedPhoto" s WHERE s."photoId" = ph.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
  FROM "Photo" ph
  WHERE ph."communityId" = sqlc.arg(community)::int
  UNION ALL
  SELECT i.id, 'POST'::text, i."postId", p.owner, i.high, i.medium, i.small, i.vertical, i.type, i.date,
         EXISTS (SELECT 1 FROM "SavedPhoto" s WHERE s."postImageId" = i.id AND s."userId" = sqlc.arg(viewer)::int)
  FROM "PostImage" i JOIN "Post" p ON p.id = i."postId"
  WHERE p."communityId" = sqlc.arg(community)::int AND NOT p.archived AND NOT p.suggested
) photos
ORDER BY date DESC, id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: InsertPhoto :one
INSERT INTO "Photo" ("userId", "communityId", high, medium, small, vertical, type)
VALUES ($1, $2, '', $3, $4, $5, $6) RETURNING id, date;

-- Одинаковые картинки делят файл (имя — хеш содержимого): удаляем, только когда он больше никому не нужен.
-- name: PhotoFileUsed :one
SELECT EXISTS (SELECT 1 FROM "Photo" WHERE medium = $1);
