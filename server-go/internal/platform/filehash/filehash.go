// Package filehash — один файл на одинаковое содержимое (таблица "FileHash").
//
// Загрузка (трек, видео) пишется под случайным именем, поэтому тот же файл, загруженный дважды,
// лежал бы двумя копиями. Хранилище считает sha256 каждой загрузки (storage.Saved.SHA256); здесь
// по нему находится уже лежащий такой же файл, и новая запись в базе ссылается на него.
//
// Каталог входит в ключ: права на файл решаются по каталогу (fileaccess), и трек не должен стать
// видеозаписью. Ошибки базы и бакета — промах: файл просто сохраняется ещё раз, как раньше.
package filehash

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/platform/storage"
)

type Index struct {
	pool  *pgxpool.Pool
	files *storage.Root
	log   *slog.Logger
}

func New(pool *pgxpool.Pool, files *storage.Root, log *slog.Logger) *Index {
	return &Index{pool: pool, files: files, log: log}
}

// Find — уже лежащий в dir файл с тем же содержимым. Запись о пропавшем файле удаляет.
func (x *Index) Find(ctx context.Context, dir, sum string) (string, bool) {
	if x == nil || sum == "" {
		return "", false
	}
	var file string
	err := x.pool.QueryRow(ctx, `SELECT file FROM "FileHash" WHERE dir = $1 AND sha256 = $2 LIMIT 1`, dir, sum).Scan(&file)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			x.log.Warn("поиск одинакового файла не удался", "err", err)
		}
		return "", false
	}
	ok, err := x.files.Exists(ctx, file)
	if err != nil {
		return "", false
	}
	if !ok {
		// Файл удалили, когда он стал никому не нужен: запись больше не верна
		x.Forget(context.WithoutCancel(ctx), file)
		return "", false
	}
	return file, true
}

// Remember запоминает содержимое нового файла.
func (x *Index) Remember(ctx context.Context, dir, sum, file string) {
	if x == nil || sum == "" || file == "" {
		return
	}
	_, err := x.pool.Exec(context.WithoutCancel(ctx),
		`INSERT INTO "FileHash" (file, dir, sha256) VALUES ($1, $2, $3) ON CONFLICT (file) DO UPDATE SET dir = $2, sha256 = $3`,
		file, dir, sum)
	if err != nil {
		x.log.Warn("не удалось запомнить хеш файла", "file", file, "err", err)
	}
}

// Forget убирает запись о файле (файл удалён или заменён другим).
func (x *Index) Forget(ctx context.Context, file string) {
	if x == nil || file == "" {
		return
	}
	_, _ = x.pool.Exec(ctx, `DELETE FROM "FileHash" WHERE file = $1`, file)
}
