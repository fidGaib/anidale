-- Запросы видео. Видео личной страницы: без альбомов сообществ и роликов из записей сообществ,
-- ролики из чужих архивных записей скрыты.

-- name: CountProfileVideos :one
SELECT count(*)::int FROM "Video" v LEFT JOIN "Post" p ON p.id = v."postId"
WHERE v."ownerId" = sqlc.arg(owner)::int AND v."communityId" IS NULL
  AND (v."postId" IS NULL OR p."communityId" IS NULL)
  AND (sqlc.arg(owner)::int = sqlc.arg(viewer)::int OR v."postId" IS NULL OR NOT p.archived);

-- name: ProfileVideos :many
SELECT v.id, v.title, v.file, v."fileAv1", v.hls, v.size, v.type, v.date, v."postId", v."ownerId",
       u.login AS owner_login, u.avatar AS owner_avatar,
       EXISTS (SELECT 1 FROM "SavedVideo" s WHERE s."videoId" = v.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
FROM "Video" v JOIN "User" u ON u.id = v."ownerId" LEFT JOIN "Post" p ON p.id = v."postId"
WHERE v."ownerId" = sqlc.arg(owner)::int AND v."communityId" IS NULL
  AND (v."postId" IS NULL OR p."communityId" IS NULL)
  AND (sqlc.arg(owner)::int = sqlc.arg(viewer)::int OR v."postId" IS NULL OR NOT p.archived)
ORDER BY v.date DESC, v.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Видео всех для ленты: ролики из архивных записей скрыты даже от автора — лента публичная.
-- name: AllVideos :many
SELECT v.id, v.title, v.file, v."fileAv1", v.hls, v.size, v.type, v.date, v."postId", v."ownerId",
       u.login AS owner_login, u.avatar AS owner_avatar,
       EXISTS (SELECT 1 FROM "SavedVideo" s WHERE s."videoId" = v.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
FROM "Video" v JOIN "User" u ON u.id = v."ownerId" LEFT JOIN "Post" p ON p.id = v."postId"
WHERE v."communityId" IS NULL AND (v."postId" IS NULL OR (p."communityId" IS NULL AND NOT p.archived))
ORDER BY v.date DESC, v.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Архивная запись автора исчезает и из сохранённого: она была видна только автору.
-- name: SavedVideos :many
SELECT v.id, v.title, v.file, v."fileAv1", v.hls, v.size, v.type, v.date, v."postId", v."ownerId",
       u.login AS owner_login, u.avatar AS owner_avatar, s.date AS saved_at
FROM "SavedVideo" s
JOIN "Video" v ON v.id = s."videoId"
JOIN "User" u ON u.id = v."ownerId"
LEFT JOIN "Post" p ON p.id = v."postId"
WHERE s."userId" = sqlc.arg(viewer)::int AND (v."postId" IS NULL OR NOT p.archived)
ORDER BY s.date DESC, s.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: InsertVideo :one
INSERT INTO "Video" ("ownerId", "communityId", title, file, size, type)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, date;

-- name: VideoByID :one
SELECT v.id, v."ownerId", v."postId", v."communityId", v.file, v."fileAv1", v.hls, COALESCE(p.archived, false)::boolean AS post_archived
FROM "Video" v LEFT JOIN "Post" p ON p.id = v."postId"
WHERE v.id = $1;

-- name: PostContentCount :one
SELECT description,
       (SELECT count(*) FROM "PostImage" WHERE "postId" = p.id)::int AS images,
       (SELECT count(*) FROM "Video" WHERE "postId" = p.id)::int AS videos,
       (SELECT count(*) FROM "Music" WHERE "postId" = p.id)::int AS music
FROM "Post" p WHERE p.id = $1;

-- name: DeleteVideo :exec
DELETE FROM "Video" WHERE id = $1;

-- name: SaveVideo :exec
INSERT INTO "SavedVideo" ("userId", "videoId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: UnsaveVideo :exec
DELETE FROM "SavedVideo" WHERE "userId" = $1 AND "videoId" = $2;

-- Файл видео общий у копий записи: удаляем его только вместе с последней ссылкой.
-- name: VideoFileUsed :one
SELECT EXISTS (SELECT 1 FROM "Video" WHERE file = $1 OR "fileAv1" = $1 OR hls = $1);

-- Видео сообщества: его альбом и ролики из опубликованных записей стены.
-- name: CommunityVideos :many
SELECT v.id, v.title, v.file, v."fileAv1", v.hls, v.size, v.type, v.date, v."postId", v."ownerId",
       u.login AS owner_login, u.avatar AS owner_avatar,
       EXISTS (SELECT 1 FROM "SavedVideo" s WHERE s."videoId" = v.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
FROM "Video" v JOIN "User" u ON u.id = v."ownerId" LEFT JOIN "Post" p ON p.id = v."postId"
WHERE v."communityId" = sqlc.arg(community)::int
   OR (p."communityId" = sqlc.arg(community)::int AND NOT p.archived AND NOT p.suggested)
ORDER BY v.date DESC, v.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Готовое видео с этим файлом: повторная загрузка того же ролика берёт его сжатые файлы и состояние,
-- а не сжимается заново.
-- name: VideoCopyByFile :one
SELECT file, "fileAv1", hls, transcode, size, type FROM "Video" WHERE file = $1 ORDER BY id LIMIT 1;

-- Видео в альбом копией уже лежащего ролика (тот же файл загрузили ещё раз).
-- name: InsertVideoCopy :one
INSERT INTO "Video" ("ownerId", "communityId", title, file, size, type, "fileAv1", hls, transcode)
VALUES (sqlc.arg(owner_id), sqlc.arg(community_id), sqlc.arg(title), sqlc.arg(file), sqlc.arg(size), sqlc.arg(type),
        sqlc.arg(file_av1), sqlc.arg(hls), sqlc.arg(transcode))
RETURNING id, date;
