-- +goose Up
-- Триграммные индексы для поиска по подстроке. Обычно ищет сервис search (tantivy), а запросы с
-- LIKE/ILIKE '%…%' — запасной путь: пока индекс search строится после перезапуска или если сервис
-- недоступен. Без этих индексов каждый такой запрос читал таблицу целиком; GIN по триграммам
-- (pg_trgm) находит строки по подстроке без полного прохода. pg_trgm — доверенное расширение
-- (PostgreSQL 13+), его может включить владелец базы без прав суперпользователя.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Записи ищутся как lower(description) LIKE lower('%…%') — индекс по тому же выражению
CREATE INDEX "Post_description_trgm" ON "Post" USING gin (lower(description) gin_trgm_ops);
CREATE INDEX "AnimeRelease_title_trgm" ON "AnimeRelease" USING gin (title gin_trgm_ops);
CREATE INDEX "AnimeRelease_originalTitle_trgm" ON "AnimeRelease" USING gin ("originalTitle" gin_trgm_ops);
CREATE INDEX "Community_name_trgm" ON "Community" USING gin (name gin_trgm_ops);
CREATE INDEX "Music_title_trgm" ON "Music" USING gin (title gin_trgm_ops);
CREATE INDEX "Music_artist_trgm" ON "Music" USING gin (artist gin_trgm_ops);
CREATE INDEX "User_login_trgm" ON "User" USING gin (login gin_trgm_ops);

-- +goose Down
DROP INDEX IF EXISTS "User_login_trgm";
DROP INDEX IF EXISTS "Music_artist_trgm";
DROP INDEX IF EXISTS "Music_title_trgm";
DROP INDEX IF EXISTS "Community_name_trgm";
DROP INDEX IF EXISTS "AnimeRelease_originalTitle_trgm";
DROP INDEX IF EXISTS "AnimeRelease_title_trgm";
DROP INDEX IF EXISTS "Post_description_trgm";
-- Расширение не удаляем: им могут пользоваться и другие объекты базы.
