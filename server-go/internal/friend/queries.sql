-- Друзья — встречные подписки; подписчики — подписаны на человека, но он на них нет;
-- подписки — на кого он подписан без взаимности. Так счётчики не дублируют друг друга.

-- name: Counts :one
SELECT
  (SELECT count(*) FROM "Subscription" s WHERE s."followerId" = $1
     AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = s."followingId" AND b."followingId" = $1))::int AS friends,
  (SELECT count(*) FROM "Subscription" s WHERE s."followingId" = $1
     AND NOT EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = $1 AND b."followingId" = s."followerId"))::int AS subscribers,
  (SELECT count(*) FROM "Subscription" s WHERE s."followerId" = $1
     AND NOT EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = s."followingId" AND b."followingId" = $1))::int AS subscriptions;

-- name: Relation :one
SELECT
  EXISTS (SELECT 1 FROM "Subscription" f WHERE f."followerId" = sqlc.arg(viewer)::int AND f."followingId" = sqlc.arg(target)::int) AS forward,
  EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = sqlc.arg(target)::int AND b."followingId" = sqlc.arg(viewer)::int) AS backward;

-- name: Friends :many
SELECT s."followingId" FROM "Subscription" s
WHERE s."followerId" = $1
  AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = s."followingId" AND b."followingId" = $1)
ORDER BY s."createdAt" DESC, s.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: Subscriptions :many
SELECT s."followingId" FROM "Subscription" s
WHERE s."followerId" = $1
  AND NOT EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = s."followingId" AND b."followingId" = $1)
ORDER BY s."createdAt" DESC, s.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: Subscribers :many
SELECT s."followerId" FROM "Subscription" s
WHERE s."followingId" = $1
  AND NOT EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = $1 AND b."followingId" = s."followerId")
ORDER BY s."createdAt" DESC, s.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: Subscribe :exec
INSERT INTO "Subscription" ("followerId", "followingId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: Unsubscribe :exec
DELETE FROM "Subscription" WHERE "followerId" = $1 AND "followingId" = $2;

-- Кто из списка — друг человека (встречная подписка).
-- name: FriendsAmong :many
SELECT s."followingId" FROM "Subscription" s
WHERE s."followerId" = sqlc.arg(user_id)::int AND s."followingId" = ANY(sqlc.arg(ids)::int[])
  AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = s."followingId" AND b."followingId" = sqlc.arg(user_id)::int);

-- Все друзья (для адресатов событий о новых записях закрытой страницы).
-- name: AllFriends :many
SELECT s."followingId" FROM "Subscription" s
WHERE s."followerId" = $1
  AND EXISTS (SELECT 1 FROM "Subscription" b WHERE b."followerId" = s."followingId" AND b."followingId" = $1);

-- Разрыв связей в обе стороны (блокировка).
-- name: Unlink :exec
DELETE FROM "Subscription"
WHERE ("followerId" = sqlc.arg(a)::int AND "followingId" = sqlc.arg(b)::int)
   OR ("followerId" = sqlc.arg(b)::int AND "followingId" = sqlc.arg(a)::int);
