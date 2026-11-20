// loadtest-seed — тестовые данные для нагрузочных тестов (loadtest/): пользователи с готовыми сессиями,
// подписки, посты, лайки, комментарии, диалоги, уведомления и каталог аниме.
//
//	go run ./cmd/loadtest-seed                       засеять (1000 пользователей)
//	LOADTEST_USERS=2000 go run ./cmd/loadtest-seed   больше данных
//	go run ./cmd/loadtest-seed -clean                только удалить тестовые данные
//	go run ./cmd/loadtest-seed -clean -dry-run       показать, что будет удалено
//
// Повторный запуск сначала удаляет прошлые тестовые данные: пользователей lt_* и релизы с пометкой [LT].
// Остальное в базе не трогается. База и секреты — из .env сервера.
//
// Пишет loadtest/fixtures.json: id пользователей, их refresh-токены и id контента. Токены настоящие
// (подписаны JWT_REFRESH_SECRET), поэтому файл в git не попадает.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"anidale/internal/config"
	"anidale/internal/platform/db"
	"anidale/internal/user"
)

const (
	followsPerUser       = 30
	postsPerUser         = 20
	likesPerUser         = 50
	commentsPerUser      = 10
	peersPerUser         = 5
	messagesPerDialog    = 40
	notificationsPerUser = 20
	releases             = 100
	episodesPerRelease   = 12
	genres               = 20

	loginPrefix = "lt_"
	releaseMark = "[LT]"
	chunkSize   = 5000
)

// Детерминированный генератор: одинаковые данные от запуска к запуску, честное сравнение прогонов.
type rng struct{ seed int64 }

func (r *rng) float() float64 {
	r.seed = (r.seed*1_103_515_245 + 12_345) % 2_147_483_648
	return float64(r.seed) / 2_147_483_648
}
func (r *rng) intn(n int) int { return int(r.float() * float64(n)) }

func pick[T any](r *rng, list []T) T { return list[r.intn(len(list))] }

func sample[T any](r *rng, list []T, count int) []T {
	cp := append([]T(nil), list...)
	for i := len(cp) - 1; i > 0; i-- {
		j := r.intn(i + 1)
		cp[i], cp[j] = cp[j], cp[i]
	}
	if count > len(cp) {
		count = len(cp)
	}
	return cp[:count]
}

var words = strings.Fields("аниме серия сезон озвучка сюжет герой финал опенинг эндинг студия персонаж арка манга рисовка музыка эпизод релиз смотреть ждать советую")

func (r *rng) sentence(min, max int) string {
	n := min + r.intn(max-min+1)
	out := make([]string, n)
	for i := range out {
		out[i] = pick(r, words)
	}
	s := []rune(strings.Join(out, " "))
	s[0] = []rune(strings.ToUpper(string(s[0])))[0]
	return string(s) + "."
}

func step(label string) func() {
	started := time.Now()
	return func() { fmt.Printf("  %s: %.1f с\n", label, time.Since(started).Seconds()) }
}

// inChunks — вставка пачками: один огромный запрос упирается в лимиты PostgreSQL.
func inChunks(n int, insert func(from, to int) error) error {
	for from := 0; from < n; from += chunkSize {
		to := min(from+chunkSize, n)
		if err := insert(from, to); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	clean := flag.Bool("clean", false, "только удалить тестовые данные")
	dryRun := flag.Bool("dry-run", false, "с -clean: показать, что будет удалено")
	out := flag.String("out", "../loadtest/fixtures.json", "куда записать fixtures.json")
	flag.Parse()
	if err := run(*clean, *dryRun, *out); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(clean, dryRun bool, out string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, cfg.DatabaseURL, 4)
	if err != nil {
		return err
	}
	defer pool.Close()
	if clean {
		return cleanOnly(ctx, pool, dryRun)
	}
	users, _ := strconv.Atoi(os.Getenv("LOADTEST_USERS"))
	return seed(ctx, pool, user.NewCredentials(cfg), max(50, orDefault(users, 1000)), out)
}

func orDefault(v, d int) int {
	if v == 0 {
		return d
	}
	return v
}

func count(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) int {
	var n int
	_ = pool.QueryRow(ctx, sql, args...).Scan(&n)
	return n
}

func cleanOnly(ctx context.Context, pool *pgxpool.Pool, dryRun bool) error {
	lt := loginPrefix + "%"
	mark := releaseMark + "%"
	rows := [][2]any{
		{"пользователи lt_*", count(ctx, pool, `SELECT count(*) FROM "User" WHERE login LIKE $1`, lt)},
		{"их посты", count(ctx, pool, `SELECT count(*) FROM "Post" p JOIN "User" u ON u.id = p.owner WHERE u.login LIKE $1`, lt)},
		{"релизы [LT]", count(ctx, pool, `SELECT count(*) FROM "AnimeRelease" WHERE title LIKE $1`, mark)},
		{"жанры LT", count(ctx, pool, `SELECT count(*) FROM "AnimeGenre" WHERE name LIKE 'LT %'`)},
		{"остальные пользователи", count(ctx, pool, `SELECT count(*) FROM "User" WHERE login NOT LIKE $1`, lt)},
		{"остальные релизы", count(ctx, pool, `SELECT count(*) FROM "AnimeRelease" WHERE title NOT LIKE $1`, mark)},
	}
	for _, r := range rows {
		fmt.Printf("  %-24s %v\n", r[0], r[1])
	}
	if dryRun {
		return nil
	}
	if err := cleanup(ctx, pool); err != nil {
		return err
	}
	fmt.Println("Тестовые данные удалены, остальное не тронуто")
	return nil
}

func cleanup(ctx context.Context, pool *pgxpool.Pool) error {
	done := step("удаление прошлых тестовых данных")
	// Сообщения, диалоги, картинки постов и музыка держат пользователя без каскадного удаления
	stmts := []string{
		`CREATE TEMP TABLE lt_users ON COMMIT DROP AS SELECT id FROM "User" WHERE login LIKE 'lt\_%'`,
		`DELETE FROM "Message" WHERE "conversationId" IN (SELECT id FROM "Conversation" WHERE "userAId" IN (SELECT id FROM lt_users) OR "userBId" IN (SELECT id FROM lt_users))`,
		`DELETE FROM "Conversation" WHERE "userAId" IN (SELECT id FROM lt_users) OR "userBId" IN (SELECT id FROM lt_users)`,
		`DELETE FROM "Message" WHERE "senderId" IN (SELECT id FROM lt_users)`,
		`DELETE FROM "Like" WHERE "userId" IN (SELECT id FROM lt_users)`,
		`DELETE FROM "Comment" WHERE "userId" IN (SELECT id FROM lt_users)`,
		`DELETE FROM "AnimeWatchProgress" WHERE "userId" IN (SELECT id FROM lt_users)`,
		`DELETE FROM "PostImage" WHERE "postId" IN (SELECT id FROM "Post" WHERE owner IN (SELECT id FROM lt_users))`,
		`DELETE FROM "Music" WHERE owner IN (SELECT id FROM lt_users)`,
		`DELETE FROM "Post" WHERE owner IN (SELECT id FROM lt_users)`,
		`DELETE FROM "User" WHERE id IN (SELECT id FROM lt_users)`,
		`DELETE FROM "AnimeRelease" WHERE title LIKE '[LT]%'`,
		`DELETE FROM "AnimeGenre" g WHERE name LIKE 'LT %' AND NOT EXISTS (SELECT 1 FROM "_AnimeReleaseGenres" r WHERE r."A" = g.id)`,
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s); err != nil {
			return fmt.Errorf("%s: %w", s[:40], err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	done()
	return nil
}

type session struct {
	ID    int    `json:"id"`
	Token string `json:"token"`
	Peers []int  `json:"peers"`
}

func seed(ctx context.Context, pool *pgxpool.Pool, creds user.Credentials, n int, out string) error {
	fmt.Printf("Тестовые данные: %d пользователей\n", n)
	if err := cleanup(ctx, pool); err != nil {
		return err
	}
	r := &rng{seed: 42}
	now := time.Now()

	done := step("пользователи и сессии")
	// Пароль — как у настоящих пользователей, поэтому под тестовыми аккаунтами можно войти и через сайт
	pass, err := creds.HashPassword("loadtest-password")
	if err != nil {
		return err
	}
	logins := make([]string, n)
	emails := make([]string, n)
	statuses := make([]string, n)
	for i := range logins {
		logins[i] = fmt.Sprintf("%s%05d", loginPrefix, i+1)
		emails[i] = logins[i] + "@loadtest.invalid"
		statuses[i] = r.sentence(2, 5)
	}
	if err := inChunks(n, func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "User" (login, email, pass, avatar, "isActivated", status)
			SELECT l, e, $3, '', true, s FROM unnest($1::text[], $2::text[], $4::text[]) AS t(l, e, s)`,
			logins[a:b], emails[a:b], pass, statuses[a:b])
		return err
	}); err != nil {
		return err
	}
	ids, err := intColumn(ctx, pool, `SELECT id FROM "User" WHERE login LIKE 'lt\_%' ORDER BY id`)
	if err != nil {
		return err
	}
	sessions := make([]session, len(ids))
	tokens := make([]string, len(ids))
	for i, id := range ids {
		if tokens[i], err = creds.RefreshToken(id, logins[i], ""); err != nil {
			return err
		}
		sessions[i] = session{ID: id, Token: tokens[i]}
	}
	if err := inChunks(len(ids), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Token" ("userId", "refreshToken") SELECT * FROM unnest($1::int[], $2::text[])`, ids[a:b], tokens[a:b])
		return err
	}); err != nil {
		return err
	}
	done()

	others := func(id int) []int {
		list := make([]int, 0, len(ids)-1)
		for _, x := range ids {
			if x != id {
				list = append(list, x)
			}
		}
		return list
	}

	done = step("подписки")
	var followers, following []int
	for _, id := range ids {
		for _, other := range sample(r, others(id), followsPerUser) {
			followers, following = append(followers, id), append(following, other)
		}
	}
	if err := inChunks(len(followers), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Subscription" ("followerId", "followingId") SELECT * FROM unnest($1::int[], $2::int[]) ON CONFLICT DO NOTHING`, followers[a:b], following[a:b])
		return err
	}); err != nil {
		return err
	}
	done()

	done = step("посты")
	var owners, views []int
	var texts []string
	var dates []time.Time
	for _, id := range ids {
		for range postsPerUser {
			owners = append(owners, id)
			texts = append(texts, r.sentence(5, 40))
			dates = append(dates, now.Add(-time.Duration(r.float()*60*24*float64(time.Hour))))
			views = append(views, r.intn(500))
		}
	}
	if err := inChunks(len(owners), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Post" (owner, description, date, views) SELECT * FROM unnest($1::int[], $2::text[], $3::timestamp[], $4::int[])`, owners[a:b], texts[a:b], dates[a:b], views[a:b])
		return err
	}); err != nil {
		return err
	}
	postIDs, err := intColumn(ctx, pool, `SELECT p.id FROM "Post" p JOIN "User" u ON u.id = p.owner WHERE u.login LIKE 'lt\_%' ORDER BY p.id`)
	if err != nil {
		return err
	}
	done()

	done = step("лайки и комментарии")
	var likeUsers, likePosts []int
	for _, id := range ids {
		for _, p := range sample(r, postIDs, likesPerUser) {
			likeUsers, likePosts = append(likeUsers, id), append(likePosts, p)
		}
	}
	if err := inChunks(len(likeUsers), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Like" ("userId", "postId") SELECT * FROM unnest($1::int[], $2::int[]) ON CONFLICT DO NOTHING`, likeUsers[a:b], likePosts[a:b])
		return err
	}); err != nil {
		return err
	}
	var cUsers, cPosts []int
	var cTexts []string
	for _, id := range ids {
		for range commentsPerUser {
			cUsers, cPosts, cTexts = append(cUsers, id), append(cPosts, pick(r, postIDs)), append(cTexts, r.sentence(3, 15))
		}
	}
	if err := inChunks(len(cUsers), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Comment" ("userId", "postId", text) SELECT * FROM unnest($1::int[], $2::int[], $3::text[])`, cUsers[a:b], cPosts[a:b], cTexts[a:b])
		return err
	}); err != nil {
		return err
	}
	done()

	done = step("диалоги и сообщения")
	pairs := map[[2]int]struct{}{}
	for _, id := range ids {
		for _, other := range sample(r, others(id), peersPerUser) {
			pairs[[2]int{min(id, other), max(id, other)}] = struct{}{}
		}
	}
	pairList := make([][2]int, 0, len(pairs))
	for p := range pairs {
		pairList = append(pairList, p)
	}
	sort.Slice(pairList, func(i, j int) bool {
		return pairList[i][0] < pairList[j][0] || pairList[i][0] == pairList[j][0] && pairList[i][1] < pairList[j][1]
	})
	as, bs := make([]int, len(pairList)), make([]int, len(pairList))
	for i, p := range pairList {
		as[i], bs[i] = p[0], p[1]
	}
	if err := inChunks(len(as), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Conversation" ("userAId", "userBId") SELECT * FROM unnest($1::int[], $2::int[])`, as[a:b], bs[a:b])
		return err
	}); err != nil {
		return err
	}
	convRows, err := pool.Query(ctx, `SELECT id, "userAId", "userBId" FROM "Conversation" WHERE "userAId" IN (SELECT id FROM "User" WHERE login LIKE 'lt\_%') ORDER BY id`)
	if err != nil {
		return err
	}
	var mConv, mSender []int
	var mText []string
	var mDate []time.Time
	conversations := 0
	for convRows.Next() {
		var id, a, b int
		if err := convRows.Scan(&id, &a, &b); err != nil {
			return err
		}
		conversations++
		for i := range messagesPerDialog {
			sender := b
			if r.float() < 0.5 {
				sender = a
			}
			mConv, mSender = append(mConv, id), append(mSender, sender)
			mText = append(mText, r.sentence(1, 20))
			mDate = append(mDate, now.Add(-time.Duration(messagesPerDialog-i)*10*time.Minute))
		}
	}
	convRows.Close()
	if err := inChunks(len(mConv), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Message" ("conversationId", "senderId", text, date) SELECT * FROM unnest($1::int[], $2::int[], $3::text[], $4::timestamp[])`, mConv[a:b], mSender[a:b], mText[a:b], mDate[a:b])
		return err
	}); err != nil {
		return err
	}
	// Последнее сообщение и время диалога — как после настоящей переписки
	if _, err := pool.Exec(ctx, `UPDATE "Conversation" c SET "lastMessageId" = m.max_id, "lastMessageAt" = m.max_date
		FROM (SELECT "conversationId", MAX(id) AS max_id, MAX(date) AS max_date FROM "Message" GROUP BY "conversationId") m
		WHERE m."conversationId" = c.id AND c."userAId" = ANY($1)`, ids); err != nil {
		return err
	}
	done()

	done = step("уведомления")
	var nUser, nActor, nPost []int
	var nRead []*time.Time
	for _, id := range ids {
		for range notificationsPerUser {
			nUser, nActor, nPost = append(nUser, id), append(nActor, pick(r, ids)), append(nPost, pick(r, postIDs))
			var read *time.Time
			if r.float() < 0.6 {
				read = &now
			}
			nRead = append(nRead, read)
		}
	}
	if err := inChunks(len(nUser), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "Notification" ("userId", "actorId", type, "postId", "readAt") SELECT u, ac, 'like', p, rd FROM unnest($1::int[], $2::int[], $3::int[], $4::timestamp[]) AS t(u, ac, p, rd)`, nUser[a:b], nActor[a:b], nPost[a:b], nRead[a:b])
		return err
	}); err != nil {
		return err
	}
	done()

	done = step("каталог аниме")
	releaseIDs, episodes, genreIDs, err := seedAnime(ctx, pool, r, ids, now)
	if err != nil {
		return err
	}
	done()

	peers := map[int][]int{}
	for _, p := range pairList {
		peers[p[0]] = append(peers[p[0]], p[1])
		peers[p[1]] = append(peers[p[1]], p[0])
	}
	for i := range sessions {
		sessions[i].Peers = peers[sessions[i].ID]
		if sessions[i].Peers == nil {
			sessions[i].Peers = []int{}
		}
	}
	fixtures := map[string]any{
		"createdAt":  now.UTC().Format(time.RFC3339),
		"users":      sessions,
		"postIds":    sample(r, postIDs, 2000),
		"releaseIds": releaseIDs,
		"episodes":   episodes,
		"genreIds":   genreIDs,
	}
	data, err := json.Marshal(fixtures)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, data, 0o600); err != nil {
		return err
	}
	abs, _ := filepath.Abs(out)
	fmt.Printf("Готово: %d пользователей, %d постов, %d диалогов, %d релизов → %s\n", len(ids), len(postIDs), conversations, len(releaseIDs), abs)
	return nil
}

func seedAnime(ctx context.Context, pool *pgxpool.Pool, r *rng, ids []int, now time.Time) ([]int, map[int][]int, []int, error) {
	// Постер берём у существующего релиза, чтобы картинки на страницах не были битыми
	var poster string
	_ = pool.QueryRow(ctx, `SELECT poster FROM "AnimeRelease" WHERE poster <> '' LIMIT 1`).Scan(&poster)
	genreIDs := make([]int, genres)
	for i := range genres {
		name := fmt.Sprintf("LT Жанр %d", i+1)
		if err := pool.QueryRow(ctx, `INSERT INTO "AnimeGenre" (name) VALUES ($1) ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING id`, name).Scan(&genreIDs[i]); err != nil {
			return nil, nil, nil, err
		}
	}
	seasons := []string{"Зима", "Весна", "Лето", "Осень"}
	releaseIDs := make([]int, 0, releases)
	episodes := map[int][]int{}
	for i := range releases {
		franchise := ""
		if i%10 == 0 {
			franchise = fmt.Sprintf("%s Франшиза %d", releaseMark, i/10+1)
		}
		title := strings.TrimSuffix(r.sentence(1, 4), ".")
		var id int
		if err := pool.QueryRow(ctx, `INSERT INTO "AnimeRelease" (title, "originalTitle", description, year, season, type, "ageRating", status, poster, franchise, "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now()) RETURNING id`,
			fmt.Sprintf("%s %s %d", releaseMark, title, i+1), fmt.Sprintf("Loadtest %d", i+1), r.sentence(20, 60),
			2000+r.intn(27), pick(r, seasons), pick(r, []string{"ТВ", "ONA", "OVA", "Фильм"}),
			pick(r, []string{"12+", "16+", "18+"}), pick(r, []string{"ongoing", "completed", "announced"}), poster, franchise,
		).Scan(&id); err != nil {
			return nil, nil, nil, err
		}
		releaseIDs = append(releaseIDs, id)
		if _, err := pool.Exec(ctx, `INSERT INTO "_AnimeReleaseGenres" ("A", "B") SELECT g, $2 FROM unnest($1::int[]) AS g`, sample(r, genreIDs, 3), id); err != nil {
			return nil, nil, nil, err
		}
		// Видео не указываем: файлы тестам не нужны, а нарезка пропускает серии без видео
		numbers := make([]int, episodesPerRelease)
		titles := make([]string, episodesPerRelease)
		published := make([]time.Time, episodesPerRelease)
		for n := range episodesPerRelease {
			numbers[n] = n + 1
			titles[n] = r.sentence(2, 5)
			published[n] = now.Add(-time.Duration(episodesPerRelease-n)*7*24*time.Hour - time.Duration(i)*time.Hour)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO "AnimeEpisode" ("releaseId", number, title, duration, "publishedAt")
			SELECT $1, n, t, '24:00', p FROM unnest($2::int[], $3::text[], $4::timestamp[]) AS x(n, t, p)`, id, numbers, titles, published); err != nil {
			return nil, nil, nil, err
		}
		eps, err := intColumn(ctx, pool, `SELECT id FROM "AnimeEpisode" WHERE "releaseId" = $1 ORDER BY number`, id)
		if err != nil {
			return nil, nil, nil, err
		}
		episodes[id] = eps
		if i%4 == 0 {
			air := now.Add(time.Duration(r.intn(3)-1) * 24 * time.Hour)
			if _, err := pool.Exec(ctx, `INSERT INTO "AnimeScheduleEntry" ("releaseId", "episodeNumber", "airAt") VALUES ($1, $2, $3)`, id, episodesPerRelease+1, air); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	// Прогресс просмотра: блок «Продолжить просмотр» у вошедших
	var pUser, pRelease, pEpisode []int
	var pPos []float64
	for _, uid := range ids {
		for _, rel := range sample(r, releaseIDs, 5) {
			pUser, pRelease, pEpisode = append(pUser, uid), append(pRelease, rel), append(pEpisode, pick(r, episodes[rel]))
			pPos = append(pPos, float64(r.intn(1400)))
		}
	}
	if err := inChunks(len(pUser), func(a, b int) error {
		_, err := pool.Exec(ctx, `INSERT INTO "AnimeWatchProgress" ("userId", "releaseId", "episodeId", position, duration, "updatedAt")
			SELECT u, rl, e, p, 1440, now() FROM unnest($1::int[], $2::int[], $3::int[], $4::float8[]) AS t(u, rl, e, p) ON CONFLICT DO NOTHING`,
			pUser[a:b], pRelease[a:b], pEpisode[a:b], pPos[a:b])
		return err
	}); err != nil {
		return nil, nil, nil, err
	}
	return releaseIDs, episodes, genreIDs, nil
}

func intColumn(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) ([]int, error) {
	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
