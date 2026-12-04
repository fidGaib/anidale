-- +goose Up
-- Метаданные из внешнего каталога: оценка, источник и его страница.
-- sourceId — ключ вида mal:123 или anilist:456; по нему импорт находит уже заведённый релиз
-- и обновляет его, а не создаёт дубль. Ключ один на тайтл, поэтому смена источника не плодит копии.
ALTER TABLE "AnimeRelease"
    ADD COLUMN "score"     DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN "source"    TEXT             NOT NULL DEFAULT '',
    ADD COLUMN "sourceId"  TEXT             NOT NULL DEFAULT '',
    ADD COLUMN "sourceUrl" TEXT             NOT NULL DEFAULT '';

ALTER TABLE "AnimeRelease"
    ADD CONSTRAINT "AnimeRelease_score_check" CHECK ("score" >= 0 AND "score" <= 10);

CREATE UNIQUE INDEX "AnimeRelease_source_key" ON "AnimeRelease" ("sourceId")
    WHERE "sourceId" <> '';

-- +goose Down
DROP INDEX "AnimeRelease_source_key";
ALTER TABLE "AnimeRelease" DROP CONSTRAINT "AnimeRelease_score_check";
ALTER TABLE "AnimeRelease"
    DROP COLUMN "sourceUrl",
    DROP COLUMN "sourceId",
    DROP COLUMN "source",
    DROP COLUMN "score";
