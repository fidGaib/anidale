package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/config"
	"anidale/internal/platform/filehash"
)

// storageDedupe — anidale storage dedupe [--apply]: одинаковые треки, загруженные до появления
// поиска по хешу, сводятся к одному файлу. Каждый файл музыки читается (с диска или из бакета)
// и хешируется; у одинаковых остаётся самый ранний, записи переводятся на него, копии удаляются.
// Без --apply только показывает, что будет сделано. Заодно с --apply заполняет "FileHash",
// чтобы новые загрузки находили и старые файлы.
func storageDedupe(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, apply bool) error {
	log := slog.Default()
	files, err := openFiles(cfg, log)
	if err != nil {
		return err
	}
	// Файлы в порядке появления: при совпадении остаётся самый ранний
	rows, err := pool.Query(ctx, `SELECT file FROM "Music" WHERE file <> '' GROUP BY file ORDER BY min(id)`)
	if err != nil {
		return err
	}
	var list []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return err
		}
		list = append(list, f)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	type dup struct {
		file, keep string
		size       int64
	}
	keepBySum := map[string]string{}
	sumOf := map[string]string{}
	var dups []dup
	var saved int64
	for i, f := range list {
		content, err := files.Open(ctx, f)
		if err != nil {
			fmt.Printf("  пропущен %s: %v\n", f, err)
			continue
		}
		h := sha256.New()
		size, err := io.Copy(h, content)
		content.Close()
		if err != nil {
			fmt.Printf("  пропущен %s: %v\n", f, err)
			continue
		}
		sum := hex.EncodeToString(h.Sum(nil))
		sumOf[f] = sum
		if keep, ok := keepBySum[sum]; ok {
			dups = append(dups, dup{file: f, keep: keep, size: size})
			saved += size
		} else {
			keepBySum[sum] = f
		}
		fmt.Printf("\rПроверено файлов: %d из %d", i+1, len(list))
	}
	fmt.Println()

	for _, d := range dups {
		fmt.Printf("  %s → %s (%s)\n", d.file, d.keep, mb(d.size))
	}
	fmt.Printf("Одинаковых файлов музыки: %d, освободится %s\n", len(dups), mb(saved))
	if !apply {
		if len(dups) > 0 {
			fmt.Println("Чтобы свести их к одному файлу, повторите с --apply")
		}
		return nil
	}

	hashes := filehash.New(pool, files, log)
	for _, d := range dups {
		if _, err := pool.Exec(ctx, `UPDATE "Music" SET file = $1 WHERE file = $2`, d.keep, d.file); err != nil {
			return fmt.Errorf("перевод записей %s: %w", d.file, err)
		}
		// Записи уже ссылаются на оставленный файл: копия никому не нужна
		files.Remove(d.file, "")
		hashes.Forget(ctx, d.file)
	}
	for f, sum := range sumOf {
		if keepBySum[sum] == f {
			hashes.Remember(ctx, "music", sum, f)
		}
	}
	fmt.Printf("Готово: удалено копий %d. Списки музыки обновятся в течение минуты (кэш).\n", len(dups))
	return nil
}
