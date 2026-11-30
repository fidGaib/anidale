-- Настройки уведомлений: в "NotificationMute" лежат только выключенные виды.

-- name: MutedKinds :many
SELECT type FROM "NotificationMute" WHERE "userId" = $1;

-- name: Mute :exec
INSERT INTO "NotificationMute" ("userId", type) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: Unmute :exec
DELETE FROM "NotificationMute" WHERE "userId" = $1 AND type = $2;
