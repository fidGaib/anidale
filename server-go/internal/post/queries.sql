-- Запросы записей. После правки: sqlc generate (код — в postdb).
-- Страница постов собирается так: сначала id в нужном порядке, потом данные одним запросом на вид данных.

-- ---------- Списки id ----------

-- Общая лента: без архива, предложенных и записей закрытых сообществ. search — по тексту без учёта регистра.
-- name: FeedIDs :many
SELECT p.id FROM "Post" p LEFT JOIN "Community" c ON c.id = p."communityId"
WHERE NOT p.archived AND NOT p.suggested AND (p."communityId" IS NULL OR NOT c."isClosed")
  AND (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN p.id = ANY(sqlc.arg(hits)::int[])
       ELSE lower(p.description) LIKE lower('%' || sqlc.arg(search)::text || '%') END)
ORDER BY array_position(sqlc.arg(hits)::int[], p.id), p.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Стена человека: его записи без записей от имени сообществ, закреплённая первой.
-- name: WallIDs :many
SELECT p.id FROM "Post" p
WHERE p.owner = sqlc.arg(owner)::int AND p."communityId" IS NULL AND NOT p.suggested
  AND p.archived = sqlc.arg(archived)::boolean
  AND (NOT sqlc.arg(own_only)::boolean OR p."repostOfId" IS NULL)
  AND (sqlc.arg(search)::text = '' OR lower(p.description) LIKE lower('%' || sqlc.arg(search)::text || '%'))
ORDER BY p.pinned DESC, p.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Закладки: чужие архивные и недоступные записи не показываются.
-- name: BookmarkIDs :many
SELECT p.id FROM "Bookmark" b
JOIN "Post" p ON p.id = b."postId"
LEFT JOIN "Community" c ON c.id = p."communityId"
WHERE b."userId" = sqlc.arg(viewer)::int
  AND (NOT p.archived OR p.owner = sqlc.arg(viewer)::int)
  AND NOT p.suggested
  AND (p."communityId" IS NULL OR NOT c."isClosed" OR EXISTS (
        SELECT 1 FROM "CommunityMember" m WHERE m."communityId" = p."communityId" AND m."userId" = sqlc.arg(viewer)::int))
ORDER BY p.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- ---------- Данные страницы ----------

-- name: PostsByIDs :many
SELECT p.id, p.description, p.date, p.owner, p."editedAt", p.pinned, p.archived, p.views, p."repostOfId",
       p."repostDeleted", p."communityId", p.suggested, p."imageLayout",
       u.login AS owner_login, u.avatar AS owner_avatar,
       c.name AS community_name, c.avatar AS community_avatar,
       a.id AS article_id, a.title AS article_title, a.cover AS article_cover, a.excerpt AS article_excerpt
FROM "Post" p
JOIN "User" u ON u.id = p.owner
LEFT JOIN "Community" c ON c.id = p."communityId"
LEFT JOIN "Article" a ON a."postId" = p.id
WHERE p.id = ANY(sqlc.arg(ids)::int[]);

-- name: PostImages :many
SELECT i.id, i.high, i.medium, i.small, i.type, i.vertical, i.date, i."postId",
       i.original, i."originalSize", i.width, i.height,
       EXISTS (SELECT 1 FROM "SavedPhoto" s WHERE s."postImageId" = i.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
FROM "PostImage" i
WHERE i."postId" = ANY(sqlc.arg(ids)::int[])
ORDER BY i.id;

-- name: PostVideos :many
SELECT v.id, v.title, v.file, v."fileAv1", v.hls, v.size, v.type, v.date, v."postId", v."ownerId",
       u.login AS owner_login, u.avatar AS owner_avatar,
       EXISTS (SELECT 1 FROM "SavedVideo" s WHERE s."videoId" = v.id AND s."userId" = sqlc.arg(viewer)::int) AS saved
FROM "Video" v JOIN "User" u ON u.id = v."ownerId"
WHERE v."postId" = ANY(sqlc.arg(ids)::int[])
ORDER BY v.id;

-- name: PostMusic :many
SELECT m.id, m.title, m.artist, m.file, m.size, m.image, m.date, m."postId", m.owner,
       u.login AS owner_login, u.avatar AS owner_avatar
FROM "Music" m JOIN "User" u ON u.id = m.owner
WHERE m."postId" = ANY(sqlc.arg(ids)::int[])
ORDER BY m.id;

-- Каждый счётчик — поиск по индексу, без GROUP BY по всей таблице лайков.
-- name: PostCounts :many
SELECT p.id::int AS id,
  (SELECT count(*) FROM "Like" l WHERE l."postId" = p.id)::int AS likes,
  (SELECT count(*) FROM "Comment" c WHERE c."postId" = p.id AND NOT c.deleted)::int AS comments,
  (SELECT count(*) FROM "Post" r WHERE r."repostOfId" = p.id)::int AS reposts
FROM unnest(sqlc.arg(ids)::int[]) AS p(id);

-- name: ViewerFlags :many
SELECT p.id::int AS id,
  EXISTS (SELECT 1 FROM "Like" l WHERE l."postId" = p.id AND l."userId" = sqlc.arg(viewer)::int) AS liked,
  EXISTS (SELECT 1 FROM "Bookmark" b WHERE b."postId" = p.id AND b."userId" = sqlc.arg(viewer)::int) AS bookmarked
FROM unnest(sqlc.arg(ids)::int[]) AS p(id);

-- ---------- Доступ ----------

-- Всё, что нужно для решения «видна ли запись»: архив, предложка, закрытое сообщество, роль зрителя.
-- name: PostAccess :one
SELECT p.owner, p.archived, p.suggested, p."communityId", p."repostOfId", p."repostDeleted",
       COALESCE(c."isClosed", false)::boolean AS community_closed,
       COALESCE((SELECT m.role FROM "CommunityMember" m
                 WHERE m."communityId" = p."communityId" AND m."userId" = sqlc.arg(viewer)::int), '')::text AS viewer_role,
       EXISTS (SELECT 1 FROM "Article" a WHERE a."postId" = p.id) AS is_article,
       (SELECT count(*) FROM "PostImage" i WHERE i."postId" = p.id)::int AS images,
       (SELECT count(*) FROM "Video" v WHERE v."postId" = p.id)::int AS videos
FROM "Post" p LEFT JOIN "Community" c ON c.id = p."communityId"
WHERE p.id = sqlc.arg(id)::int;

-- ---------- Изменения ----------

-- name: UpdateDescription :exec
UPDATE "Post" SET description = $2, "editedAt" = $3 WHERE id = $1;

-- name: UnpinOwnerWall :exec
UPDATE "Post" SET pinned = false WHERE owner = $1 AND "communityId" IS NULL AND pinned;

-- name: UnpinCommunityWall :exec
UPDATE "Post" SET pinned = false WHERE "communityId" = $1 AND pinned;

-- name: SetPinned :exec
UPDATE "Post" SET pinned = $2 WHERE id = $1;

-- В архиве запись не может оставаться закреплённой.
-- name: SetArchived :exec
UPDATE "Post" SET archived = sqlc.arg(archived)::boolean,
  pinned = CASE WHEN sqlc.arg(archived)::boolean THEN false ELSE pinned END
WHERE id = sqlc.arg(id)::int;

-- name: AddBookmark :exec
INSERT INTO "Bookmark" ("userId", "postId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveBookmark :exec
DELETE FROM "Bookmark" WHERE "userId" = $1 AND "postId" = $2;

-- name: UpsertReport :exec
INSERT INTO "PostReport" ("userId", "postId", reason) VALUES ($1, $2, $3)
ON CONFLICT ("userId", "postId") DO UPDATE SET reason = EXCLUDED.reason;

-- name: InsertRepost :one
INSERT INTO "Post" (owner, description, "repostOfId") VALUES ($1, $2, $3) RETURNING id;

-- Просмотры: новые записи PostView и рост счётчика только у них, одним запросом.
-- Строки постов блокируются по возрастанию id, чтобы параллельные запросы не ловили взаимную блокировку.
-- name: CountViews :exec
WITH fresh AS (
  INSERT INTO "PostView" ("postId", "userId")
  SELECT v.id, sqlc.arg(viewer)::int FROM unnest(sqlc.arg(ids)::int[]) AS v(id) ORDER BY v.id
  ON CONFLICT DO NOTHING
  RETURNING "postId"
), locked AS (
  SELECT id FROM "Post" WHERE id IN (SELECT "postId" FROM fresh) ORDER BY id FOR UPDATE
)
UPDATE "Post" SET views = views + 1 WHERE id IN (SELECT id FROM locked);

-- Какие из постов можно засчитать просмотром: видимые, не архивные, не свои.
-- name: ViewablePosts :many
SELECT p.id, p.owner FROM "Post" p LEFT JOIN "Community" c ON c.id = p."communityId"
WHERE p.id = ANY(sqlc.arg(ids)::int[]) AND NOT p.archived AND NOT p.suggested
  AND (p."communityId" IS NULL OR NOT c."isClosed" OR EXISTS (
        SELECT 1 FROM "CommunityMember" m WHERE m."communityId" = p."communityId" AND m."userId" = sqlc.arg(viewer)::int));

-- name: PostViews :many
SELECT id, views FROM "Post" WHERE id = ANY(sqlc.arg(ids)::int[]);

-- ---------- Удаление ----------

-- name: ImagesOfPost :many
SELECT id, high, medium, small, original FROM "PostImage" WHERE "postId" = $1;

-- name: ImageUsedElsewhere :one
SELECT EXISTS (SELECT 1 FROM "PostImage" WHERE medium = $1 AND "postId" <> $2);

-- name: VideoFilesOfPost :many
SELECT file, "fileAv1", hls FROM "Video" WHERE "postId" = $1;

-- name: MusicFilesOfPost :many
SELECT file FROM "Music" WHERE "postId" = $1;

-- name: MarkRepostsDeleted :exec
UPDATE "Post" SET "repostDeleted" = true WHERE "repostOfId" = $1;

-- name: DeletePostImages :exec
DELETE FROM "PostImage" WHERE "postId" = $1;

-- name: DeletePost :exec
DELETE FROM "Post" WHERE id = $1;

-- ---------- Лайки и комментарии ----------

-- name: Like :exec
INSERT INTO "Like" ("userId", "postId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: Unlike :exec
DELETE FROM "Like" WHERE "userId" = $1 AND "postId" = $2;

-- name: LikesCount :one
SELECT count(*)::int FROM "Like" WHERE "postId" = $1;

-- Корневые комментарии записи (без ответов), новые сверху; replies — число ответов в ветке.
-- name: Comments :many
SELECT c.id, c.text, c.date, c."postId", c."userId", u.login, u.avatar, c."editedAt", c.deleted,
  (SELECT count(*) FROM "Comment" r WHERE r."rootId" = c.id)::int AS replies
FROM "Comment" c JOIN "User" u ON u.id = c."userId"
WHERE c."postId" = $1 AND c."rootId" IS NULL
ORDER BY c.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Первые ответы нескольких веток (по take на ветку), старые первыми.
-- name: ReplyPreviews :many
SELECT t.id, t.text, t.date, t."postId", t."userId", t.login, t.avatar, t."editedAt", t.deleted,
       t."rootId", t."parentId", t."replyToUserId", t.reply_login, t.reply_avatar
FROM (
  SELECT c.id, c.text, c.date, c."postId", c."userId", u.login, u.avatar, c."editedAt", c.deleted,
         c."rootId", c."parentId", c."replyToUserId", ru.login AS reply_login, ru.avatar AS reply_avatar,
         row_number() OVER (PARTITION BY c."rootId" ORDER BY c.id) AS n
  FROM "Comment" c JOIN "User" u ON u.id = c."userId" LEFT JOIN "User" ru ON ru.id = c."replyToUserId"
  WHERE c."rootId" = ANY(sqlc.arg(roots)::int[])
) t
WHERE t.n <= sqlc.arg(take)::int
ORDER BY t."rootId", t.id;

-- Ответы одной ветки, старые первыми.
-- name: Replies :many
SELECT c.id, c.text, c.date, c."postId", c."userId", u.login, u.avatar, c."editedAt", c.deleted,
       c."rootId", c."parentId", c."replyToUserId", ru.login AS reply_login, ru.avatar AS reply_avatar
FROM "Comment" c JOIN "User" u ON u.id = c."userId" LEFT JOIN "User" ru ON ru.id = c."replyToUserId"
WHERE c."rootId" = sqlc.arg(root)::int
ORDER BY c.id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Один комментарий целиком (после правки).
-- name: CommentByID :one
SELECT c.id, c.text, c.date, c."postId", c."userId", u.login, u.avatar, c."editedAt", c.deleted,
       c."rootId", c."parentId", c."replyToUserId", ru.login AS reply_login, ru.avatar AS reply_avatar,
       (SELECT count(*) FROM "Comment" r WHERE r."rootId" = c.id)::int AS replies
FROM "Comment" c JOIN "User" u ON u.id = c."userId" LEFT JOIN "User" ru ON ru.id = c."replyToUserId"
WHERE c.id = $1;

-- name: InsertComment :one
INSERT INTO "Comment" ("postId", "userId", text, "rootId", "parentId", "replyToUserId")
VALUES (sqlc.arg(post_id)::int, sqlc.arg(user_id)::int, sqlc.arg(text)::text,
        sqlc.narg(root_id)::int, sqlc.narg(parent_id)::int, sqlc.narg(reply_to_user_id)::int)
RETURNING id, date;

-- name: CommentOwners :one
SELECT c."userId", c."postId", c."rootId", c.deleted, p.owner AS post_owner
FROM "Comment" c JOIN "Post" p ON p.id = c."postId" WHERE c.id = $1;

-- name: DeleteComment :exec
DELETE FROM "Comment" WHERE id = $1;

-- Корень с ответами не стирается: текст убирается, ответы остаются под «Комментарий удалён».
-- name: MarkCommentDeleted :exec
UPDATE "Comment" SET deleted = true, text = '' WHERE id = $1;

-- name: CommentHasReplies :one
SELECT EXISTS (SELECT 1 FROM "Comment" WHERE "rootId" = sqlc.arg(id)::int);

-- Помеченный удалённым корень без единого ответа больше не нужен.
-- name: PurgeDeletedRoot :execrows
DELETE FROM "Comment" c WHERE c.id = $1 AND c.deleted
  AND NOT EXISTS (SELECT 1 FROM "Comment" r WHERE r."rootId" = c.id);

-- name: UpdateCommentText :exec
UPDATE "Comment" SET text = sqlc.arg(text)::text, "editedAt" = now() WHERE id = sqlc.arg(id)::int;

-- ---------- Создание ----------

-- name: InsertPost :one
INSERT INTO "Post" (owner, description, "communityId", suggested, "imageLayout") VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- Видео записи: новые файлы встают в очередь сжатия, копии своих видео берут готовый результат.
-- name: InsertPostVideo :exec
INSERT INTO "Video" ("ownerId", "postId", title, file, size, type, "fileAv1", transcode, hls)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertPostMusic :exec
INSERT INTO "Music" (owner, "postId", title, artist, file, size) VALUES ($1, $2, $3, $4, $5, $6);

-- Свои видео из коллекции для прикрепления копиями (файл общий).
-- name: OwnVideos :many
SELECT title, file, size, type, "fileAv1", transcode, hls FROM "Video"
WHERE id = ANY(sqlc.arg(ids)::int[]) AND "ownerId" = sqlc.arg(owner)::int AND "postId" IS NULL AND "communityId" IS NULL;

-- name: CommentsCount :one
SELECT count(*)::int FROM "Comment" WHERE "postId" = $1 AND NOT deleted;

-- ---------- Сообщества ----------

-- Стена сообщества: без архива и предложенных, закреплённая первой.
-- name: CommunityWallIDs :many
SELECT id FROM "Post"
WHERE "communityId" = sqlc.arg(community)::int AND NOT archived AND NOT suggested
ORDER BY pinned DESC, id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Предложенные записи: старые первыми.
-- name: SuggestedIDs :many
SELECT id FROM "Post" WHERE "communityId" = sqlc.arg(community)::int AND suggested
ORDER BY id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: SuggestedPost :one
SELECT owner, "communityId", suggested FROM "Post" WHERE id = $1;

-- Одобренная запись появляется на стене в момент одобрения.
-- name: ApproveSuggested :exec
UPDATE "Post" SET suggested = false, date = $2 WHERE id = $1;

-- Сколько записей находит общий поиск: архивные считаются, предложенные и закрытых сообществ — нет.
-- name: CountSearchPosts :one
SELECT count(*)::int FROM "Post" p LEFT JOIN "Community" c ON c.id = p."communityId"
WHERE CASE WHEN sqlc.arg(indexed)::boolean THEN p.id = ANY(sqlc.arg(hits)::int[])
    ELSE lower(p.description) LIKE lower('%' || sqlc.arg(search)::text || '%') END
  AND NOT p.suggested AND (p."communityId" IS NULL OR NOT c."isClosed");

-- name: InsertPostImage :exec
INSERT INTO "PostImage" ("postId", high, medium, small, vertical, type, original, "originalSize", width, height)
VALUES ($1, '', $2, $3, $4, $5, $6, $7, $8, $9);

-- Картинка с тем же содержимым — тот же файл: удалять его можно, только если он больше нигде не нужен.
-- name: ImageFileUsed :one
SELECT EXISTS (SELECT 1 FROM "PostImage" WHERE medium = $1);

-- Файлы статьи записи: обложка и картинки из содержимого (JSON блоков).
-- name: ArticleFilesOfPost :one
SELECT cover, "coverSmall", content FROM "Article" WHERE "postId" = $1;

-- Картинка статьи ещё нужна другой статье (см. article/queries.sql).
-- name: ArticleImageUsed :one
SELECT EXISTS (SELECT 1 FROM "Article" WHERE cover = sqlc.arg(path)::text OR "coverSmall" = sqlc.arg(path)::text
    OR content LIKE '%"' || sqlc.arg(path)::text || '"%');

-- ---------- Упоминания и хэштеги (marks.go) ----------

-- Логины из текста → люди. Логины не уникальны: из одинаковых берётся друг автора, затем подписка,
-- затем самый ранний.
-- name: ResolveLogins :many
SELECT DISTINCT ON (lower(u.login)) lower(u.login)::text AS login, u.id
FROM "User" u
WHERE lower(u.login) = ANY(sqlc.arg(logins)::text[])
ORDER BY lower(u.login),
  (EXISTS (SELECT 1 FROM "Subscription" a WHERE a."followerId" = sqlc.arg(author)::int AND a."followingId" = u.id)
   AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = u.id AND b."followingId" = sqlc.arg(author)::int)) DESC,
  EXISTS (SELECT 1 FROM "Subscription" a WHERE a."followerId" = sqlc.arg(author)::int AND a."followingId" = u.id) DESC,
  u.id;

-- name: DeletePostTags :exec
DELETE FROM "PostTag" WHERE "postId" = $1;

-- name: InsertPostTags :exec
INSERT INTO "PostTag" ("postId", tag)
SELECT sqlc.arg(post_id)::int, t FROM unnest(sqlc.arg(tags)::text[]) AS t
ON CONFLICT DO NOTHING;

-- Перед сохранением упоминаний текста все прежние гаснут; notified остаётся.
-- name: DeactivatePostMentions :exec
UPDATE "PostMention" SET active = false WHERE "postId" = $1;

-- name: UpsertPostMentions :exec
INSERT INTO "PostMention" ("postId", "userId", login)
SELECT sqlc.arg(post_id)::int, unnest(sqlc.arg(user_ids)::int[]), unnest(sqlc.arg(logins)::text[])
ON CONFLICT ("postId", "userId") DO UPDATE SET active = true, login = EXCLUDED.login;

-- Кого ещё не уведомили об упоминании в записи.
-- name: PendingPostMentions :many
SELECT "userId" FROM "PostMention" WHERE "postId" = $1 AND active AND NOT notified ORDER BY "userId";

-- Отметить, что уведомление ушло; 0 строк — его уже отправил параллельный запрос.
-- name: ClaimMentionNotice :execrows
UPDATE "PostMention" SET notified = true WHERE "postId" = $1 AND "userId" = $2 AND NOT notified;

-- Упоминания записей для ссылок в тексте.
-- name: PostMentions :many
SELECT m."postId", m.login, u.id, u.login AS user_login, u.avatar
FROM "PostMention" m JOIN "User" u ON u.id = m."userId"
WHERE m."postId" = ANY(sqlc.arg(ids)::int[]) AND m.active
ORDER BY m."postId", m.login;

-- name: InsertCommentMentions :exec
INSERT INTO "CommentMention" ("commentId", "userId", login)
SELECT sqlc.arg(comment_id)::int, unnest(sqlc.arg(user_ids)::int[]), unnest(sqlc.arg(logins)::text[])
ON CONFLICT DO NOTHING;

-- name: CommentMentions :many
SELECT m."commentId", m.login, u.id, u.login AS user_login, u.avatar
FROM "CommentMention" m JOIN "User" u ON u.id = m."userId"
WHERE m."commentId" = ANY(sqlc.arg(ids)::int[])
ORDER BY m."commentId", m.login;

-- Лента по тегу: права как в общей ленте и поиске — без архива и предложенных; запись закрытого
-- сообщества видят только его участники.
-- name: TagIDs :many
SELECT p.id FROM "PostTag" t
JOIN "Post" p ON p.id = t."postId"
LEFT JOIN "Community" c ON c.id = p."communityId"
WHERE t.tag = sqlc.arg(tag)::text AND NOT p.archived AND NOT p.suggested
  AND (p."communityId" IS NULL OR NOT c."isClosed" OR EXISTS (
        SELECT 1 FROM "CommunityMember" m WHERE m."communityId" = p."communityId" AND m."userId" = sqlc.arg(viewer)::int))
ORDER BY p.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Подсказка при наборе @: по началу логина (prefix уже экранирован для LIKE); друзья первыми,
-- затем подписки. Пустой prefix — только друзья.
-- name: MentionCandidates :many
SELECT u.id, u.login, u.avatar FROM "User" u
WHERE u.id <> sqlc.arg(viewer)::int
  AND lower(u.login) LIKE sqlc.arg(prefix)::text || '%'
  AND (sqlc.arg(prefix)::text <> '' OR (
        EXISTS (SELECT 1 FROM "Subscription" a WHERE a."followerId" = sqlc.arg(viewer)::int AND a."followingId" = u.id)
    AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = u.id AND b."followingId" = sqlc.arg(viewer)::int)))
ORDER BY
  (EXISTS (SELECT 1 FROM "Subscription" a WHERE a."followerId" = sqlc.arg(viewer)::int AND a."followingId" = u.id)
   AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = u.id AND b."followingId" = sqlc.arg(viewer)::int)) DESC,
  EXISTS (SELECT 1 FROM "Subscription" a WHERE a."followerId" = sqlc.arg(viewer)::int AND a."followingId" = u.id) DESC,
  length(u.login), u.id
LIMIT sqlc.arg(take)::int;
