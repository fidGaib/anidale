-- +goose Up
-- Картинки без сжатия: исходный файл лежит рядом с webp-вариантами (<medium>-orig.<формат>)
-- и открывается по клику. width и height — размер исходника, чтобы показать «4K» и пропорции до загрузки.
ALTER TABLE "PostImage"
    ADD COLUMN "original"     TEXT    NOT NULL DEFAULT '',
    ADD COLUMN "originalSize" INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN "width"        INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN "height"       INTEGER NOT NULL DEFAULT 0;

ALTER TABLE "Attachment"
    ADD COLUMN "original"     TEXT    NOT NULL DEFAULT '',
    ADD COLUMN "originalSize" INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN "width"        INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN "height"       INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE "PostImage" DROP COLUMN "original", DROP COLUMN "originalSize", DROP COLUMN "width", DROP COLUMN "height";
ALTER TABLE "Attachment" DROP COLUMN "original", DROP COLUMN "originalSize", DROP COLUMN "width", DROP COLUMN "height";
