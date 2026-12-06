-- +goose Up
-- ИИ-модерация: новые и изменённые посты и комментарии попадают в очередь "AiCheck" (триггеры),
-- фоновая проверка (internal/aimod) отправляет текст в GigaChat и при нарушении создаёт жалобу
-- от имени системы: "userId" пустой, source = 'ai', note — объяснение модели. Решает администратор.
ALTER TABLE "PostReport"
  ALTER COLUMN "userId" DROP NOT NULL,
  ADD COLUMN source text NOT NULL DEFAULT 'user',
  ADD COLUMN note   text NOT NULL DEFAULT '';
ALTER TABLE "Report"
  ALTER COLUMN "userId" DROP NOT NULL,
  ADD COLUMN source text NOT NULL DEFAULT 'user',
  ADD COLUMN note   text NOT NULL DEFAULT '';

CREATE TABLE "AiCheck" (
  "targetType" text         NOT NULL CHECK ("targetType" IN ('post', 'comment', 'episodeComment')),
  "targetId"   integer      NOT NULL,
  "queuedAt"   timestamp(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
  attempts     integer      NOT NULL DEFAULT 0,
  PRIMARY KEY ("targetType", "targetId")
);

-- +goose StatementBegin
CREATE FUNCTION ai_check_enqueue() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO "AiCheck" ("targetType", "targetId") VALUES (TG_ARGV[0], NEW.id)
  ON CONFLICT ("targetType", "targetId") DO UPDATE SET "queuedAt" = EXCLUDED."queuedAt", attempts = 0;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER "Post_ai_insert" AFTER INSERT ON "Post"
  FOR EACH ROW EXECUTE FUNCTION ai_check_enqueue('post');
CREATE TRIGGER "Post_ai_update" AFTER UPDATE OF description ON "Post"
  FOR EACH ROW WHEN (OLD.description IS DISTINCT FROM NEW.description) EXECUTE FUNCTION ai_check_enqueue('post');
CREATE TRIGGER "Comment_ai_insert" AFTER INSERT ON "Comment"
  FOR EACH ROW EXECUTE FUNCTION ai_check_enqueue('comment');
CREATE TRIGGER "Comment_ai_update" AFTER UPDATE OF text ON "Comment"
  FOR EACH ROW WHEN (OLD.text IS DISTINCT FROM NEW.text) EXECUTE FUNCTION ai_check_enqueue('comment');
CREATE TRIGGER "AnimeEpisodeComment_ai_insert" AFTER INSERT ON "AnimeEpisodeComment"
  FOR EACH ROW EXECUTE FUNCTION ai_check_enqueue('episodeComment');

-- +goose Down
DROP TRIGGER "AnimeEpisodeComment_ai_insert" ON "AnimeEpisodeComment";
DROP TRIGGER "Comment_ai_update" ON "Comment";
DROP TRIGGER "Comment_ai_insert" ON "Comment";
DROP TRIGGER "Post_ai_update" ON "Post";
DROP TRIGGER "Post_ai_insert" ON "Post";
DROP FUNCTION ai_check_enqueue();
DROP TABLE "AiCheck";
DELETE FROM "Report" WHERE "userId" IS NULL;
DELETE FROM "PostReport" WHERE "userId" IS NULL;
ALTER TABLE "Report" DROP COLUMN source, DROP COLUMN note, ALTER COLUMN "userId" SET NOT NULL;
ALTER TABLE "PostReport" DROP COLUMN source, DROP COLUMN note, ALTER COLUMN "userId" SET NOT NULL;
