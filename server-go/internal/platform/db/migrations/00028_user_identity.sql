-- +goose Up
-- Вход через ВКонтакте и Telegram: внешний аккаунт (provider, providerId) привязан к пользователю.
-- У пользователя, созданного через соцсеть, пароля нет (pass = ''), а без почты от соцсети
-- email служебный — в зоне .invalid, письма на него не отправляются.
CREATE TABLE "UserIdentity" (
  provider     text         NOT NULL CHECK (provider IN ('vk', 'telegram')),
  "providerId" text         NOT NULL,
  "userId"     integer      NOT NULL REFERENCES "User"(id) ON DELETE CASCADE ON UPDATE CASCADE,
  name         text         NOT NULL DEFAULT '',
  "createdAt"  timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
  PRIMARY KEY (provider, "providerId"),
  UNIQUE ("userId", provider)
);

-- +goose Down
DROP TABLE "UserIdentity";
