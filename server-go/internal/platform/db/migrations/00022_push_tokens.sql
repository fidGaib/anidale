-- +goose Up
-- Токены устройств для push-уведомлений (Firebase Cloud Messaging): один телефон — один токен.
CREATE TABLE "PushToken" (
  token       text        PRIMARY KEY,
  "userId"    integer     NOT NULL REFERENCES "User"(id) ON DELETE CASCADE ON UPDATE CASCADE,
  platform    text        NOT NULL DEFAULT 'android',
  "createdAt" timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
  "updatedAt" timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc')
);
CREATE INDEX "PushToken_userId_idx" ON "PushToken" ("userId");

-- +goose Down
DROP TABLE "PushToken";
