-- +goose Up
-- Готовые картинки по хешу исходника: та же картинка, загруженная ещё раз (мем, репост, та же аватарка),
-- не сжимается заново, а берёт уже готовые файлы. key — sha256 исходника, каталог и вид («avatar» без small).
-- Запись может пережить свои файлы (их удаляют, когда картинка больше никому не нужна):
-- при попадании файлы проверяются, и устаревшая запись удаляется.
CREATE TABLE "ImageCache" (
  key         text      PRIMARY KEY,
  medium      text      NOT NULL,
  small       text      NOT NULL DEFAULT '',
  vertical    boolean   NOT NULL,
  type        text      NOT NULL,
  width       integer   NOT NULL,
  height      integer   NOT NULL,
  "createdAt" timestamp(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE "ImageCache";
