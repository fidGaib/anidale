-- Очередь сжатия видео. Отдельной таблицы нет: у серии и у видео есть поле transcode
-- (pending → processing → done | failed). Новая загрузка получает pending по умолчанию.

-- После падения или перезапуска часть видео осталась «в работе» — возвращаем их в очередь.
-- name: ResetEpisodes :exec
UPDATE "AnimeEpisode" SET transcode = 'pending' WHERE transcode = 'processing';

-- name: ResetVideos :exec
UPDATE "Video" SET transcode = 'pending' WHERE transcode = 'processing';

-- Серии идут первыми: их смотрят больше всего. Сначала первые эпизоды всех релизов, потом вторые и т. д.:
-- после большой загрузки каждый сериал быстро начинает открываться с HLS, а не ждёт своей очереди целиком.
-- name: NextEpisode :one
-- Номер считается от первой серии релиза: у сезона, загруженного с 15-й серии, она тоже идёт в первом круге.
SELECT e.id, e.video, e."videoAv1", e.hls FROM "AnimeEpisode" e
WHERE e.transcode = 'pending' AND e.video <> ''
ORDER BY e.number - (SELECT min(f.number) FROM "AnimeEpisode" f WHERE f."releaseId" = e."releaseId"), e.id DESC
LIMIT 1;

-- name: ClaimEpisode :execrows
UPDATE "AnimeEpisode" SET transcode = 'processing' WHERE id = $1 AND video = $2 AND transcode = 'pending';

-- Серию могли удалить или заменить видео, пока шло сжатие: тогда обновится 0 строк.
-- name: FinishEpisode :execrows
UPDATE "AnimeEpisode" SET video = sqlc.arg(compat)::text, "videoAv1" = sqlc.arg(av1)::text, hls = sqlc.arg(hls)::text,
  transcode = 'done'
WHERE id = sqlc.arg(id)::int AND video = sqlc.arg(source)::text AND transcode = 'processing';

-- name: FailEpisode :exec
UPDATE "AnimeEpisode" SET transcode = sqlc.arg(state)::text
WHERE id = sqlc.arg(id)::int AND video = sqlc.arg(source)::text AND transcode = 'processing';

-- Видео пользователей сжимаются по файлу: один файл бывает прикреплён к нескольким записям копиями.
-- name: NextVideo :one
SELECT file, "fileAv1", hls FROM "Video" WHERE transcode = 'pending' ORDER BY id DESC LIMIT 1;

-- name: ClaimVideo :execrows
UPDATE "Video" SET transcode = 'processing' WHERE file = $1 AND transcode = 'pending';

-- Без условия на transcode: копия записи, созданная во время сжатия, тоже получает результат.
-- name: FinishVideo :execrows
UPDATE "Video" SET file = sqlc.arg(compat)::text, "fileAv1" = sqlc.arg(av1)::text, hls = sqlc.arg(hls)::text, transcode = 'done',
  size = CASE WHEN sqlc.arg(compat)::text = sqlc.arg(source)::text THEN size ELSE sqlc.arg(compat_size)::int END,
  type = CASE WHEN sqlc.arg(compat)::text = sqlc.arg(source)::text THEN type ELSE 'video/mp4' END
WHERE file = sqlc.arg(source)::text;

-- name: FailVideo :exec
UPDATE "Video" SET transcode = sqlc.arg(state)::text WHERE file = sqlc.arg(source)::text AND transcode = 'processing';

-- Исходник заменён сжатым файлом: хеш загрузки теперь ведёт к сжатому (см. platform/filehash),
-- и тот же ролик, загруженный ещё раз, получит готовый результат.
-- name: MoveFileHash :exec
UPDATE "FileHash" SET file = sqlc.arg(to_file)::text WHERE file = sqlc.arg(from_file)::text;
