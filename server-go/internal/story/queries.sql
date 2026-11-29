-- Запросы историй. Истории живут сутки; истёкшие удаляются при чтении ленты.

-- name: DeleteExpired :many
DELETE FROM "Story" WHERE "expiresAt" <= sqlc.arg(now)::timestamp RETURNING high, medium, small;

-- Истории людей (не сообществ), старые первыми.
-- name: FeedStories :many
SELECT s.id, s.high, s.medium, s.small, s.text, s.date, s."expiresAt", s."userId",
       u.login AS user_login, u.avatar AS user_avatar,
       (SELECT count(*) FROM "StoryView" v WHERE v."storyId" = s.id)::int AS views_count,
       EXISTS (SELECT 1 FROM "StoryView" v WHERE v."storyId" = s.id AND v."userId" = sqlc.arg(viewer)::int) AS viewed
FROM "Story" s JOIN "User" u ON u.id = s."userId"
WHERE s."expiresAt" > sqlc.arg(now)::timestamp AND s."communityId" IS NULL
ORDER BY s.id;

-- name: CommunityStories :many
SELECT s.id, s.high, s.medium, s.small, s.text, s.date, s."expiresAt", s."userId",
       (SELECT count(*) FROM "StoryView" v WHERE v."storyId" = s.id)::int AS views_count,
       EXISTS (SELECT 1 FROM "StoryView" v WHERE v."storyId" = s.id AND v."userId" = sqlc.arg(viewer)::int) AS viewed
FROM "Story" s
WHERE s."communityId" = sqlc.arg(community)::int AND s."expiresAt" > sqlc.arg(now)::timestamp
ORDER BY s.id;

-- name: StoryRow :one
SELECT "userId", "communityId", "expiresAt", high, medium, small FROM "Story" WHERE id = $1;

-- name: AddView :exec
INSERT INTO "StoryView" ("storyId", "userId") VALUES ($1, $2) ON CONFLICT ("storyId", "userId") DO NOTHING;

-- name: Viewers :many
SELECT u.id, u.login, u.avatar, v.date FROM "StoryView" v JOIN "User" u ON u.id = v."userId"
WHERE v."storyId" = $1
ORDER BY v.id DESC
LIMIT 200;

-- name: DeleteStory :exec
DELETE FROM "Story" WHERE id = $1;

-- name: InsertStory :one
INSERT INTO "Story" ("userId", "communityId", high, medium, small, vertical, type, text, "expiresAt")
VALUES (sqlc.arg(user_id)::int, sqlc.narg(community_id), '', sqlc.arg(medium)::text, sqlc.arg(small)::text,
        sqlc.arg(vertical)::boolean, sqlc.arg(type)::text, sqlc.arg(text)::text, sqlc.arg(expires_at)::timestamp)
RETURNING id, date;

-- Файл истории ещё нужен другой истории: одинаковые картинки — общие файлы.
-- name: StoryFileUsed :one
SELECT EXISTS (SELECT 1 FROM "Story" WHERE high = sqlc.arg(path)::text OR medium = sqlc.arg(path)::text OR small = sqlc.arg(path)::text);
