package main

// anime import — заполнение каталога метаданными Shikimori/AniList.
//
//	anidale anime import                          текущий сезон, 20 тайтлов, Shikimori
//	anidale anime import --season 2026-fall        конкретный сезон
//	anidale anime import --limit 30 --dry-run      показать, что будет сделано
//	anidale anime import --source anilist          без Shikimori (английские названия)
//	anidale anime import --draft                   импортировать черновиками
//	anidale anime import --no-schedule             не трогать расписание
//	anidale anime import --all                     весь каталог Shikimori (без клипов, промо и 18+)
//	anidale anime import --all --from-page 120     продолжить с 120-й страницы
//
// Повторный запуск обновляет релизы по sourceId (mal:<id> / anilist:<id>), дублей не появляется.
// Постеры сохраняются внешними ссылками; серии не создаются.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/anime"
	platformdb "anidale/internal/platform/db"
)

func animeImport(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	fs := flag.NewFlagSet("anime import", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	source := fs.String("source", "shikimori", "shikimori или anilist")
	season := fs.String("season", "", "сезон: 2026-fall (по умолчанию текущий)")
	limit := fs.Int("limit", 20, "сколько тайтлов взять (1–50)")
	dryRun := fs.Bool("dry-run", false, "ничего не записывать, только показать")
	draft := fs.Bool("draft", false, "импортировать как черновики")
	noSchedule := fs.Bool("no-schedule", false, "не добавлять ближайшие серии в расписание")
	all := fs.Bool("all", false, "весь каталог Shikimori страницами по 50")
	fromPage := fs.Int("from-page", 1, "с --all: с какой страницы начать")
	pages := fs.Int("pages", 0, "с --all: сколько страниц взять (0 — все)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("лишние аргументы: %s", strings.Join(fs.Args(), " "))
	}
	if *all {
		return animeImportAll(ctx, pool, anime.AllOptions{
			FromPage: *fromPage, MaxPages: *pages, DryRun: *dryRun, Draft: *draft, WithSchedule: !*noSchedule,
		})
	}
	if *source != "shikimori" && *source != "anilist" {
		return errors.New("--source: допустимо shikimori или anilist")
	}
	if *limit < 1 || *limit > 50 {
		return errors.New("--limit: от 1 до 50")
	}

	year, seasonName, err := parseImportSeason(*season)
	if err != nil {
		return err
	}

	// Команда запускается до авто-миграций сервера, поэтому применяем схему сами.
	if err := platformdb.Migrate(ctx, pool, slog.Default()); err != nil {
		return err
	}

	opts := anime.ImportOptions{
		Source:       *source,
		Year:         year,
		Season:       seasonName,
		Limit:        *limit,
		DryRun:       *dryRun,
		Draft:        *draft,
		WithSchedule: !*noSchedule,
	}
	importer := anime.NewImporter(pool, slog.Default())
	outcomes, err := importer.Import(ctx, opts)
	if err != nil {
		return err
	}

	mode := ""
	if *dryRun {
		mode = " · dry-run, контент не менялся"
	}
	fmt.Printf("Источник: %s · сезон: %s %d · тайтлов: %d%s\n\n", sourceLabel(*source), seasonName, year, len(outcomes), mode)
	created, updated := 0, 0
	for i, item := range outcomes {
		action := map[string]string{"created": "создан", "updated": "обновлён"}[item.Action]
		if *dryRun {
			action = map[string]string{"created": "будет создан", "updated": "будет обновлён"}[item.Action]
		}
		score := "—"
		if item.Score > 0 {
			score = strconv.FormatFloat(item.Score, 'f', 1, 64)
		}
		fmt.Printf("%2d. %-18s %s · ★ %s · %s\n", i+1, action, item.Title, score, item.Source)
		switch item.Action {
		case "created":
			created++
		case "updated":
			updated++
		}
	}
	if *dryRun {
		fmt.Printf("\nИтого: будет создано %d, обновлено %d.\n", created, updated)
	} else {
		fmt.Printf("\nИтого: создано %d, обновлено %d.\n", created, updated)
		if created+updated > 0 {
			fmt.Println("На сайте изменения появятся в течение 30 секунд: каталог кэшируется.")
		}
	}
	return nil
}

// animeImportAll — весь каталог Shikimori. Печатает ход по страницам; при сбое говорит, с какой продолжить.
func animeImportAll(ctx context.Context, pool *pgxpool.Pool, opts anime.AllOptions) error {
	if err := platformdb.Migrate(ctx, pool, slog.Default()); err != nil {
		return err
	}
	started := time.Now()
	opts.Progress = func(page, created, updated, skipped int) {
		fmt.Printf("страница %d · создано %d, обновлено %d, пропущено %d · %s\n",
			page, created, updated, skipped, time.Since(started).Round(time.Second))
	}
	res, err := anime.NewImporter(pool, slog.Default()).ImportAll(ctx, opts)
	mode := ""
	if opts.DryRun {
		mode = " (dry-run, контент не менялся)"
	}
	fmt.Printf("\nИтого%s: страниц %d, создано %d, обновлено %d, пропущено %d.\n",
		mode, res.Pages, res.Created, res.Updated, res.Skipped)
	if err != nil {
		next := res.LastPage + 1
		if res.LastPage == 0 {
			next = opts.FromPage
		}
		return fmt.Errorf("%w\nПродолжить: anidale anime import --all --from-page %d", err, next)
	}
	return nil
}

func sourceLabel(source string) string {
	if source == "anilist" {
		return "AniList"
	}
	return "Shikimori"
}

// parseImportSeason принимает 2026-fall, 2026_fall или русское «2026-осень».
// Пустая строка — текущий сезон по календарю.
func parseImportSeason(value string) (int, string, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		now := time.Now()
		return now.Year(), seasonOfMonth(now.Month()), nil
	}
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	if len(parts) != 2 {
		return 0, "", errors.New("--season: нужен вид 2026-fall")
	}
	year, err := strconv.Atoi(parts[0])
	if err != nil || year < 1900 || year > 2100 {
		return 0, "", errors.New("--season: год должен быть от 1900 до 2100")
	}
	seasons := map[string]string{
		"winter": "Зима", "spring": "Весна", "summer": "Лето", "fall": "Осень", "autumn": "Осень",
		"зима": "Зима", "весна": "Весна", "лето": "Лето", "осень": "Осень",
	}
	name, ok := seasons[parts[1]]
	if !ok {
		return 0, "", errors.New("--season: сезон — winter, spring, summer, fall или зима, весна, лето, осень")
	}
	return year, name, nil
}

// seasonOfMonth — сезон AniList по календарю: зима с января, осень до конца декабря.
func seasonOfMonth(month time.Month) string {
	switch month {
	case time.January, time.February, time.March:
		return "Зима"
	case time.April, time.May, time.June:
		return "Весна"
	case time.July, time.August, time.September:
		return "Лето"
	default:
		return "Осень"
	}
}
