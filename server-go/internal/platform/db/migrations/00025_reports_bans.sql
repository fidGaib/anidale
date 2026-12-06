-- +goose Up
-- Жалобы не только на посты: на пользователя, комментарий, комментарий к серии, личное сообщение,
-- сообщество. Жалобы на посты остаются в "PostReport" (их очередь и разбор уже есть).
-- excerpt — что видел жалующийся в момент жалобы (текст обрезан): объект могут изменить или удалить,
-- а администратору нужно понять, о чём речь. authorId — на кого жалоба (автор объекта).
CREATE TABLE "Report" (
  id           SERIAL PRIMARY KEY,
  "targetType" text         NOT NULL CHECK ("targetType" IN ('user', 'comment', 'episodeComment', 'message', 'community')),
  "targetId"   integer      NOT NULL,
  "authorId"   integer      REFERENCES "User"(id) ON DELETE SET NULL ON UPDATE CASCADE,
  "userId"     integer      NOT NULL REFERENCES "User"(id) ON DELETE CASCADE ON UPDATE CASCADE,
  reason       text         NOT NULL,
  excerpt      text         NOT NULL DEFAULT '',
  date         timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
  "resolvedAt" timestamp(3),
  resolution   text,
  UNIQUE ("targetType", "targetId", "userId")
);
CREATE INDEX "Report_open_idx" ON "Report" ("targetType", "targetId") WHERE "resolvedAt" IS NULL;

-- Блокировка аккаунта администратором: bannedAt задан — заблокирован; bannedUntil пусто — навсегда.
ALTER TABLE "User"
  ADD COLUMN "bannedAt"    timestamp(3),
  ADD COLUMN "bannedUntil" timestamp(3),
  ADD COLUMN "banReason"   text;

-- +goose Down
ALTER TABLE "User" DROP COLUMN "bannedAt", DROP COLUMN "bannedUntil", DROP COLUMN "banReason";
DROP TABLE "Report";
