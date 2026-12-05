package main

// Служебные команды сервера (вместо скриптов прежнего Node-сервера):
//
//	anidale admin <почта или логин>   выдать роль администратора
//	anidale anime import [флаги]       заполнить каталог метаданными Shikimori/AniList (см. anime_import.go)
//	anidale backup                     pg_dump базы и архив хранилища (BACKUP_DIR, BACKUP_KEEP_DAYS, BACKUP_DB_ONLY, PG_DUMP);
//	                                   при S3_PRIVATE_BUCKET копия уходит и в закрытый бакет (BACKUP_REMOTE_KEEP_DAYS, 30)
//	anidale storage report             место по папкам хранилища; код 1, если больше STORAGE_WARN_GB (20)
//	anidale storage prune [--apply]    видео и каталоги HLS, на которые не ссылается база (старше PRUNE_HOURS, 24 ч)
//	anidale storage dedupe [--apply]   одинаковые треки, загруженные несколько раз, свести к одному файлу
//	anidale storage s3-sync [--remove] [папки…]  отправить файлы с диска в бакет S3; --remove — потом удалить с диска
//	anidale storage s3-cors <origin…>  разрешить сайту читать бакет из браузера (CORS)
//	anidale storage s3-private         создать закрытый бакет S3_PRIVATE_BUCKET (вложения сообщений)
//	anidale storage seal               зашифровать вложения сообщений, уже лежащие в бакете, и перенести их в S3_PRIVATE_BUCKET

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/config"
)

func envInt(key string, fallback int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key))); err == nil && v > 0 {
		return v
	}
	return fallback
}

func mb(bytes int64) string { return fmt.Sprintf("%.1f МБ", float64(bytes)/1024/1024) }

// ---------- admin ----------

func grantAdmin(ctx context.Context, pool *pgxpool.Pool, who string) error {
	who = strings.TrimSpace(who)
	if who == "" {
		return errors.New("укажите почту или логин: anidale admin user@example.com")
	}
	var id int
	var email, login, role string
	err := pool.QueryRow(ctx, `SELECT id, email, login, role FROM "User" WHERE lower(email) = lower($1) OR lower(login) = lower($1) LIMIT 1`, who).
		Scan(&id, &email, &login, &role)
	if err != nil {
		return fmt.Errorf("пользователь «%s» не найден", who)
	}
	if role == "admin" {
		fmt.Printf("Уже администратор: %s (%s)\n", login, email)
		return nil
	}
	if _, err := pool.Exec(ctx, `UPDATE "User" SET role = 'admin' WHERE id = $1`, id); err != nil {
		return err
	}
	fmt.Printf("Теперь администратор: %s (%s)\n", login, email)
	return nil
}

// ---------- backup ----------

// findPgDump — pg_dump не всегда в PATH (Windows), поэтому проверяем и типовые места установки.
func findPgDump() string {
	candidates := []string{}
	if p := os.Getenv("PG_DUMP"); p != "" {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, "pg_dump")
	if runtime.GOOS == "windows" {
		for _, base := range []string{`C:\Program Files\PostgreSQL`, `C:\Program Files (x86)\PostgreSQL`} {
			versions, _ := os.ReadDir(base)
			for _, v := range versions {
				candidates = append(candidates, filepath.Join(base, v.Name(), "bin", "pg_dump.exe"))
			}
		}
	}
	for _, c := range candidates {
		if exec.Command(c, "--version").Run() == nil {
			return c
		}
	}
	return ""
}

// pgEnv — параметры подключения через переменные окружения: пароль не попадает в список процессов.
func pgEnv(link string) []string {
	env := os.Environ()
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return append(env, "PGDATABASE="+link)
	}
	pass, _ := u.User.Password()
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	return append(env, "PGHOST="+u.Hostname(), "PGPORT="+port, "PGUSER="+u.User.Username(),
		"PGPASSWORD="+pass, "PGDATABASE="+strings.TrimPrefix(u.Path, "/"))
}

func backup(ctx context.Context, cfg *config.Config) error {
	backupDir := os.Getenv("BACKUP_DIR")
	if backupDir == "" {
		backupDir = "backups"
	}
	keepDays := envInt("BACKUP_KEEP_DAYS", 14)
	dbOnly := os.Getenv("BACKUP_DB_ONLY") != ""
	pgDump := findPgDump()
	if pgDump == "" {
		return errors.New("pg_dump не найден: укажите путь в PG_DUMP или добавьте PostgreSQL bin в PATH")
	}
	if !dbOnly && exec.Command("tar", "--version").Run() != nil {
		return errors.New("tar не найден, а BACKUP_DB_ONLY не задан: установите tar или задайте BACKUP_DB_ONLY=1")
	}
	if err := os.MkdirAll(backupDir, 0o750); err != nil {
		return err
	}
	name := "anidale-" + time.Now().Format("20060102-150405")
	size := func(f string) string {
		st, err := os.Stat(f)
		if err != nil {
			return "?"
		}
		return mb(st.Size())
	}

	var made []string
	dumpFile := filepath.Join(backupDir, name+".dump")
	fmt.Println("Дамп базы →", dumpFile)
	dump := exec.Command(pgDump, "--format=custom", "--no-owner", "--no-privileges", "--file", dumpFile)
	dump.Env = pgEnv(cfg.DatabaseURL)
	dump.Stdout, dump.Stderr = os.Stdout, os.Stderr
	if err := dump.Run(); err != nil {
		return fmt.Errorf("pg_dump завершился с ошибкой: %w", err)
	}
	fmt.Println("Готово:", size(dumpFile))
	made = append(made, dumpFile)

	if !dbOnly {
		if _, err := os.Stat(cfg.StorageDir); err != nil {
			fmt.Printf("Каталог %s отсутствует, архив файлов пропущен\n", cfg.StorageDir)
		} else {
			archive := filepath.Join(backupDir, name+".tar.gz")
			fmt.Println("Архив файлов →", archive)
			tar := exec.Command("tar", "-czf", archive, "-C", filepath.Dir(cfg.StorageDir), filepath.Base(cfg.StorageDir))
			tar.Stdout, tar.Stderr = os.Stdout, os.Stderr
			if err := tar.Run(); err != nil {
				return fmt.Errorf("tar завершился с ошибкой: %w", err)
			}
			fmt.Println("Готово:", size(archive))
			made = append(made, archive)
		}
	}

	old := regexp.MustCompile(`^anidale-.*\.(dump|tar\.gz)$`)
	cutoff := time.Now().Add(-time.Duration(keepDays) * 24 * time.Hour)
	entries, _ := os.ReadDir(backupDir)
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && old.MatchString(e.Name()) && info.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(backupDir, e.Name())) == nil {
				fmt.Println("Удалена старая копия:", e.Name())
			}
		}
	}
	fmt.Printf("Резервная копия завершена. Храним %d дн. в %s\n", keepDays, backupDir)
	return backupRemote(ctx, cfg, made)
}

// backupRemote отправляет копию в закрытый бакет: копия на том же диске, что и база, пропадёт вместе
// с сервером. Без S3_PRIVATE_BUCKET шаг пропускается; ошибка выгрузки — ошибка всей команды,
// чтобы systemd пометил запуск как неудачный.
func backupRemote(ctx context.Context, cfg *config.Config, made []string) error {
	if !cfg.S3.Enabled() || cfg.S3.PrivateBucket == "" {
		fmt.Println("S3_PRIVATE_BUCKET не задан: копия только на диске")
		return nil
	}
	files, err := openFiles(cfg, slog.Default())
	if err != nil {
		return err
	}
	for _, f := range made {
		key, err := files.UploadBackup(ctx, f)
		if err != nil {
			return fmt.Errorf("выгрузка %s в бакет: %w", filepath.Base(f), err)
		}
		fmt.Printf("В бакет %s → %s\n", cfg.S3.PrivateBucket, key)
	}
	keep := envInt("BACKUP_REMOTE_KEEP_DAYS", 30)
	removed, err := files.PruneBackups(ctx, time.Now().Add(-time.Duration(keep)*24*time.Hour))
	for _, key := range removed {
		fmt.Println("Удалена старая копия в бакете:", key)
	}
	if err != nil {
		return fmt.Errorf("очистка старых копий в бакете: %w", err)
	}
	fmt.Printf("В бакете храним %d дн.\n", keep)
	return nil
}

// ---------- storage report ----------

func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// errStorageFull — порог превышен: команда завершается с кодом 1 (удобно для cron и мониторинга).
var errStorageFull = errors.New("превышен порог места в хранилище")

func storageReport(cfg *config.Config) error {
	warnGB := envInt("STORAGE_WARN_GB", 20)
	entries, err := os.ReadDir(cfg.StorageDir)
	if err != nil {
		return fmt.Errorf("каталог не найден: %s", cfg.StorageDir)
	}
	type row struct {
		name  string
		bytes int64
	}
	var rows []row
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			r := row{e.Name(), dirSize(filepath.Join(cfg.StorageDir, e.Name()))}
			rows = append(rows, r)
			total += r.bytes
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].bytes > rows[j].bytes })
	for _, r := range rows {
		fmt.Printf("%-14s %s\n", r.name, mb(r.bytes))
	}
	fmt.Println(strings.Repeat("-", 24))
	fmt.Printf("%-14s %s\n", "всего", mb(total))
	if total > int64(warnGB)<<30 {
		fmt.Fprintf(os.Stderr, "Превышен порог %d ГБ: пора чистить хранилище или увеличивать диск\n", warnGB)
		return errStorageFull
	}
	return nil
}

// ---------- storage prune ----------

// Видео серий лежат в anime/<релиз>/<серия>/, загрузки до привязки — в anime/incoming/, нарезка — в anime/hls/<uuid>/.
// Постеры и кадры не трогаем.
var (
	videoExt    = map[string]bool{".mp4": true, ".webm": true, ".ogv": true, ".mkv": true}
	tempPrefix  = []string{".upload-", ".faststart-", ".transcode-"}
	skipAnimeAt = map[string]bool{"posters": true, "previews": true, "hls": true}
)

type orphan struct {
	rel   string
	full  string
	bytes int64
	age   time.Duration
}

func storagePrune(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, apply bool) error {
	animeDir := filepath.Join(cfg.StorageDir, "anime")
	if _, err := os.Stat(animeDir); err != nil {
		fmt.Println("Каталог аниме не найден:", animeDir)
		return nil
	}
	maxAge := time.Duration(envInt("PRUNE_HOURS", 24)) * time.Hour
	used := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT video, "videoAv1", hls FROM "AnimeEpisode"`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var video, av1, hls string
		if err := rows.Scan(&video, &av1, &hls); err != nil {
			return err
		}
		used[video], used[av1], used[hls] = true, true, true
	}
	rows.Close()

	now := time.Now()
	var orphans []orphan
	consider := func(rel, full string, bytes int64, mod time.Time) {
		if age := now.Sub(mod); !used[rel] && age >= maxAge {
			orphans = append(orphans, orphan{rel, full, bytes, age})
		}
	}
	// Файлы видео и брошенные временные файлы
	_ = filepath.WalkDir(animeDir, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(cfg.StorageDir, full)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if filepath.Dir(full) == animeDir && skipAnimeAt[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		temp := false
		for _, p := range tempPrefix {
			temp = temp || strings.HasPrefix(d.Name(), p)
		}
		if temp || videoExt[strings.ToLower(filepath.Ext(d.Name()))] {
			if info, err := d.Info(); err == nil {
				consider(rel, full, info.Size(), info.ModTime())
			}
		}
		return nil
	})
	// Каталоги HLS без серии (в том числе недоделанные .hls-*)
	hlsDir := filepath.Join(animeDir, "hls")
	entries, _ := os.ReadDir(hlsDir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && e.IsDir() {
			full := filepath.Join(hlsDir, e.Name())
			consider("anime/hls/"+e.Name(), full, dirSize(full), info.ModTime())
		}
	}

	var total int64
	for _, o := range orphans {
		fmt.Printf("%s  %s  %d ч\n", o.rel, mb(o.bytes), int(o.age.Hours()))
		total += o.bytes
		if apply {
			_ = os.RemoveAll(o.full)
		}
	}
	if apply {
		removeEmptyDirs(animeDir, animeDir)
	}
	fmt.Println(strings.Repeat("-", 24))
	if apply {
		fmt.Printf("Удалено: %d, освобождено %s\n", len(orphans), mb(total))
	} else {
		fmt.Printf("Без ссылок из базы: %d, %s. Для удаления повторите с --apply\n", len(orphans), mb(total))
	}
	return nil
}

// removeEmptyDirs убирает опустевшие папки серий и релизов (сама anime/ остаётся).
func removeEmptyDirs(dir, root string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			removeEmptyDirs(filepath.Join(dir, e.Name()), root)
		}
	}
	if dir != root {
		if rest, _ := os.ReadDir(dir); len(rest) == 0 {
			_ = os.Remove(dir)
		}
	}
}

// runTool выполняет служебную команду; handled=false — это не команда, запускается сервер.
func runTool(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, args []string) (handled bool, err error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "admin":
		return true, grantAdmin(ctx, pool, strings.Join(args[1:], " "))
	case "anime":
		if len(args) > 1 && args[1] == "import" {
			return true, animeImport(ctx, pool, args[2:])
		}
		return true, errors.New("использование: anidale anime import [--source shikimori|anilist] [--season 2026-fall] [--limit 20] [--dry-run] [--draft] [--no-schedule]")
	case "backup":
		return true, backup(ctx, cfg)
	case "storage":
		switch {
		case len(args) > 1 && args[1] == "report":
			return true, storageReport(cfg)
		case len(args) > 1 && args[1] == "prune":
			return true, storagePrune(ctx, pool, cfg, len(args) > 2 && args[2] == "--apply")
		case len(args) > 1 && args[1] == "dedupe":
			return true, storageDedupe(ctx, pool, cfg, len(args) > 2 && args[2] == "--apply")
		case len(args) > 1 && args[1] == "s3-sync":
			return true, s3Sync(ctx, cfg, args[2:])
		case len(args) > 1 && args[1] == "seal":
			return true, sealStorage(ctx, cfg)
		case len(args) > 1 && args[1] == "s3-private":
			files, err := openFiles(cfg, slog.Default())
			if err != nil {
				return true, err
			}
			return true, files.MakePrivateBucket(ctx)
		case len(args) > 2 && args[1] == "s3-cors":
			files, err := openFiles(cfg, slog.Default())
			if err != nil {
				return true, err
			}
			return true, files.AllowOrigins(ctx, args[2:])
		}
		return true, errors.New("использование: anidale storage report | prune [--apply] | dedupe [--apply] | s3-sync [--remove] [папки…] | s3-cors <origin…> | s3-private | seal")
	}
	return false, nil
}

// s3Sync переносит хранилище в бакет: файл, который уже там с тем же размером, не загружается заново,
// поэтому команду можно прерывать и запускать снова. Без папок — все, кроме временных (tmp, anime/incoming).
func s3Sync(ctx context.Context, cfg *config.Config, args []string) error {
	remove := false
	var dirs []string
	for _, a := range args {
		if a == "--remove" {
			remove = true
		} else {
			dirs = append(dirs, a)
		}
	}
	files, err := openFiles(cfg, slog.Default())
	if err != nil {
		return err
	}
	if len(dirs) == 0 {
		entries, err := os.ReadDir(cfg.StorageDir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() && e.Name() != "tmp" && e.Name() != "files-site" {
				dirs = append(dirs, e.Name())
			}
		}
	}
	var count, total int64
	started, last := time.Now(), time.Now()
	err = files.Sync(ctx, dirs, remove, func(rel string, size int64) {
		count++
		total += size
		if time.Since(last) > 5*time.Second {
			last = time.Now()
			fmt.Printf("%d файлов, %.1f ГБ, %.0f МБ/с — %s\n", count, float64(total)/(1<<30),
				float64(total)/(1<<20)/time.Since(started).Seconds(), rel)
		}
	})
	fmt.Printf("Готово: %d файлов, %.1f ГБ\n", count, float64(total)/(1<<30))
	return err
}

// sealStorage — вложения сообщений, отправленные в бакет до шифрования: шифрует и переносит в закрытый бакет.
// Можно прерывать и запускать снова.
func sealStorage(ctx context.Context, cfg *config.Config) error {
	files, err := openFiles(cfg, slog.Default())
	if err != nil {
		return err
	}
	var count, total int64
	err = files.SealRemote(ctx, "messages/", func(rel string, size int64) {
		count++
		total += size
		if count%100 == 0 {
			fmt.Printf("%d файлов, %.1f МБ — %s\n", count, float64(total)/(1<<20), rel)
		}
	})
	fmt.Printf("Зашифровано и перенесено: %d файлов, %.1f МБ\n", count, float64(total)/(1<<20))
	return err
}
