-- +goose Up
-- Активные сеансы: с какого устройства вошли, откуда и когда последний раз заходили.
-- Полный адрес хранится, наружу отдаётся только замаскированный.
ALTER TABLE "Token"
  ADD COLUMN "userAgent"  text NOT NULL DEFAULT '',
  ADD COLUMN "ip"         text NOT NULL DEFAULT '',
  ADD COLUMN "lastUsedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP;

-- Удаление аккаунта: сначала заявка (deletionRequestedAt) — 7 дней удаление можно отменить, войдя снова;
-- потом данные стираются, а строка пользователя остаётся обезличенной (deletedAt): чужие диалоги
-- и комментарии ссылаются на неё и показывают «Удалённый пользователь».
ALTER TABLE "User"
  ADD COLUMN "deletionRequestedAt" TIMESTAMP(3),
  ADD COLUMN "deletedAt"           TIMESTAMP(3);
CREATE INDEX "User_deletionRequestedAt_idx" ON "User" ("deletionRequestedAt") WHERE "deletionRequestedAt" IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS "User_deletionRequestedAt_idx";
ALTER TABLE "User" DROP COLUMN "deletedAt", DROP COLUMN "deletionRequestedAt";
ALTER TABLE "Token" DROP COLUMN "lastUsedAt", DROP COLUMN "ip", DROP COLUMN "userAgent";
