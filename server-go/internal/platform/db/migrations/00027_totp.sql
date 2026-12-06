-- +goose Up
-- Двухфакторный вход (TOTP, RFC 6238). Секрет хранится зашифрованным (platform/seal, область totp:<id>).
-- totpPending — секрет, который ещё не подтверждён кодом; totpLastStep — последний принятый шаг
-- (30 с): один и тот же код дважды не принимается.
ALTER TABLE "User"
  ADD COLUMN "totpSecret"    bytea,
  ADD COLUMN "totpPending"   bytea,
  ADD COLUMN "totpEnabledAt" timestamp(3),
  ADD COLUMN "totpLastStep"  bigint NOT NULL DEFAULT 0;

-- Одноразовые коды восстановления: хранится только SHA-256.
CREATE TABLE "TotpRecovery" (
  id         SERIAL PRIMARY KEY,
  "userId"   integer NOT NULL REFERENCES "User"(id) ON DELETE CASCADE ON UPDATE CASCADE,
  "codeHash" bytea   NOT NULL,
  "usedAt"   timestamp(3)
);
CREATE INDEX "TotpRecovery_userId_idx" ON "TotpRecovery" ("userId");

-- +goose Down
DROP TABLE "TotpRecovery";
ALTER TABLE "User" DROP COLUMN "totpSecret", DROP COLUMN "totpPending", DROP COLUMN "totpEnabledAt", DROP COLUMN "totpLastStep";
