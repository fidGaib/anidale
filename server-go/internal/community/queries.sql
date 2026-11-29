-- Запросы сообществ. После правки: sqlc generate (код — в communitydb).

-- ---------- Права ----------

-- name: RoleOf :one
SELECT role FROM "CommunityMember" WHERE "communityId" = $1 AND "userId" = $2;

-- name: IsClosed :one
SELECT "isClosed" FROM "Community" WHERE id = $1;

-- name: IsBanned :one
SELECT EXISTS (SELECT 1 FROM "CommunityBan" WHERE "communityId" = $1 AND "userId" = $2);

-- Кого уведомлять о заявках и предложенных записях: администраторы и модераторы, кроме автора действия.
-- name: StaffIDs :many
SELECT "userId" FROM "CommunityMember"
WHERE "communityId" = sqlc.arg(community)::int AND role IN ('admin', 'moderator') AND "userId" <> sqlc.arg(actor)::int
ORDER BY id;

-- name: CommunityName :one
SELECT name FROM "Community" WHERE id = $1;

-- ---------- Карточки ----------
-- У запросов карточек одинаковые колонки: сервис приводит их к одному виду.

-- name: ListCommunities :many
SELECT c.id, c.name, c.description, c.status, c.website, c.avatar, c.cover, c."isClosed", c."createdAt", c."ownerId",
       (SELECT count(*) FROM "CommunityMember" m WHERE m."communityId" = c.id)::int AS members_count,
       COALESCE((SELECT m.role FROM "CommunityMember" m
                 WHERE m."communityId" = c.id AND m."userId" = sqlc.arg(viewer)::int), '')::text AS viewer_role
FROM "Community" c
WHERE (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN c.id = ANY(sqlc.arg(hits)::int[])
       ELSE c.name ILIKE '%' || sqlc.arg(search)::text || '%' END)
  AND (sqlc.arg(filter)::text = 'all' OR EXISTS (
        SELECT 1 FROM "CommunityMember" m WHERE m."communityId" = c.id AND m."userId" = sqlc.arg(viewer)::int
          AND (sqlc.arg(filter)::text = 'mine' OR m.role <> 'member')))
ORDER BY array_position(sqlc.arg(hits)::int[], c.id), members_count DESC, c.id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: CountCommunitiesByName :one
SELECT count(*)::int FROM "Community"
WHERE CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[]) ELSE name ILIKE '%' || sqlc.arg(search)::text || '%' END;

-- Сообщества человека: закрытые видят только он сам и их участники.
-- name: UserCommunities :many
SELECT c.id, c.name, c.description, c.status, c.website, c.avatar, c.cover, c."isClosed", c."createdAt", c."ownerId",
       (SELECT count(*) FROM "CommunityMember" m WHERE m."communityId" = c.id)::int AS members_count,
       COALESCE((SELECT m.role FROM "CommunityMember" m
                 WHERE m."communityId" = c.id AND m."userId" = sqlc.arg(viewer)::int), '')::text AS viewer_role
FROM "Community" c
WHERE EXISTS (SELECT 1 FROM "CommunityMember" m WHERE m."communityId" = c.id AND m."userId" = sqlc.arg(owner)::int)
  AND (sqlc.arg(owner)::int = sqlc.arg(viewer)::int OR NOT c."isClosed" OR EXISTS (
        SELECT 1 FROM "CommunityMember" m WHERE m."communityId" = c.id AND m."userId" = sqlc.arg(viewer)::int))
ORDER BY members_count DESC, c.id
LIMIT sqlc.arg(take)::int;

-- name: CountMemberships :one
SELECT count(*)::int FROM "CommunityMember" WHERE "userId" = $1;

-- name: CommunityByID :one
SELECT c.id, c.name, c.description, c.status, c.website, c.avatar, c.cover, c."isClosed", c."createdAt", c."ownerId",
       (SELECT count(*) FROM "CommunityMember" m WHERE m."communityId" = c.id)::int AS members_count,
       COALESCE((SELECT m.role FROM "CommunityMember" m
                 WHERE m."communityId" = c.id AND m."userId" = sqlc.arg(viewer)::int), '')::text AS viewer_role
FROM "Community" c WHERE c.id = sqlc.arg(id)::int;

-- name: CommunityLinks :many
SELECT id, title, url FROM "CommunityLink" WHERE "communityId" = $1 ORDER BY position, id;

-- name: CommunityContacts :many
SELECT u.id, u.login, u.avatar, c.position FROM "CommunityContact" c JOIN "User" u ON u.id = c."userId"
WHERE c."communityId" = $1 ORDER BY c.sort, c.id;

-- name: HasRequested :one
SELECT EXISTS (SELECT 1 FROM "CommunityRequest" WHERE "communityId" = $1 AND "userId" = $2);

-- name: CountRequests :one
SELECT count(*)::int FROM "CommunityRequest" WHERE "communityId" = $1;

-- name: CountSuggested :one
SELECT count(*)::int FROM "Post" WHERE "communityId" = $1 AND suggested;

-- name: CommunityRow :one
SELECT id, name, "ownerId", "isClosed", avatar, cover FROM "Community" WHERE id = $1;

-- ---------- Участники ----------

-- name: Members :many
SELECT u.id, u.login, u.avatar, m.role, m.date FROM "CommunityMember" m JOIN "User" u ON u.id = m."userId"
WHERE m."communityId" = sqlc.arg(community)::int
ORDER BY m.rank DESC, m.date, m.id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: Member :one
SELECT id, role FROM "CommunityMember" WHERE "communityId" = $1 AND "userId" = $2;

-- name: AddMember :exec
INSERT INTO "CommunityMember" ("communityId", "userId", role, rank) VALUES ($1, $2, $3, $4)
ON CONFLICT ("communityId", "userId") DO NOTHING;

-- name: SetRole :exec
UPDATE "CommunityMember" SET role = $2, rank = $3 WHERE id = $1;

-- name: RemoveMember :exec
DELETE FROM "CommunityMember" WHERE "communityId" = $1 AND "userId" = $2;

-- name: RemoveRequest :exec
DELETE FROM "CommunityRequest" WHERE "communityId" = $1 AND "userId" = $2;

-- name: RemoveContact :exec
DELETE FROM "CommunityContact" WHERE "communityId" = $1 AND "userId" = $2;

-- name: CountMembersAmong :one
SELECT count(*)::int FROM "CommunityMember"
WHERE "communityId" = sqlc.arg(community)::int AND "userId" = ANY(sqlc.arg(ids)::int[]);

-- ---------- Создание и настройки ----------

-- name: InsertCommunity :one
INSERT INTO "Community" (name, description, "isClosed", avatar, "ownerId") VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- Поля, которые не передали (NULL), остаются как были.
-- name: UpdateCommunity :exec
UPDATE "Community" SET
  name = COALESCE(sqlc.narg(name), name),
  description = COALESCE(sqlc.narg(description), description),
  status = COALESCE(sqlc.narg(status), status),
  website = COALESCE(sqlc.narg(website), website),
  "isClosed" = COALESCE(sqlc.narg(is_closed), "isClosed"),
  avatar = COALESCE(sqlc.narg(avatar), avatar),
  cover = COALESCE(sqlc.narg(cover), cover)
WHERE id = sqlc.arg(id)::int;

-- Сообщество открыли: все, кто ждал, становятся участниками.
-- name: AcceptAllRequests :exec
INSERT INTO "CommunityMember" ("communityId", "userId")
SELECT r."communityId", r."userId" FROM "CommunityRequest" r WHERE r."communityId" = $1 ORDER BY r.id
ON CONFLICT ("communityId", "userId") DO NOTHING;

-- name: DeleteRequests :exec
DELETE FROM "CommunityRequest" WHERE "communityId" = $1;

-- name: DeleteLinks :exec
DELETE FROM "CommunityLink" WHERE "communityId" = $1;

-- name: InsertLink :exec
INSERT INTO "CommunityLink" ("communityId", title, url, position) VALUES ($1, $2, $3, $4);

-- name: DeleteContacts :exec
DELETE FROM "CommunityContact" WHERE "communityId" = $1;

-- name: InsertContact :exec
INSERT INTO "CommunityContact" ("communityId", "userId", position, sort) VALUES ($1, $2, $3, $4);

-- ---------- Заявки и чёрный список ----------

-- name: InsertRequest :exec
INSERT INTO "CommunityRequest" ("communityId", "userId") VALUES ($1, $2)
ON CONFLICT ("communityId", "userId") DO NOTHING;

-- name: TakeRequest :one
DELETE FROM "CommunityRequest" WHERE "communityId" = $1 AND "userId" = $2 RETURNING id;

-- name: Requests :many
SELECT u.id, u.login, u.avatar, r.date FROM "CommunityRequest" r JOIN "User" u ON u.id = r."userId"
WHERE r."communityId" = sqlc.arg(community)::int
ORDER BY r.id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: UpsertBan :exec
INSERT INTO "CommunityBan" ("communityId", "userId", reason) VALUES ($1, $2, $3)
ON CONFLICT ("communityId", "userId") DO UPDATE SET reason = EXCLUDED.reason;

-- name: DeleteBan :exec
DELETE FROM "CommunityBan" WHERE "communityId" = $1 AND "userId" = $2;

-- name: Bans :many
SELECT u.id, u.login, u.avatar, b.reason, b.date FROM "CommunityBan" b JOIN "User" u ON u.id = b."userId"
WHERE b."communityId" = sqlc.arg(community)::int
ORDER BY b.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- ---------- Удаление ----------

-- name: CommunityPostIDs :many
SELECT id FROM "Post" WHERE "communityId" = $1 ORDER BY id;

-- name: CommunityPhotoFiles :many
SELECT medium, small FROM "Photo" WHERE "communityId" = $1;

-- name: CommunityVideoFiles :many
SELECT file, "fileAv1", hls FROM "Video" WHERE "communityId" = $1;

-- name: CommunityStoryFiles :many
SELECT high, medium, small FROM "Story" WHERE "communityId" = $1;

-- name: DeleteCommunity :exec
DELETE FROM "Community" WHERE id = $1;

-- ---------- Обсуждения ----------

-- name: Topics :many
SELECT t.id, t.title, t.pinned, t.closed, t.date, t."lastMessageAt", t."communityId",
       u.id AS author_id, u.login AS author_login, u.avatar AS author_avatar,
       (SELECT count(*) FROM "DiscussionMessage" m WHERE m."topicId" = t.id)::int AS messages_count,
       COALESCE((SELECT m.text FROM "DiscussionMessage" m WHERE m."topicId" = t.id ORDER BY m.id DESC LIMIT 1), '')::text AS last_text
FROM "DiscussionTopic" t JOIN "User" u ON u.id = t."authorId"
WHERE t."communityId" = sqlc.arg(community)::int
ORDER BY t.pinned DESC, t."lastMessageAt" DESC, t.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: Topic :one
SELECT t.id, t.title, t.pinned, t.closed, t.date, t."lastMessageAt", t."communityId",
       u.id AS author_id, u.login AS author_login, u.avatar AS author_avatar,
       (SELECT count(*) FROM "DiscussionMessage" m WHERE m."topicId" = t.id)::int AS messages_count,
       COALESCE((SELECT m.text FROM "DiscussionMessage" m WHERE m."topicId" = t.id ORDER BY m.id DESC LIMIT 1), '')::text AS last_text
FROM "DiscussionTopic" t JOIN "User" u ON u.id = t."authorId"
WHERE t.id = $1;

-- name: TopicRow :one
SELECT id, "communityId", "authorId", closed FROM "DiscussionTopic" WHERE id = $1;

-- name: InsertTopic :one
INSERT INTO "DiscussionTopic" (title, "communityId", "authorId") VALUES ($1, $2, $3) RETURNING id;

-- name: InsertDiscussionMessage :one
INSERT INTO "DiscussionMessage" ("topicId", "authorId", text) VALUES ($1, $2, $3) RETURNING id, date;

-- name: TouchTopic :exec
UPDATE "DiscussionTopic" SET "lastMessageAt" = $2 WHERE id = $1;

-- name: DiscussionMessages :many
SELECT m.id, m.text, m.date, m."topicId", u.id AS author_id, u.login AS author_login, u.avatar AS author_avatar
FROM "DiscussionMessage" m JOIN "User" u ON u.id = m."authorId"
WHERE m."topicId" = sqlc.arg(topic)::int
ORDER BY m.id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: DiscussionMessageRow :one
SELECT m."authorId", t."communityId" FROM "DiscussionMessage" m JOIN "DiscussionTopic" t ON t.id = m."topicId"
WHERE m.id = $1;

-- name: DeleteDiscussionMessage :exec
DELETE FROM "DiscussionMessage" WHERE id = $1;

-- name: DeleteTopic :exec
DELETE FROM "DiscussionTopic" WHERE id = $1;

-- name: SetTopicFlags :exec
UPDATE "DiscussionTopic" SET pinned = COALESCE(sqlc.narg(pinned), pinned), closed = COALESCE(sqlc.narg(closed), closed)
WHERE id = sqlc.arg(id)::int;

-- Картинка ещё нужна: одинаковые картинки — общие файлы (имя — хеш содержимого).
-- Сообщество удаляет свои аватар и обложку, а при удалении — истории и фото альбома.
-- name: ImageUsed :one
SELECT EXISTS (
    SELECT 1 FROM "Community" WHERE avatar = sqlc.arg(path)::text OR cover = sqlc.arg(path)::text
    UNION ALL
    SELECT 1 FROM "Story" WHERE high = sqlc.arg(path)::text OR medium = sqlc.arg(path)::text OR small = sqlc.arg(path)::text
    UNION ALL
    SELECT 1 FROM "Photo" WHERE medium = sqlc.arg(path)::text OR small = sqlc.arg(path)::text
);
