-- +goose Up
-- HLS серии: каталог с плейлистами master.m3u8 (H.264) и av1.m3u8. Пусто — ещё не нарезана.
ALTER TABLE "AnimeEpisode" ADD COLUMN "hls" TEXT NOT NULL DEFAULT '';

-- Уже сжатые серии снова встают в очередь: из них нарезается HLS, а отдельный файл AV1 удаляется.
UPDATE "AnimeEpisode" SET transcode = 'pending' WHERE video <> '' AND transcode = 'done';

-- +goose Down
ALTER TABLE "AnimeEpisode" DROP COLUMN "hls";
