-- Запросы модуля пользователей. После правки: sqlc generate (код — в userdb).

-- name: SessionByToken :one
SELECT u.id, u.login, u.avatar, u.email, u."isActivated", u.role
FROM "Token" t JOIN "User" u ON u.id = t."userId"
WHERE t."refreshToken" = $1
LIMIT 1;

-- name: InsertToken :exec
INSERT INTO "Token" ("userId", "refreshToken") VALUES ($1, $2);

-- name: DeleteToken :exec
DELETE FROM "Token" WHERE "refreshToken" = $1;

-- name: DeleteUserTokens :exec
DELETE FROM "Token" WHERE "userId" = $1;

-- name: DeleteExpiredTokens :exec
DELETE FROM "Token" WHERE "createdAt" < $1;

-- name: InsertUser :one
INSERT INTO "User" (email, pass, "isActivated", login, avatar, "privacyConsentAt", "privacyConsentVersion")
VALUES ($1, $2, false, $3, $4, now(), sqlc.arg(consent_version))
RETURNING id, "createdAt";

-- name: CredentialsByEmail :one
SELECT id, pass, avatar, email, login, "isActivated", "createdAt" FROM "User" WHERE email = $1;

-- name: PasswordHash :one
SELECT pass FROM "User" WHERE id = $1;

-- name: SetPassword :exec
UPDATE "User" SET pass = $2 WHERE id = $1;

-- name: SetPasswordAndActivate :exec
UPDATE "User" SET pass = $2, "isActivated" = true WHERE id = $1;

-- name: ActivateUser :exec
UPDATE "User" SET "isActivated" = true WHERE id = $1;

-- name: IDAndLoginByEmail :one
SELECT id, login FROM "User" WHERE email = $1;

-- name: Profile :one
SELECT id, email, login, avatar, status, city, work, education, about, website,
       "birthDate", "backgroundImage", "isActivated", "createdAt"
FROM "User" WHERE id = $1;

-- Поиск: если работает сервис search, indexed = true и hits — найденные id по релевантности;
-- иначе прежний поиск по подстроке. Видимость проверяется здесь в обоих случаях.
-- name: ListProfiles :many
SELECT id, email, login, avatar, status, city, work, education, about, website,
       "birthDate", "backgroundImage", "isActivated", "createdAt"
FROM "User"
WHERE sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[])
  ELSE login ILIKE '%' || sqlc.arg(search)::text || '%' END
ORDER BY array_position(sqlc.arg(hits)::int[], id), id
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- Поля, которые не передали (NULL), остаются как были. Дату рождения стирает clear_birth_date.
-- name: UpdateProfile :one
UPDATE "User" SET
  login     = COALESCE(sqlc.narg(login), login),
  status    = COALESCE(sqlc.narg(status), status),
  city      = COALESCE(sqlc.narg(city), city),
  work      = COALESCE(sqlc.narg(work), work),
  education = COALESCE(sqlc.narg(education), education),
  about     = COALESCE(sqlc.narg(about), about),
  website   = COALESCE(sqlc.narg(website), website),
  avatar    = COALESCE(sqlc.narg(avatar), avatar),
  "backgroundImage" = COALESCE(sqlc.narg(background_image), "backgroundImage"),
  "birthDate" = CASE WHEN sqlc.arg(clear_birth_date)::boolean THEN NULL
                     ELSE COALESCE(sqlc.narg(birth_date), "birthDate") END
WHERE id = sqlc.arg(id)
RETURNING id, email, login, avatar, status, city, work, education, about, website,
          "birthDate", "backgroundImage", "isActivated", "createdAt";

-- name: DeleteUser :exec
DELETE FROM "User" WHERE id = $1;

-- name: DeleteUnusedEmailTokens :exec
DELETE FROM "EmailToken" WHERE "userId" = $1 AND type = $2 AND "usedAt" IS NULL;

-- name: InsertEmailToken :exec
INSERT INTO "EmailToken" ("userId", type, "tokenHash", "expiresAt") VALUES ($1, $2, $3, $4);

-- name: DeleteExpiredEmailTokens :exec
DELETE FROM "EmailToken" WHERE "expiresAt" < $1;

-- name: ValidEmailToken :one
SELECT e.id, u.id AS user_id, u.email, u.login
FROM "EmailToken" e JOIN "User" u ON u.id = e."userId"
WHERE e."tokenHash" = $1 AND e.type = $2 AND e."usedAt" IS NULL AND e."expiresAt" > $3;

-- name: ConsumeEmailToken :execrows
UPDATE "EmailToken" SET "usedAt" = $2 WHERE id = $1 AND "usedAt" IS NULL AND "expiresAt" > $2;

-- name: ConsumeUserEmailTokens :exec
UPDATE "EmailToken" SET "usedAt" = $3 WHERE "userId" = $1 AND type = $2 AND "usedAt" IS NULL;

-- name: UserExists :one
SELECT EXISTS (SELECT 1 FROM "User" WHERE id = $1);

-- name: ProfilesByIDs :many
SELECT id, email, login, avatar, status, city, work, education, about, website,
       "birthDate", "backgroundImage", "isActivated", "createdAt"
FROM "User" WHERE id = ANY(sqlc.arg(ids)::int[]);

-- name: SetLastSeen :exec
UPDATE "User" SET "lastSeenAt" = $2 WHERE id = $1;

-- name: LastSeen :one
SELECT "lastSeenAt" FROM "User" WHERE id = $1;

-- name: CountByLogin :one
SELECT count(*)::int FROM "User"
WHERE CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[]) ELSE login ILIKE '%' || sqlc.arg(search)::text || '%' END;

-- name: AvatarUsedByOthers :one
SELECT EXISTS (SELECT 1 FROM "User" WHERE avatar = sqlc.arg(avatar)::text AND id <> sqlc.arg(id)::int);

-- name: CoverUsedByOthers :one
SELECT EXISTS (SELECT 1 FROM "User" WHERE "backgroundImage" = sqlc.arg(cover)::text AND id <> sqlc.arg(id)::int);

-- name: ProfileImages :one
SELECT avatar, "backgroundImage" FROM "User" WHERE id = $1;
