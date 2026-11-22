-- +goose Up
-- «Где смотреть»: ссылки релиза на легальные площадки (онлайн-кинотеатры, официальные каналы),
-- в том числе партнёрские. Порядок задаёт админка (position).
CREATE TABLE "AnimeWatchLink" (
  id          serial PRIMARY KEY,
  "releaseId" integer NOT NULL REFERENCES "AnimeRelease"(id) ON DELETE CASCADE,
  title       text    NOT NULL,
  url         text    NOT NULL,
  position    integer NOT NULL DEFAULT 0
);
CREATE INDEX "AnimeWatchLink_releaseId_idx" ON "AnimeWatchLink" ("releaseId", position);

-- +goose Down
DROP TABLE "AnimeWatchLink";
