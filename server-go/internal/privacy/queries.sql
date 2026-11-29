-- Чёрный список и приватность. Подписки и дружба — в модуле friend (через его сервис).

-- name: Settings :one
SELECT profile, friends, messages, comments, "showOnline" FROM "UserPrivacy" WHERE "userId" = $1;

-- name: SaveSettings :exec
INSERT INTO "UserPrivacy" ("userId", profile, friends, messages, comments, "showOnline", "updatedAt")
VALUES (sqlc.arg(user_id), sqlc.arg(profile), sqlc.arg(friends), sqlc.arg(messages), sqlc.arg(comments),
        sqlc.arg(show_online), sqlc.arg(now))
ON CONFLICT ("userId") DO UPDATE SET profile = EXCLUDED.profile, friends = EXCLUDED.friends,
  messages = EXCLUDED.messages, comments = EXCLUDED.comments, "showOnline" = EXCLUDED."showOnline",
  "updatedAt" = EXCLUDED."updatedAt";

-- Правила владельцев для одного зрителя: настройки (по умолчанию «все») и блокировки в обе стороны.
-- name: Rules :many
SELECT o.id::int AS id,
  coalesce(p.profile, 'all')::text AS profile,
  coalesce(p.friends, 'all')::text AS friends,
  coalesce(p.messages, 'all')::text AS messages,
  coalesce(p.comments, 'all')::text AS comments,
  coalesce(p."showOnline", true)::bool AS show_online,
  EXISTS (SELECT 1 FROM "UserBlock" b WHERE b."userId" = o.id AND b."blockedId" = sqlc.arg(viewer)::int) AS blocked_viewer,
  EXISTS (SELECT 1 FROM "UserBlock" b WHERE b."userId" = sqlc.arg(viewer)::int AND b."blockedId" = o.id) AS blocked_by_viewer
FROM unnest(sqlc.arg(owners)::int[]) AS o(id)
LEFT JOIN "UserPrivacy" p ON p."userId" = o.id;

-- name: Block :exec
INSERT INTO "UserBlock" ("userId", "blockedId", "createdAt") VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: Unblock :exec
DELETE FROM "UserBlock" WHERE "userId" = $1 AND "blockedId" = $2;

-- name: BlockList :many
SELECT "blockedId" FROM "UserBlock" WHERE "userId" = $1
ORDER BY "createdAt" DESC, "blockedId" DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Кто добавил зрителя в чёрный список: их записи и события ему не показываются.
-- name: BlockedBy :many
SELECT "userId" FROM "UserBlock" WHERE "blockedId" = $1;
