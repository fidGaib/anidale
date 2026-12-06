-- +goose Up
-- Рецензии на аниме: одна на пользователя и релиз, с оценкой 1–10 и отметкой «спойлер».
-- Оценка рецензии ставится и в список пользователя ("AnimeListEntry".score) — средняя оценка релиза одна.
CREATE TABLE "AnimeReview" (
    "id"        SERIAL PRIMARY KEY,
    "releaseId" INTEGER NOT NULL REFERENCES "AnimeRelease"("id") ON DELETE CASCADE,
    "userId"    INTEGER NOT NULL REFERENCES "User"("id") ON DELETE CASCADE,
    "score"     SMALLINT NOT NULL CHECK ("score" BETWEEN 1 AND 10),
    "text"      TEXT NOT NULL,
    "spoiler"   BOOLEAN NOT NULL DEFAULT false,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
    "updatedAt" TIMESTAMP(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
    UNIQUE ("releaseId", "userId")
);
CREATE INDEX "AnimeReview_releaseId_createdAt_idx" ON "AnimeReview"("releaseId", "createdAt" DESC);
CREATE INDEX "AnimeReview_userId_idx" ON "AnimeReview"("userId");

-- «Полезная рецензия»
CREATE TABLE "AnimeReviewLike" (
    "reviewId"  INTEGER NOT NULL REFERENCES "AnimeReview"("id") ON DELETE CASCADE,
    "userId"    INTEGER NOT NULL REFERENCES "User"("id") ON DELETE CASCADE,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
    PRIMARY KEY ("reviewId", "userId")
);

-- Жалобы и ИИ-модерация рецензий
ALTER TABLE "Report" DROP CONSTRAINT "Report_targetType_check",
    ADD CONSTRAINT "Report_targetType_check"
    CHECK ("targetType" IN ('user', 'comment', 'episodeComment', 'message', 'community', 'review'));
ALTER TABLE "AiCheck" DROP CONSTRAINT "AiCheck_targetType_check",
    ADD CONSTRAINT "AiCheck_targetType_check" CHECK ("targetType" IN ('post', 'comment', 'episodeComment', 'review'));
CREATE TRIGGER "AnimeReview_ai_insert" AFTER INSERT ON "AnimeReview"
  FOR EACH ROW EXECUTE FUNCTION ai_check_enqueue('review');
CREATE TRIGGER "AnimeReview_ai_update" AFTER UPDATE OF text ON "AnimeReview"
  FOR EACH ROW WHEN (OLD.text IS DISTINCT FROM NEW.text) EXECUTE FUNCTION ai_check_enqueue('review');

-- +goose Down
DROP TRIGGER "AnimeReview_ai_update" ON "AnimeReview";
DROP TRIGGER "AnimeReview_ai_insert" ON "AnimeReview";
DELETE FROM "AiCheck" WHERE "targetType" = 'review';
DELETE FROM "Report" WHERE "targetType" = 'review';
ALTER TABLE "AiCheck" DROP CONSTRAINT "AiCheck_targetType_check",
    ADD CONSTRAINT "AiCheck_targetType_check" CHECK ("targetType" IN ('post', 'comment', 'episodeComment'));
ALTER TABLE "Report" DROP CONSTRAINT "Report_targetType_check",
    ADD CONSTRAINT "Report_targetType_check"
    CHECK ("targetType" IN ('user', 'comment', 'episodeComment', 'message', 'community'));
DROP TABLE "AnimeReviewLike";
DROP TABLE "AnimeReview";
