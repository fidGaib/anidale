-- Запросы модуля пользователей. После правки: sqlc generate (код — в userdb).

-- name: SessionByToken :one
SELECT u.id, u.login, u.avatar, u.email, u."isActivated", u.role, t.id AS token_id, t."lastUsedAt", t.ip
FROM "Token" t JOIN "User" u ON u.id = t."userId"
WHERE t."refreshToken" = $1 AND u."deletionRequestedAt" IS NULL
  AND (u."bannedAt" IS NULL OR (u."bannedUntil" IS NOT NULL AND u."bannedUntil" <= (now() AT TIME ZONE 'utc')))
LIMIT 1;

-- name: InsertToken :exec
INSERT INTO "Token" ("userId", "refreshToken", "userAgent", ip) VALUES ($1, $2, $3, $4);

-- Последняя активность сеанса: пишется не чаще раза в несколько минут (см. touchEvery).
-- name: TouchToken :exec
UPDATE "Token" SET "lastUsedAt" = $2, ip = $3 WHERE id = $1;

-- Активные сеансы человека: текущий первым, дальше — по последней активности.
-- name: ListSessions :many
SELECT id, "userAgent", ip, "createdAt", "lastUsedAt", ("refreshToken" = sqlc.arg(current)::text)::boolean AS current
FROM "Token"
WHERE "userId" = sqlc.arg(user_id)::int AND "createdAt" > sqlc.arg(since)::timestamp
ORDER BY current DESC, "lastUsedAt" DESC, id DESC;

-- Текущий сеанс так не завершить: для него есть «Выйти».
-- name: DeleteSession :execrows
DELETE FROM "Token" WHERE id = sqlc.arg(id)::int AND "userId" = sqlc.arg(user_id)::int AND "refreshToken" <> sqlc.arg(current)::text;

-- name: DeleteOtherSessions :execrows
DELETE FROM "Token" WHERE "userId" = sqlc.arg(user_id)::int AND "refreshToken" <> sqlc.arg(current)::text;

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
SELECT id, pass, avatar, email, login, "isActivated", "createdAt", "deletionRequestedAt",
       ("totpEnabledAt" IS NOT NULL)::bool AS "totpEnabled"
FROM "User" WHERE email = $1 AND "deletedAt" IS NULL;

-- name: CredentialsByID :one
SELECT id, avatar, email, login, "isActivated", "createdAt", "deletionRequestedAt"
FROM "User" WHERE id = $1 AND "deletedAt" IS NULL;

-- ---------- Удаление аккаунта ----------

-- name: RequestDeletion :exec
UPDATE "User" SET "deletionRequestedAt" = $2 WHERE id = $1 AND "deletedAt" IS NULL;

-- Вход в течение срока восстановления отменяет удаление.
-- name: CancelDeletion :execrows
UPDATE "User" SET "deletionRequestedAt" = NULL WHERE id = $1 AND "deletedAt" IS NULL AND "deletionRequestedAt" IS NOT NULL;

-- name: DueDeletions :many
SELECT id FROM "User" WHERE "deletionRequestedAt" < $1 AND "deletedAt" IS NULL ORDER BY id LIMIT 50;

-- Строка блокируется до конца транзакции: вход, отменяющий удаление, ждёт или видит уже обезличенный аккаунт.
-- name: LockDueDeletion :one
SELECT id FROM "User" WHERE id = $1 AND "deletionRequestedAt" < $2 AND "deletedAt" IS NULL FOR UPDATE;

-- Файлы, которые станут не нужны после удаления: аватар, обложка, альбомы, истории, картинки записей
-- на своей стене (записи и фото в сообществах остаются). kind: image — картинка (.webp и варианты),
-- file — файл как есть (видео, музыка), hls — каталог нарезки.
-- name: PurgeFiles :many
SELECT f.kind::text AS kind, f.path::text AS path FROM (
  SELECT 'image' AS kind, u.avatar AS path FROM "User" u WHERE u.id = sqlc.arg(id)::int
  UNION ALL SELECT 'image', u."backgroundImage" FROM "User" u WHERE u.id = sqlc.arg(id)::int
  UNION ALL SELECT 'image', unnest(ARRAY[p.high, p.medium, p.small]) FROM "Photo" p
    WHERE p."userId" = sqlc.arg(id)::int AND p."communityId" IS NULL
  UNION ALL SELECT 'image', unnest(ARRAY[s.high, s.medium, s.small]) FROM "Story" s
    WHERE s."userId" = sqlc.arg(id)::int AND s."communityId" IS NULL
  UNION ALL SELECT 'image', unnest(ARRAY[i.high, i.medium, i.small]) FROM "PostImage" i JOIN "Post" w ON w.id = i."postId"
    WHERE w.owner = sqlc.arg(id)::int AND w."communityId" IS NULL
  UNION ALL SELECT 'image', unnest(ARRAY[a.cover, a."coverSmall"]) FROM "Article" a JOIN "Post" w ON w.id = a."postId"
    WHERE w.owner = sqlc.arg(id)::int AND w."communityId" IS NULL
  UNION ALL SELECT 'file', unnest(ARRAY[v.file, v."fileAv1"]) FROM "Video" v
    WHERE v."ownerId" = sqlc.arg(id)::int AND v."communityId" IS NULL
  UNION ALL SELECT 'hls', v.hls FROM "Video" v WHERE v."ownerId" = sqlc.arg(id)::int AND v."communityId" IS NULL
  UNION ALL SELECT 'file', m.file FROM "Music" m WHERE m.owner = sqlc.arg(id)::int AND m."communityId" IS NULL
  UNION ALL SELECT 'image', m.image FROM "Music" m WHERE m.owner = sqlc.arg(id)::int AND m."communityId" IS NULL
) f WHERE f.path <> '' AND f.path NOT LIKE 'http%';

-- Нужна ли картинка кому-то ещё: одинаковые загрузки — один файл.
-- name: ImageUsed :one
SELECT (EXISTS (SELECT 1 FROM "User" u WHERE u.avatar = $1 OR u."backgroundImage" = $1)
    OR EXISTS (SELECT 1 FROM "Photo" p WHERE p.high = $1 OR p.medium = $1 OR p.small = $1)
    OR EXISTS (SELECT 1 FROM "Story" s WHERE s.high = $1 OR s.medium = $1 OR s.small = $1)
    OR EXISTS (SELECT 1 FROM "PostImage" i WHERE i.high = $1 OR i.medium = $1 OR i.small = $1)
    OR EXISTS (SELECT 1 FROM "Attachment" a WHERE a.file = $1 OR a.thumb = $1 OR a.high = $1)
    OR EXISTS (SELECT 1 FROM "Article" r WHERE r.cover = $1 OR r."coverSmall" = $1 OR r.content LIKE '%' || $1 || '%')
    OR EXISTS (SELECT 1 FROM "Community" c WHERE c.avatar = $1 OR c.cover = $1)
    OR EXISTS (SELECT 1 FROM "Music" m WHERE m.image = $1))::boolean AS used;

-- name: MediaFileUsed :one
SELECT (EXISTS (SELECT 1 FROM "Video" v WHERE v.file = $1 OR v."fileAv1" = $1 OR v.hls = $1)
    OR EXISTS (SELECT 1 FROM "Music" m WHERE m.file = $1)
    OR EXISTS (SELECT 1 FROM "Attachment" a WHERE a.file = $1))::boolean AS used;

-- name: ForgetFileHash :exec
DELETE FROM "FileHash" WHERE file = $1;

-- Обезличивание: строка остаётся, чтобы чужие диалоги и комментарии не ломались.
-- Почта освобождается (можно зарегистрироваться снова), пароль пустой — войти нельзя.
-- name: AnonymizeUser :exec
UPDATE "User" SET
  email = 'deleted-' || id || '@deleted.invalid', pass = '', login = sqlc.arg(login)::text, avatar = '',
  role = 'user', status = '', city = '', work = '', education = '', about = '', website = '',
  "birthDate" = NULL, "backgroundImage" = '', "isActivated" = false, "lastSeenAt" = NULL,
  "deletedAt" = sqlc.arg(now)::timestamp
WHERE id = sqlc.arg(id)::int;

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
       "birthDate", "backgroundImage", "isActivated", "createdAt",
       ("deletionRequestedAt" IS NOT NULL OR "deletedAt" IS NOT NULL)::boolean AS deleted
FROM "User" WHERE id = $1;

-- Поиск: если работает сервис search, indexed = true и hits — найденные id по релевантности;
-- иначе прежний поиск по подстроке. Видимость проверяется здесь в обоих случаях.
-- name: ListProfiles :many
SELECT id, email, login, avatar, status, city, work, education, about, website,
       "birthDate", "backgroundImage", "isActivated", "createdAt",
       ("deletionRequestedAt" IS NOT NULL OR "deletedAt" IS NOT NULL)::boolean AS deleted
FROM "User"
WHERE "deletionRequestedAt" IS NULL AND "deletedAt" IS NULL
  AND (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[])
  ELSE login ILIKE '%' || sqlc.arg(search)::text || '%' END)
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
          "birthDate", "backgroundImage", "isActivated", "createdAt",
          ("deletionRequestedAt" IS NOT NULL OR "deletedAt" IS NOT NULL)::boolean AS deleted;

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

-- Удалённый (и ждущий удаления) — как будто его нет: ему не написать, на него не подписаться.
-- name: UserExists :one
SELECT EXISTS (SELECT 1 FROM "User" WHERE id = $1 AND "deletionRequestedAt" IS NULL AND "deletedAt" IS NULL);

-- name: ProfilesByIDs :many
SELECT id, email, login, avatar, status, city, work, education, about, website,
       "birthDate", "backgroundImage", "isActivated", "createdAt",
       ("deletionRequestedAt" IS NOT NULL OR "deletedAt" IS NOT NULL)::boolean AS deleted
FROM "User" WHERE id = ANY(sqlc.arg(ids)::int[]);

-- name: SetLastSeen :exec
UPDATE "User" SET "lastSeenAt" = $2 WHERE id = $1;

-- name: LastSeen :one
SELECT "lastSeenAt" FROM "User" WHERE id = $1;

-- name: CountByLogin :one
SELECT count(*)::int FROM "User"
WHERE "deletionRequestedAt" IS NULL AND "deletedAt" IS NULL AND CASE WHEN sqlc.arg(indexed)::boolean THEN id = ANY(sqlc.arg(hits)::int[]) ELSE login ILIKE '%' || sqlc.arg(search)::text || '%' END;

-- name: AvatarUsedByOthers :one
SELECT EXISTS (SELECT 1 FROM "User" WHERE avatar = sqlc.arg(avatar)::text AND id <> sqlc.arg(id)::int);

-- name: CoverUsedByOthers :one
SELECT EXISTS (SELECT 1 FROM "User" WHERE "backgroundImage" = sqlc.arg(cover)::text AND id <> sqlc.arg(id)::int);

-- name: ProfileImages :one
SELECT avatar, "backgroundImage" FROM "User" WHERE id = $1;

-- ---------- Блокировка аккаунта ----------

-- name: BanOf :one
SELECT "bannedAt", "bannedUntil", "banReason", role FROM "User" WHERE id = $1;

-- name: SetBan :execrows
UPDATE "User" SET "bannedAt" = (now() AT TIME ZONE 'utc'), "bannedUntil" = sqlc.narg(until), "banReason" = sqlc.arg(reason)
WHERE id = sqlc.arg(id) AND role <> 'admin' AND "deletedAt" IS NULL;

-- name: ClearBan :execrows
UPDATE "User" SET "bannedAt" = NULL, "bannedUntil" = NULL, "banReason" = NULL WHERE id = $1 AND "bannedAt" IS NOT NULL;

-- name: BannedUsers :many
SELECT id, login, avatar, "bannedAt", "bannedUntil", "banReason" FROM "User"
WHERE "bannedAt" IS NOT NULL AND ("bannedUntil" IS NULL OR "bannedUntil" > (now() AT TIME ZONE 'utc'))
ORDER BY "bannedAt" DESC LIMIT 200;
