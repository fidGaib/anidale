-- +goose Up
-- Согласие на обработку персональных данных (152-ФЗ): когда дано и на какую редакцию документа.
-- У зарегистрированных раньше — NULL: согласие у них не спрашивали.
ALTER TABLE "User" ADD COLUMN "privacyConsentAt" timestamptz;
ALTER TABLE "User" ADD COLUMN "privacyConsentVersion" text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "User" DROP COLUMN "privacyConsentVersion";
ALTER TABLE "User" DROP COLUMN "privacyConsentAt";
