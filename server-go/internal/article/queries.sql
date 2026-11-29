-- Запросы статей. Статья публикуется записью: у записи текст — заголовок статьи.

-- name: ArticleView :one
SELECT a.id, a.title, a.cover, a.content, a.date, a."editedAt", a."postId",
       p.owner, p.archived, p.suggested, p."communityId", u.login AS owner_login, u.avatar AS owner_avatar
FROM "Article" a JOIN "Post" p ON p.id = a."postId" JOIN "User" u ON u.id = p.owner
WHERE a.id = $1;

-- name: ArticleForEdit :one
SELECT a."postId", a.content, a.cover, a."coverSmall", p.owner, p."communityId"
FROM "Article" a JOIN "Post" p ON p.id = a."postId"
WHERE a.id = $1;

-- name: InsertArticlePost :one
INSERT INTO "Post" (owner, "communityId", description) VALUES ($1, $2, $3) RETURNING id;

-- name: InsertArticle :exec
INSERT INTO "Article" (title, cover, "coverSmall", excerpt, content, "postId") VALUES ($1, $2, $3, $4, $5, $6);

-- name: UpdateArticle :exec
UPDATE "Article" SET title = sqlc.arg(title), excerpt = sqlc.arg(excerpt), content = sqlc.arg(content),
  "editedAt" = sqlc.arg(edited_at),
  cover = CASE WHEN sqlc.arg(drop_cover)::boolean THEN sqlc.arg(cover)::text ELSE cover END,
  "coverSmall" = CASE WHEN sqlc.arg(drop_cover)::boolean THEN sqlc.arg(cover_small)::text ELSE "coverSmall" END
WHERE id = sqlc.arg(id)::int;

-- name: UpdateArticlePost :exec
UPDATE "Post" SET description = $2, "editedAt" = $3 WHERE id = $1;

-- Картинка ещё нужна другой статье: одинаковые картинки — общие файлы. В содержимом путь — строка JSON.
-- name: ArticleImageUsed :one
SELECT EXISTS (SELECT 1 FROM "Article" WHERE cover = sqlc.arg(path)::text OR "coverSmall" = sqlc.arg(path)::text
    OR content LIKE '%"' || sqlc.arg(path)::text || '"%');
