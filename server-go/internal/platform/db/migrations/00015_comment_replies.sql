-- +goose Up
-- Ответы на комментарии и правка, как во ВКонтакте: один уровень вложенности.
-- "rootId" — корневой комментарий ветки (у корневых NULL), "parentId" — комментарий, на который
-- ответили (может быть и ответом в той же ветке), "replyToUserId" — адресат («имя → имя»).
-- Корневой комментарий с ответами при удалении не стирается, а помечается deleted: ответы остаются
-- под «Комментарий удалён». Когда в ветке не остаётся ответов, помеченный корень удаляется совсем.
ALTER TABLE "Comment"
  ADD COLUMN "rootId"        INTEGER REFERENCES "Comment"(id) ON DELETE CASCADE,
  ADD COLUMN "parentId"      INTEGER REFERENCES "Comment"(id) ON DELETE SET NULL,
  ADD COLUMN "replyToUserId" INTEGER REFERENCES "User"(id) ON DELETE SET NULL,
  ADD COLUMN "editedAt"      TIMESTAMP(3),
  ADD COLUMN deleted         BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX "Comment_rootId_id_idx" ON "Comment" ("rootId", id) WHERE "rootId" IS NOT NULL;
CREATE INDEX "Comment_parentId_idx" ON "Comment" ("parentId") WHERE "parentId" IS NOT NULL;

-- +goose Down
DROP INDEX "Comment_parentId_idx";
DROP INDEX "Comment_rootId_id_idx";
-- ответы становятся обычными комментариями, помеченные удалёнными корни исчезают
UPDATE "Comment" SET "rootId" = NULL, "parentId" = NULL;
DELETE FROM "Comment" WHERE deleted;
ALTER TABLE "Comment"
  DROP COLUMN deleted,
  DROP COLUMN "editedAt",
  DROP COLUMN "replyToUserId",
  DROP COLUMN "parentId",
  DROP COLUMN "rootId";
