-- +goose Up
-- Web push (браузеры): пара ключей VAPID сайта создаётся при первом запуске. Подписки браузеров
-- хранятся в "PushToken" с platform = 'web' (token — JSON подписки: endpoint и ключи).
CREATE TABLE "WebPushKey" (
  id           integer PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  "publicKey"  text NOT NULL,
  "privateKey" text NOT NULL
);

-- +goose Down
DROP TABLE "WebPushKey";
DELETE FROM "PushToken" WHERE platform = 'web';
