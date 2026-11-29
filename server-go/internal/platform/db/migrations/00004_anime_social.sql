-- +goose Up
-- Списки и оценки: одна запись на пользователя и релиз. status — watching, planned, completed или dropped;
-- score — оценка 1–10, NULL — не оценивал. Оценить можно и без статуса, поэтому status может быть пустым.
CREATE TABLE "AnimeListEntry" (
    "userId"    INTEGER NOT NULL REFERENCES "User"("id") ON DELETE CASCADE,
    "releaseId" INTEGER NOT NULL REFERENCES "AnimeRelease"("id") ON DELETE CASCADE,
    "status"    TEXT NOT NULL DEFAULT '' CHECK ("status" IN ('', 'watching', 'planned', 'completed', 'dropped')),
    "score"     SMALLINT CHECK ("score" BETWEEN 1 AND 10),
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY ("userId", "releaseId")
);
CREATE INDEX "AnimeListEntry_releaseId_idx" ON "AnimeListEntry"("releaseId");
CREATE INDEX "AnimeListEntry_userId_status_idx" ON "AnimeListEntry"("userId", "status", "updatedAt");

-- Уведомление о новой серии ссылается на релиз и серию
ALTER TABLE "Notification"
    ADD COLUMN "releaseId" INTEGER REFERENCES "AnimeRelease"("id") ON DELETE CASCADE,
    ADD COLUMN "episodeId" INTEGER REFERENCES "AnimeEpisode"("id") ON DELETE CASCADE;

-- Комментарии под серией
CREATE TABLE "AnimeEpisodeComment" (
    "id"        SERIAL PRIMARY KEY,
    "episodeId" INTEGER NOT NULL REFERENCES "AnimeEpisode"("id") ON DELETE CASCADE,
    "userId"    INTEGER NOT NULL REFERENCES "User"("id") ON DELETE CASCADE,
    "text"      TEXT NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX "AnimeEpisodeComment_episodeId_id_idx" ON "AnimeEpisodeComment"("episodeId", "id");

-- Опенинг и эндинг серии в секундах; конец не больше начала — отметки нет
ALTER TABLE "AnimeEpisode"
    ADD COLUMN "openingStart" DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN "openingEnd"   DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN "endingStart"  DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN "endingEnd"    DOUBLE PRECISION NOT NULL DEFAULT 0;

-- Модерация жалоб: разобранная жалоба получает дату и решение (dismissed — оставить, removed — пост удалён)
ALTER TABLE "PostReport"
    ADD COLUMN "resolvedAt" TIMESTAMP(3),
    ADD COLUMN "resolution" TEXT NOT NULL DEFAULT '';
CREATE INDEX "PostReport_open_idx" ON "PostReport"("postId") WHERE "resolvedAt" IS NULL;

-- +goose Down
DROP INDEX "PostReport_open_idx";
ALTER TABLE "PostReport" DROP COLUMN "resolvedAt", DROP COLUMN "resolution";
ALTER TABLE "AnimeEpisode" DROP COLUMN "openingStart", DROP COLUMN "openingEnd",
    DROP COLUMN "endingStart", DROP COLUMN "endingEnd";
DROP TABLE "AnimeEpisodeComment";
ALTER TABLE "Notification" DROP COLUMN "releaseId", DROP COLUMN "episodeId";
DROP TABLE "AnimeListEntry";
