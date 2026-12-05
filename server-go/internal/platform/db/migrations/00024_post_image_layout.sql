-- +goose Up
-- Как показывать картинки записи: slider — по одной, листаются свайпом; grid — сеткой, как во ВКонтакте.
-- Старые записи остаются слайдером: так они и выглядели.
ALTER TABLE "Post"
    ADD COLUMN "imageLayout" TEXT NOT NULL DEFAULT 'slider';

ALTER TABLE "Post"
    ADD CONSTRAINT "Post_imageLayout_check" CHECK ("imageLayout" IN ('slider', 'grid'));

-- +goose Down
ALTER TABLE "Post" DROP COLUMN "imageLayout";
