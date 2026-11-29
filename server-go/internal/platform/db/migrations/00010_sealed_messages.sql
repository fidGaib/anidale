-- +goose Up
-- Шифрование личных сообщений на сервере (internal/platform/seal): текст сообщения и имя вложения
-- хранятся зашифрованными (AES-256-GCM, ключ MESSAGE_KEY вне базы), открытые колонки остаются пустыми.
-- Старые строки сервер дошифровывает сам при запуске (message.SealLegacy).
ALTER TABLE "Message" ADD COLUMN "textSealed" bytea;
ALTER TABLE "Attachment" ADD COLUMN "nameSealed" bytea;

-- +goose Down
-- Расшифровать можно только сервером (ключ вне базы): перед откатом зашифрованные тексты будут потеряны.
ALTER TABLE "Attachment" DROP COLUMN "nameSealed";
ALTER TABLE "Message" DROP COLUMN "textSealed";
