-- +goose Up
-- Видео пользователей тоже нарезаются в HLS: лестница AV1 1080/720/480, в плеере можно выбрать качество.
-- file остаётся запасным mp4 (H.264) для браузеров без AV1. Уже сжатые видео нарезаются заново в фоне,
-- после серий аниме: очередь берёт их по одному, как обычно.
ALTER TABLE "Video" ADD COLUMN "hls" TEXT NOT NULL DEFAULT '';
UPDATE "Video" SET transcode = 'pending' WHERE transcode = 'done';

-- +goose Down
ALTER TABLE "Video" DROP COLUMN "hls";
