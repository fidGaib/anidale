-- Запросы каталога аниме. После правки: sqlc generate (код — в animedb).
-- Связь релизов и жанров — служебная таблица Prisma "_AnimeReleaseGenres": "A" — жанр, "B" — релиз.

-- ---------- Дополнения к карточкам релизов ----------

-- name: ReleaseGenres :many
SELECT rg."B" AS release_id, g.id, g.name
FROM "_AnimeReleaseGenres" rg JOIN "AnimeGenre" g ON g.id = rg."A"
WHERE rg."B" = ANY(sqlc.arg(release_ids)::int[])
ORDER BY g.name;

-- Последняя серия и число серий у каждого релиза одним запросом.
-- name: ReleaseEpisodeStats :many
SELECT DISTINCT ON (e."releaseId") sqlc.embed(e),
       (count(*) OVER (PARTITION BY e."releaseId"))::int AS episodes_count
FROM "AnimeEpisode" e
WHERE e."releaseId" = ANY(sqlc.arg(release_ids)::int[])
ORDER BY e."releaseId", e.number DESC;

-- ---------- Главная ----------

-- name: LatestEpisodes :many
SELECT sqlc.embed(e), sqlc.embed(r)
FROM "AnimeEpisode" e JOIN "AnimeRelease" r ON r.id = e."releaseId"
WHERE r."isPublished"
  AND (NOT sqlc.arg(with_video)::boolean OR (e.video <> '' AND e.preview <> ''))
ORDER BY e."publishedAt" DESC, e.id DESC
LIMIT sqlc.arg(take)::int;

-- name: ScheduleBetween :many
SELECT sqlc.embed(s), sqlc.embed(r)
FROM "AnimeScheduleEntry" s JOIN "AnimeRelease" r ON r.id = s."releaseId"
WHERE r."isPublished" AND s."airAt" BETWEEN sqlc.arg(from_at) AND sqlc.arg(to_at)
ORDER BY s."airAt";

-- Жанры, в которых есть опубликованные релизы; poster — постер самого свежего из них.
-- name: PublishedGenres :many
SELECT g.id, g.name,
       (SELECT count(*) FROM "_AnimeReleaseGenres" rg WHERE rg."A" = g.id)::int AS releases_count,
       COALESCE((SELECT r.poster FROM "_AnimeReleaseGenres" rg JOIN "AnimeRelease" r ON r.id = rg."B"
                 WHERE rg."A" = g.id AND r."isPublished" AND r.poster <> ''
                 ORDER BY r.year DESC, r.id DESC LIMIT 1), '')::text AS poster
FROM "AnimeGenre" g
WHERE EXISTS (SELECT 1 FROM "_AnimeReleaseGenres" rg JOIN "AnimeRelease" r ON r.id = rg."B"
              WHERE rg."A" = g.id AND r."isPublished")
ORDER BY g.name;

-- name: Franchises :many
SELECT r.franchise AS name,
       (array_agg(r.poster ORDER BY r.year DESC, r.id DESC))[1]::text AS poster,
       min(r.year)::int AS first_year,
       max(r.year)::int AS last_year,
       count(*)::int AS releases_count,
       (SELECT count(*) FROM "AnimeEpisode" e WHERE e."releaseId" = ANY (array_agg(r.id)))::int AS episodes_count
FROM "AnimeRelease" r
WHERE r."isPublished" AND r.franchise <> ''
GROUP BY r.franchise
ORDER BY r.franchise;

-- ---------- Релиз ----------

-- name: Release :one
SELECT * FROM "AnimeRelease" WHERE id = $1;

-- name: ReleaseBySourceID :one
SELECT * FROM "AnimeRelease" WHERE "sourceId" = $1 LIMIT 1;

-- name: ReleaseEpisodes :many
SELECT * FROM "AnimeEpisode" WHERE "releaseId" = $1 ORDER BY number DESC;

-- name: ReleaseSchedule :many
SELECT * FROM "AnimeScheduleEntry" WHERE "releaseId" = $1 ORDER BY "airAt";

-- ---------- Каталог ----------
-- Пустой фильтр (NULL или пустая строка) не ограничивает выборку.

-- name: Catalog :many
SELECT r.* FROM "AnimeRelease" r
WHERE r."isPublished"
  AND (sqlc.arg(franchise)::text = '' OR r.franchise = sqlc.arg(franchise)::text)
  AND (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN r.id = ANY(sqlc.arg(hits)::int[])
       ELSE r.title ILIKE '%' || sqlc.arg(search)::text || '%' OR r."originalTitle" ILIKE '%' || sqlc.arg(search)::text || '%' END)
  AND (sqlc.narg(genre_id)::int IS NULL OR EXISTS (
        SELECT 1 FROM "_AnimeReleaseGenres" rg WHERE rg."B" = r.id AND rg."A" = sqlc.narg(genre_id)::int))
  AND (sqlc.narg(year)::int IS NULL OR r.year = sqlc.narg(year)::int)
  AND (sqlc.arg(type)::text = '' OR r.type = sqlc.arg(type)::text)
  AND (sqlc.arg(status)::text = '' OR r.status = sqlc.arg(status)::text)
ORDER BY
  CASE WHEN sqlc.arg(by_title)::boolean THEN r.title END ASC,
  CASE WHEN sqlc.arg(by_title)::boolean THEN r.id END ASC,
  r.year DESC, r.id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: CatalogCount :one
SELECT count(*)::int FROM "AnimeRelease" r
WHERE r."isPublished"
  AND (sqlc.arg(franchise)::text = '' OR r.franchise = sqlc.arg(franchise)::text)
  AND (sqlc.arg(search)::text = '' OR CASE WHEN sqlc.arg(indexed)::boolean THEN r.id = ANY(sqlc.arg(hits)::int[])
       ELSE r.title ILIKE '%' || sqlc.arg(search)::text || '%' OR r."originalTitle" ILIKE '%' || sqlc.arg(search)::text || '%' END)
  AND (sqlc.narg(genre_id)::int IS NULL OR EXISTS (
        SELECT 1 FROM "_AnimeReleaseGenres" rg WHERE rg."B" = r.id AND rg."A" = sqlc.narg(genre_id)::int))
  AND (sqlc.narg(year)::int IS NULL OR r.year = sqlc.narg(year)::int)
  AND (sqlc.arg(type)::text = '' OR r.type = sqlc.arg(type)::text)
  AND (sqlc.arg(status)::text = '' OR r.status = sqlc.arg(status)::text);

-- name: CatalogYears :many
SELECT DISTINCT year FROM "AnimeRelease" WHERE "isPublished" ORDER BY year DESC;

-- ---------- Прогресс просмотра ----------

-- name: ContinueWatching :many
SELECT sqlc.embed(p), sqlc.embed(r), sqlc.embed(e)
FROM "AnimeWatchProgress" p
JOIN "AnimeRelease" r ON r.id = p."releaseId"
JOIN "AnimeEpisode" e ON e.id = p."episodeId"
WHERE p."userId" = $1 AND r."isPublished"
ORDER BY p."updatedAt" DESC
LIMIT sqlc.arg(take)::int;

-- name: WatchProgress :one
SELECT sqlc.embed(p), sqlc.embed(r), sqlc.embed(e)
FROM "AnimeWatchProgress" p
JOIN "AnimeRelease" r ON r.id = p."releaseId"
JOIN "AnimeEpisode" e ON e.id = p."episodeId"
WHERE p."userId" = $1 AND p."releaseId" = $2;

-- name: EpisodeInRelease :one
SELECT EXISTS (SELECT 1 FROM "AnimeEpisode" WHERE id = $1 AND "releaseId" = $2);

-- name: UpsertWatchProgress :exec
INSERT INTO "AnimeWatchProgress" ("userId", "releaseId", "episodeId", position, duration, completed, "updatedAt")
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT ("userId", "releaseId") DO UPDATE SET
  "episodeId" = EXCLUDED."episodeId",
  position    = EXCLUDED.position,
  duration    = EXCLUDED.duration,
  completed   = EXCLUDED.completed,
  "updatedAt" = EXCLUDED."updatedAt";

-- ---------- Админка: релизы и жанры ----------

-- name: AdminReleases :many
SELECT * FROM "AnimeRelease"
WHERE sqlc.arg(search)::text = '' OR title ILIKE '%' || sqlc.arg(search)::text || '%'
   OR "originalTitle" ILIKE '%' || sqlc.arg(search)::text || '%'
ORDER BY "updatedAt" DESC, id DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: AllGenres :many
SELECT g.id, g.name, (SELECT count(*) FROM "_AnimeReleaseGenres" rg WHERE rg."A" = g.id)::int AS releases_count
FROM "AnimeGenre" g ORDER BY g.name;

-- name: GenreByName :one
SELECT id FROM "AnimeGenre" WHERE lower(name) = lower($1) LIMIT 1;

-- name: InsertGenre :one
INSERT INTO "AnimeGenre" (name) VALUES ($1) RETURNING id;

-- name: GenreUsage :one
SELECT (SELECT count(*) FROM "_AnimeReleaseGenres" WHERE "A" = $1)::int AS releases;

-- name: GenreExists :one
SELECT EXISTS (SELECT 1 FROM "AnimeGenre" WHERE id = $1);

-- name: DeleteGenre :exec
DELETE FROM "AnimeGenre" WHERE id = $1;

-- name: InsertRelease :one
INSERT INTO "AnimeRelease" (title, "originalTitle", description, year, season, type, "ageRating", status,
                            franchise, "isPublished", poster, preview, "updatedAt")
VALUES (sqlc.arg(title), sqlc.arg(original_title), sqlc.arg(description), sqlc.arg(year), sqlc.arg(season),
        sqlc.arg(type), sqlc.arg(age_rating), sqlc.arg(status), sqlc.arg(franchise), sqlc.arg(is_published),
        sqlc.arg(poster), sqlc.arg(preview), sqlc.arg(updated_at))
RETURNING *;

-- Постер и превью меняются, только если передали новые (NULL — оставить).
-- name: UpdateRelease :one
UPDATE "AnimeRelease" SET
  title = sqlc.arg(title), "originalTitle" = sqlc.arg(original_title), description = sqlc.arg(description),
  year = sqlc.arg(year), season = sqlc.arg(season), type = sqlc.arg(type), "ageRating" = sqlc.arg(age_rating),
  status = sqlc.arg(status), franchise = sqlc.arg(franchise), "isPublished" = sqlc.arg(is_published),
  poster = COALESCE(sqlc.narg(poster), poster), preview = COALESCE(sqlc.narg(preview), preview),
  "updatedAt" = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id)
RETURNING *;

-- Импорт из внешнего каталога: источник, ссылка и оценка пишутся только здесь,
-- чтобы правка релиза в админке их не затирала.
-- name: InsertImportedRelease :one
INSERT INTO "AnimeRelease" (title, "originalTitle", description, year, season, type, "ageRating", status,
                            franchise, "isPublished", poster, preview, score, source, "sourceId", "sourceUrl",
                            "updatedAt")
VALUES (sqlc.arg(title), sqlc.arg(original_title), sqlc.arg(description), sqlc.arg(year), sqlc.arg(season),
        sqlc.arg(type), sqlc.arg(age_rating), sqlc.arg(status), sqlc.arg(franchise), sqlc.arg(is_published),
        sqlc.arg(poster), sqlc.arg(preview), sqlc.arg(score), sqlc.arg(source), sqlc.arg(source_id),
        sqlc.arg(source_url), sqlc.arg(updated_at))
RETURNING *;

-- name: UpdateImportedRelease :one
UPDATE "AnimeRelease" SET
  title = sqlc.arg(title), "originalTitle" = sqlc.arg(original_title), description = sqlc.arg(description),
  year = sqlc.arg(year), season = sqlc.arg(season), type = sqlc.arg(type), "ageRating" = sqlc.arg(age_rating),
  status = sqlc.arg(status), franchise = sqlc.arg(franchise), "isPublished" = sqlc.arg(is_published),
  poster = sqlc.arg(poster), preview = sqlc.arg(preview), score = sqlc.arg(score), source = sqlc.arg(source),
  "sourceId" = sqlc.arg(source_id), "sourceUrl" = sqlc.arg(source_url), "updatedAt" = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ClearReleaseGenres :exec
DELETE FROM "_AnimeReleaseGenres" WHERE "B" = $1;

-- name: LinkReleaseGenre :exec
INSERT INTO "_AnimeReleaseGenres" ("A", "B") VALUES (sqlc.arg(genre_id), sqlc.arg(release_id)) ON CONFLICT DO NOTHING;

-- name: ReleaseUsesImage :one
-- Превью серий лежат в той же папке, что превью релизов: одинаковая картинка — один файл.
SELECT EXISTS (
    SELECT 1 FROM "AnimeRelease" WHERE poster = sqlc.arg(image)::text OR preview = sqlc.arg(image)::text
    UNION ALL
    SELECT 1 FROM "AnimeEpisode" WHERE preview = sqlc.arg(image)::text
);

-- name: DeleteRelease :exec
DELETE FROM "AnimeRelease" WHERE id = $1;

-- ---------- Админка: серии и расписание ----------

-- name: Episode :one
SELECT * FROM "AnimeEpisode" WHERE id = $1;

-- name: EpisodeIDByNumber :one
SELECT id FROM "AnimeEpisode" WHERE "releaseId" = $1 AND number = $2;

-- name: InsertEpisode :one
INSERT INTO "AnimeEpisode" ("releaseId", number, title, description, duration, "publishedAt", video, preview)
VALUES (sqlc.arg(release_id), sqlc.arg(number), sqlc.arg(title), sqlc.arg(description), sqlc.arg(duration),
        sqlc.arg(published_at), sqlc.arg(video), sqlc.arg(preview))
RETURNING *;

-- Новое видео заново встаёт в очередь сжатия: старые AV1-копия и HLS ему не подходят.
-- name: UpdateEpisode :one
UPDATE "AnimeEpisode" SET
  "releaseId" = sqlc.arg(release_id), number = sqlc.arg(number), title = sqlc.arg(title),
  description = sqlc.arg(description), duration = sqlc.arg(duration), "publishedAt" = sqlc.arg(published_at),
  video     = COALESCE(sqlc.narg(video), video),
  "videoAv1" = CASE WHEN sqlc.narg(video)::text IS NULL THEN "videoAv1" ELSE '' END,
  hls       = CASE WHEN sqlc.narg(video)::text IS NULL THEN hls ELSE '' END,
  transcode = CASE WHEN sqlc.narg(video)::text IS NULL THEN transcode ELSE 'pending' END,
  preview   = COALESCE(sqlc.narg(preview), preview)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteEpisode :exec
DELETE FROM "AnimeEpisode" WHERE id = $1;

-- name: DeleteEpisodeSchedule :exec
DELETE FROM "AnimeScheduleEntry" WHERE "releaseId" = $1 AND "episodeNumber" = $2;

-- name: AdminSchedule :many
SELECT sqlc.embed(s), sqlc.embed(r)
FROM "AnimeScheduleEntry" s JOIN "AnimeRelease" r ON r.id = s."releaseId"
ORDER BY s."airAt"
LIMIT sqlc.arg(take)::int;

-- name: UpsertSchedule :one
INSERT INTO "AnimeScheduleEntry" ("releaseId", "episodeNumber", "airAt") VALUES ($1, $2, $3)
ON CONFLICT ("releaseId", "episodeNumber") DO UPDATE SET "airAt" = EXCLUDED."airAt"
RETURNING *;

-- name: ScheduleExists :one
SELECT EXISTS (SELECT 1 FROM "AnimeScheduleEntry" WHERE id = $1);

-- name: DeleteSchedule :exec
DELETE FROM "AnimeScheduleEntry" WHERE id = $1;

-- ---------- Списки и оценки ----------

-- name: ListEntry :one
SELECT * FROM "AnimeListEntry" WHERE "userId" = $1 AND "releaseId" = $2;

-- name: UpsertListEntry :one
INSERT INTO "AnimeListEntry" ("userId", "releaseId", status, score, "updatedAt")
VALUES (sqlc.arg(user_id), sqlc.arg(release_id), sqlc.arg(status), sqlc.narg(score), now())
ON CONFLICT ("userId", "releaseId") DO UPDATE SET
  status = EXCLUDED.status, score = EXCLUDED.score, "updatedAt" = now()
RETURNING *;

-- Начал смотреть — релиз сам попадает в «Смотрю» (или из «Запланировано» переходит туда)
-- name: MarkWatching :exec
INSERT INTO "AnimeListEntry" ("userId", "releaseId", status)
VALUES ($1, $2, 'watching')
ON CONFLICT ("userId", "releaseId") DO UPDATE SET status = 'watching', "updatedAt" = now()
WHERE "AnimeListEntry".status IN ('', 'planned');

-- name: DeleteListEntry :exec
DELETE FROM "AnimeListEntry" WHERE "userId" = $1 AND "releaseId" = $2;

-- name: ReleaseRating :one
SELECT COALESCE(AVG(score), 0)::float8 AS average, COUNT(score)::int AS votes,
       COUNT(*) FILTER (WHERE status = 'watching')::int AS watching,
       COUNT(*) FILTER (WHERE status = 'completed')::int AS completed,
       COUNT(*) FILTER (WHERE status = 'planned')::int AS planned,
       COUNT(*) FILTER (WHERE status = 'dropped')::int AS dropped
FROM "AnimeListEntry" WHERE "releaseId" = $1;

-- name: UserList :many
SELECT sqlc.embed(l), sqlc.embed(r)
FROM "AnimeListEntry" l JOIN "AnimeRelease" r ON r.id = l."releaseId"
WHERE l."userId" = sqlc.arg(user_id) AND r."isPublished"
  AND (sqlc.arg(status)::text = '' AND l.status <> '' OR l.status = sqlc.arg(status)::text)
ORDER BY l."updatedAt" DESC
LIMIT sqlc.arg(take)::int OFFSET sqlc.arg(skip)::int;

-- name: UserListCounts :one
SELECT COUNT(*) FILTER (WHERE l.status = 'watching')::int AS watching,
       COUNT(*) FILTER (WHERE l.status = 'planned')::int AS planned,
       COUNT(*) FILTER (WHERE l.status = 'completed')::int AS completed,
       COUNT(*) FILTER (WHERE l.status = 'dropped')::int AS dropped
FROM "AnimeListEntry" l JOIN "AnimeRelease" r ON r.id = l."releaseId"
WHERE l."userId" = $1 AND r."isPublished";

-- Кому сообщить о новой серии: тем, у кого релиз в «Смотрю» или «Запланировано»
-- name: ReleaseFollowers :many
SELECT "userId" FROM "AnimeListEntry" WHERE "releaseId" = $1 AND status IN ('watching', 'planned');

-- ---------- Похожие релизы ----------

-- Похожесть — число общих жанров; та же франшиза идёт выше. Сам релиз не входит.
-- name: SimilarReleases :many
SELECT r.*
FROM "AnimeRelease" r
JOIN "_AnimeReleaseGenres" g ON g."B" = r.id
WHERE r."isPublished" AND r.id <> sqlc.arg(id)
  AND g."A" IN (SELECT "A" FROM "_AnimeReleaseGenres" WHERE "B" = sqlc.arg(id))
GROUP BY r.id
ORDER BY (r.franchise <> '' AND r.franchise = sqlc.arg(franchise)::text) DESC, COUNT(*) DESC, r."createdAt" DESC
LIMIT sqlc.arg(take)::int;

-- ---------- Комментарии к серии ----------

-- name: EpisodeComments :many
SELECT c.id, c."episodeId", c.text, c."createdAt", u.id AS user_id, u.login, u.avatar
FROM "AnimeEpisodeComment" c JOIN "User" u ON u.id = c."userId"
WHERE c."episodeId" = sqlc.arg(episode_id)
  AND (sqlc.narg(before_id)::int IS NULL OR c.id < sqlc.narg(before_id)::int)
ORDER BY c.id DESC
LIMIT sqlc.arg(take)::int;

-- name: EpisodeCommentsCount :one
SELECT COUNT(*)::int FROM "AnimeEpisodeComment" WHERE "episodeId" = $1;

-- name: InsertEpisodeComment :one
INSERT INTO "AnimeEpisodeComment" ("episodeId", "userId", text) VALUES ($1, $2, $3) RETURNING id;

-- name: EpisodeComment :one
SELECT c.id, c."episodeId", c.text, c."createdAt", u.id AS user_id, u.login, u.avatar
FROM "AnimeEpisodeComment" c JOIN "User" u ON u.id = c."userId"
WHERE c.id = $1;

-- name: EpisodeCommentAuthor :one
SELECT "userId" FROM "AnimeEpisodeComment" WHERE id = $1;

-- name: DeleteEpisodeComment :exec
DELETE FROM "AnimeEpisodeComment" WHERE id = $1;

-- ---------- Опенинг и эндинг ----------

-- name: SetEpisodeMarks :one
UPDATE "AnimeEpisode" SET "openingStart" = sqlc.arg(opening_start), "openingEnd" = sqlc.arg(opening_end),
  "endingStart" = sqlc.arg(ending_start), "endingEnd" = sqlc.arg(ending_end)
WHERE id = sqlc.arg(id)
RETURNING *;

-- Соседние серии того же релиза, уже сжатые: с ними сравнивается звук, чтобы найти опенинг
-- name: ReadyNeighbours :many
SELECT * FROM "AnimeEpisode"
WHERE "releaseId" = sqlc.arg(release_id) AND id <> sqlc.arg(id) AND video <> '' AND transcode = 'done'
ORDER BY abs(number - sqlc.arg(number)::int), number
LIMIT 3;

-- name: ReleaseEpisodesReady :many
SELECT * FROM "AnimeEpisode" WHERE "releaseId" = $1 AND video <> '' AND transcode = 'done' ORDER BY number;

-- ---------- Где смотреть ----------

-- name: ReleaseWatchLinks :many
SELECT * FROM "AnimeWatchLink" WHERE "releaseId" = $1 ORDER BY position, id;

-- name: DeleteReleaseWatchLinks :exec
DELETE FROM "AnimeWatchLink" WHERE "releaseId" = $1;

-- name: InsertWatchLink :exec
INSERT INTO "AnimeWatchLink" ("releaseId", title, url, position)
VALUES (sqlc.arg(release_id), sqlc.arg(title), sqlc.arg(url), sqlc.arg(position));

-- name: SitemapReleases :many
-- Опубликованные релизы для sitemap.xml (у файла предел — 50 000 адресов).
SELECT "id", "updatedAt" FROM "AnimeRelease" WHERE "isPublished" ORDER BY "id" LIMIT 49000;

-- name: PublishedReleasesByIDs :many
SELECT * FROM "AnimeRelease" WHERE id = ANY(sqlc.arg(ids)::int[]) AND "isPublished";
