-- +goose Up
-- Настройки уведомлений: какие виды пользователь выключил. Хранятся только выключенные,
-- поэтому по умолчанию всё включено и у существующих пользователей ничего не меняется,
-- а новый вид уведомлений появляется сразу включённым без миграции.
CREATE TABLE "NotificationMute" (
  "userId" integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE ON UPDATE CASCADE,
  type     text    NOT NULL,
  PRIMARY KEY ("userId", type)
);

-- +goose Down
DROP TABLE "NotificationMute";
