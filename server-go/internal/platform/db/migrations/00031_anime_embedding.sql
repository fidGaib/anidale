-- +goose Up
-- «Похожее» через ИИ: вектор смысла описания релиза (GigaChat Embeddings), сжатый до int8 —
-- 1 байт на измерение. Сравнение идёт в памяти сервера (internal/anime/similar.go), без pgvector.
-- sourceUpdatedAt — "updatedAt" релиза, по которому считали: релиз правили позже — считаем заново.
CREATE TABLE "AnimeEmbedding" (
    "releaseId"       INTEGER PRIMARY KEY REFERENCES "AnimeRelease"("id") ON DELETE CASCADE,
    "vector"          BYTEA NOT NULL,
    "sourceUpdatedAt" TIMESTAMP(3) NOT NULL,
    "createdAt"       TIMESTAMP(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc')
);

-- Релизы, которые открывали, а вектора ещё нет: считаются в первую очередь.
CREATE TABLE "AnimeEmbeddingWanted" (
    "releaseId" INTEGER PRIMARY KEY REFERENCES "AnimeRelease"("id") ON DELETE CASCADE,
    "wantedAt"  TIMESTAMP(3) NOT NULL DEFAULT (now() AT TIME ZONE 'utc')
);

-- «Кто смотрел X, смотрел и Y»
CREATE INDEX IF NOT EXISTS "AnimeListEntry_releaseId_status_idx" ON "AnimeListEntry"("releaseId", "status");

-- +goose Down
DROP INDEX IF EXISTS "AnimeListEntry_releaseId_status_idx";
DROP TABLE "AnimeEmbeddingWanted";
DROP TABLE "AnimeEmbedding";
