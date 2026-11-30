-- +goose Up
-- Личный чёрный список и настройки приватности (модуль internal/privacy).
-- Заблокированный не пишет в личку, не комментирует и не лайкает записи, не подписывается
-- и видит вместо страницы заглушку. Блокировка разрывает подписки в обе стороны.
CREATE TABLE "UserBlock" (
  "userId"    integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE,
  "blockedId" integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE,
  "createdAt" timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
  PRIMARY KEY ("userId", "blockedId"),
  CHECK ("userId" <> "blockedId")
);
CREATE INDEX "UserBlock_blockedId_idx" ON "UserBlock" ("blockedId");

-- Строки нет — всё открыто (как у всех до этой миграции).
-- profile: кто видит страницу и записи; friends: кто видит список друзей и подписок;
-- messages: кто пишет в личку; comments: кто комментирует записи; showOnline: показывать «в сети».
CREATE TABLE "UserPrivacy" (
  "userId"     integer PRIMARY KEY REFERENCES "User"(id) ON DELETE CASCADE,
  profile      text NOT NULL DEFAULT 'all' CHECK (profile IN ('all', 'friends')),
  friends      text NOT NULL DEFAULT 'all' CHECK (friends IN ('all', 'friends', 'nobody')),
  messages     text NOT NULL DEFAULT 'all' CHECK (messages IN ('all', 'friends', 'nobody')),
  comments     text NOT NULL DEFAULT 'all' CHECK (comments IN ('all', 'friends', 'nobody')),
  "showOnline" boolean NOT NULL DEFAULT true,
  "updatedAt"  timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc')
);

-- +goose Down
DROP TABLE "UserPrivacy";
DROP TABLE "UserBlock";
