-- Запросы музыки. Трек профиля — запись Music без сообщества и записи; один файл может быть
-- у нескольких людей (копии), в хранилище он не дублируется.

-- name: UserMusic :many
SELECT m.id, m.title, m.artist, m.file, m.size, m.image, m.date, m.owner, u.login AS owner_login, u.avatar AS owner_avatar
FROM "Music" m JOIN "User" u ON u.id = m.owner
WHERE m.owner = sqlc.arg(owner)::int AND m."communityId" IS NULL AND m."postId" IS NULL
ORDER BY m.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: CommunityMusic :many
SELECT m.id, m.title, m.artist, m.file, m.size, m.image, m.date, m.owner, u.login AS owner_login, u.avatar AS owner_avatar
FROM "Music" m JOIN "User" u ON u.id = m.owner
WHERE m."communityId" = sqlc.arg(community)::int AND m."postId" IS NULL
ORDER BY m.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Вся музыка сайта: один файл показывается один раз — как его самая ранняя запись (оригинал),
-- а порядок — по самой свежей.
-- name: AllMusic :many
WITH page AS (
  SELECT file, max(id) AS latest, min(array_position(sqlc.arg(hits)::int[], id)) AS rank FROM "Music"
  WHERE file <> '' AND "communityId" IS NULL AND "postId" IS NULL
    AND (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[])
         ELSE title ILIKE '%' || sqlc.arg(search)::text || '%' OR artist ILIKE '%' || sqlc.arg(search)::text || '%' END)
  GROUP BY file
  ORDER BY rank, max(id) DESC
  LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int
), originals AS (
  SELECT DISTINCT ON (m.file) m.id, m.title, m.artist, m.file, m.size, m.image, m.date, m.owner
  FROM "Music" m WHERE m.file IN (SELECT file FROM page)
  ORDER BY m.file, m.id
)
SELECT o.id, o.title, o.artist, o.file, o.size, o.image, o.date, o.owner,
       u.login AS owner_login, u.avatar AS owner_avatar
FROM originals o JOIN page ON page.file = o.file JOIN "User" u ON u.id = o.owner
ORDER BY page.rank, page.latest DESC;

-- name: MyMusicFiles :many
SELECT file FROM "Music"
WHERE owner = $1 AND "communityId" IS NULL AND "postId" IS NULL AND file <> ''
LIMIT 5000;

-- name: InsertMusic :one
INSERT INTO "Music" (title, artist, file, size, owner, "communityId", "postId")
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, date;

-- name: MusicByID :one
SELECT id, title, artist, file, size, owner, "communityId", "postId" FROM "Music" WHERE id = $1;

-- name: OwnsTrackFile :one
SELECT EXISTS (SELECT 1 FROM "Music" WHERE owner = $1 AND "communityId" IS NULL AND "postId" IS NULL AND file = $2);

-- name: DeleteMusic :exec
DELETE FROM "Music" WHERE id = $1;

-- name: DeleteMyTrack :execrows
DELETE FROM "Music" WHERE owner = $1 AND "communityId" IS NULL AND "postId" IS NULL AND file = $2;

-- name: MusicFileUsed :one
SELECT EXISTS (SELECT 1 FROM "Music" WHERE file = $1);

-- Свои треки для прикрепления к записи: только из своего профиля.
-- name: OwnTracks :many
SELECT id, title, artist, file, size FROM "Music"
WHERE id = ANY(sqlc.arg(ids)::int[]) AND owner = sqlc.arg(owner)::int AND "communityId" IS NULL AND "postId" IS NULL AND file <> '';

-- Сколько разных треков находит поиск (один файл в нескольких профилях — один трек).
-- name: CountMusic :one
SELECT count(DISTINCT file)::int FROM "Music"
WHERE file <> '' AND "communityId" IS NULL AND "postId" IS NULL
  AND (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[])
       ELSE title ILIKE '%' || sqlc.arg(search)::text || '%' OR artist ILIKE '%' || sqlc.arg(search)::text || '%' END);

-- name: CommunityTrackFiles :many
SELECT file FROM "Music" WHERE "communityId" = $1;

-- name: DeleteCommunityTracks :exec
DELETE FROM "Music" WHERE "communityId" = $1;
