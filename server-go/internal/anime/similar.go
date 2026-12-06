package anime

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"anidale/internal/anime/animedb"
	"anidale/internal/platform/cache"
)

// ---------- «Похожее» ----------
//
// Похожие релизы — смесь трёх сигналов:
//   - смысл описания: вектор GigaChat Embeddings (если ключ есть), близость по косинусу;
//   - общие жанры;
//   - «кто смотрел этот, смотрел и тот» (списки пользователей).
// Плюс подъём релизов той же франшизы. Без ИИ остаются жанры, списки и франшиза.
//
// Векторы хранятся в "AnimeEmbedding" сжатыми до int8 (1 КБ на релиз) и держатся в памяти процесса:
// на весь каталог (десятки тысяч релизов) — десятки мегабайт, перебор — десятки миллисекунд.
// Фоновая очередь (RunEmbeddings) считает недостающие векторы, не больше EmbedDailyLimit в сутки:
// сначала релизы, которые открывали, потом самые высоко оценённые.

// Embedder — сервис векторов текста (gigachat.Client).
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

const (
	// embedBatch — сколько текстов в одном запросе к GigaChat.
	embedBatch = 16
	// embedTextMax — длина текста для вектора (у модели ограничение по токенам).
	embedTextMax = 900
	// similarCandidates — сколько кандидатов берётся от каждого сигнала.
	similarCandidates = 60
	// indexReload — как часто перечитывать векторы из базы (снятые с публикации, правки из других процессов).
	indexReload = 30 * time.Minute
)

// SetEmbedder включает «Похожее» через ИИ; dailyLimit — сколько релизов считать за сутки (0 — 2000).
func (s *Service) SetEmbedder(e Embedder, dailyLimit int) {
	if dailyLimit <= 0 {
		dailyLimit = 2000
	}
	s.embedder, s.embedDaily = e, dailyLimit
}

// nudgeEmbeddings будит фоновую очередь векторов.
func (s *Service) nudgeEmbeddings() {
	select {
	case s.embedNudge <- struct{}{}:
	default:
	}
}

// ---------- Индекс векторов в памяти ----------

type vectorIndex struct {
	mu       sync.RWMutex
	loaded   bool
	loadedAt time.Time
	dim      int
	pos      map[int]int
	ids      []int
	vecs     []int8
	norms    []float32
}

// quantize сжимает вектор до int8: направление сохраняется, для косинуса масштаб не важен.
func quantize(v []float32) []byte {
	var peak float64
	for _, x := range v {
		peak = math.Max(peak, math.Abs(float64(x)))
	}
	out := make([]byte, len(v))
	if peak == 0 {
		return out
	}
	scale := 127 / peak
	for i, x := range v {
		out[i] = byte(int8(math.Round(float64(x) * scale)))
	}
	return out
}

func norm(v []int8) float32 {
	var sum int64
	for _, x := range v {
		sum += int64(x) * int64(x)
	}
	return float32(math.Sqrt(float64(sum)))
}

// put добавляет или заменяет вектор релиза.
func (ix *vectorIndex) put(id int, raw []byte) {
	if len(raw) == 0 {
		return
	}
	v := make([]int8, len(raw))
	for i, b := range raw {
		v[i] = int8(b)
	}
	if ix.dim == 0 {
		ix.dim = len(v)
	}
	if len(v) != ix.dim {
		return // другая модель — такие векторы не сравниваются
	}
	if ix.pos == nil {
		ix.pos = map[int]int{}
	}
	if p, ok := ix.pos[id]; ok {
		copy(ix.vecs[p*ix.dim:], v)
		ix.norms[p] = norm(v)
		return
	}
	ix.pos[id] = len(ix.ids)
	ix.ids = append(ix.ids, id)
	ix.vecs = append(ix.vecs, v...)
	ix.norms = append(ix.norms, norm(v))
}

type neighbour struct {
	id  int
	cos float32
}

// nearest — до k ближайших к релизу id (без него самого); nil — вектора у релиза нет.
func (ix *vectorIndex) nearest(id, k int) []neighbour {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	p, ok := ix.pos[id]
	if !ok || ix.norms[p] == 0 {
		return nil
	}
	q := ix.vecs[p*ix.dim : (p+1)*ix.dim]
	qn := ix.norms[p]
	top := make([]neighbour, 0, k+1)
	for i, other := range ix.ids {
		if i == p || ix.norms[i] == 0 {
			continue
		}
		v := ix.vecs[i*ix.dim : (i+1)*ix.dim]
		var dot int64
		for j := range q {
			dot += int64(q[j]) * int64(v[j])
		}
		cos := float32(dot) / (qn * ix.norms[i])
		if len(top) == k && cos <= top[k-1].cos {
			continue
		}
		at, _ := slices.BinarySearchFunc(top, cos, func(n neighbour, c float32) int {
			switch {
			case n.cos > c:
				return -1
			case n.cos < c:
				return 1
			}
			return 0
		})
		top = slices.Insert(top, at, neighbour{other, cos})
		if len(top) > k {
			top = top[:k]
		}
	}
	return top
}

// loadIndex читает все векторы опубликованных релизов.
func (s *Service) loadIndex(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `
		SELECT e."releaseId", e.vector FROM "AnimeEmbedding" e
		JOIN "AnimeRelease" r ON r.id = e."releaseId" WHERE r."isPublished"`)
	if err != nil {
		return err
	}
	fresh := &vectorIndex{}
	var id int
	var raw []byte
	if _, err := pgx.ForEachRow(rows, []any{&id, &raw}, func() error {
		fresh.put(id, raw)
		return nil
	}); err != nil {
		return err
	}
	ix := s.index
	ix.mu.Lock()
	ix.dim, ix.pos, ix.ids, ix.vecs, ix.norms = fresh.dim, fresh.pos, fresh.ids, fresh.vecs, fresh.norms
	ix.loaded, ix.loadedAt = true, time.Now()
	ix.mu.Unlock()
	return nil
}

// ---------- Фоновая очередь векторов ----------

// RunEmbeddings — фоновая очередь: загружает индекс и досчитывает векторы. Без Embedder сразу выходит.
func (s *Service) RunEmbeddings(ctx context.Context) {
	if s.embedder == nil {
		return
	}
	if err := s.loadIndex(ctx); err != nil {
		s.log.Warn("похожее: загрузка векторов", "err", err)
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if time.Since(s.index.loadedAt) > indexReload {
			if err := s.loadIndex(ctx); err != nil {
				s.log.Warn("похожее: загрузка векторов", "err", err)
			}
		}
		for {
			n, err := s.EmbedBatch(ctx)
			if err != nil {
				s.log.Warn("похожее: векторы GigaChat", "err", err)
				break
			}
			if n == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.embedNudge:
		}
	}
}

// embedText — что описывает релиз для вектора: названия, жанры, начало описания.
func embedText(title, original, genres, description string) string {
	var b strings.Builder
	b.WriteString(title)
	if original != "" && original != title {
		b.WriteString(" / " + original)
	}
	if genres != "" {
		b.WriteString(". Жанры: " + genres)
	}
	if d := strings.Join(strings.Fields(description), " "); d != "" {
		b.WriteString(". " + d)
	}
	r := []rune(b.String())
	if len(r) > embedTextMax {
		r = r[:embedTextMax]
	}
	return string(r)
}

// EmbedBatch считает векторы для следующей пачки релизов; 0 — делать нечего или исчерпан суточный лимит.
func (s *Service) EmbedBatch(ctx context.Context) (int, error) {
	if s.embedder == nil {
		return 0, nil
	}
	var today int
	if err := s.db.QueryRow(ctx, `SELECT count(*)::int FROM "AnimeEmbedding"
		WHERE "createdAt" >= date_trunc('day', now() AT TIME ZONE 'utc')`).Scan(&today); err != nil {
		return 0, err
	}
	take := min(embedBatch, s.embedDaily-today)
	if take <= 0 {
		return 0, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT r.id, r.title, r."originalTitle", r.description, r."updatedAt",
		       COALESCE((SELECT string_agg(g.name, ', ' ORDER BY g.name) FROM "_AnimeReleaseGenres" rg
		                 JOIN "AnimeGenre" g ON g.id = rg."A" WHERE rg."B" = r.id), '')
		FROM "AnimeRelease" r
		LEFT JOIN "AnimeEmbedding" e ON e."releaseId" = r.id
		LEFT JOIN "AnimeEmbeddingWanted" w ON w."releaseId" = r.id
		WHERE r."isPublished" AND (e."releaseId" IS NULL OR e."sourceUpdatedAt" < r."updatedAt")
		ORDER BY (w."releaseId" IS NOT NULL) DESC, w."wantedAt", r.score DESC, r.id
		LIMIT $1`, take)
	if err != nil {
		return 0, err
	}
	type item struct {
		id      int
		updated time.Time
		text    string
	}
	var items []item
	var it item
	var title, original, description, genres string
	if _, err := pgx.ForEachRow(rows, []any{&it.id, &title, &original, &description, &it.updated, &genres}, func() error {
		it.text = embedText(title, original, genres, description)
		items = append(items, it)
		return nil
	}); err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}
	texts := make([]string, len(items))
	for i, x := range items {
		texts[i] = x.text
	}
	vectors, err := s.embedder.Embed(ctx, texts)
	if err != nil {
		return 0, err
	}
	if len(vectors) != len(items) {
		return 0, fmt.Errorf("векторов %d, ждали %d", len(vectors), len(items))
	}
	for i, x := range items {
		raw := quantize(vectors[i])
		if _, err := s.db.Exec(ctx, `
			INSERT INTO "AnimeEmbedding" ("releaseId", vector, "sourceUpdatedAt") VALUES ($1, $2, $3)
			ON CONFLICT ("releaseId") DO UPDATE SET vector = EXCLUDED.vector, "sourceUpdatedAt" = EXCLUDED."sourceUpdatedAt",
			    "createdAt" = (now() AT TIME ZONE 'utc')`, x.id, raw, x.updated); err != nil {
			return 0, err
		}
		if _, err := s.db.Exec(ctx, `DELETE FROM "AnimeEmbeddingWanted" WHERE "releaseId" = $1`, x.id); err != nil {
			return 0, err
		}
		s.index.mu.Lock()
		s.index.put(x.id, raw)
		s.index.mu.Unlock()
	}
	return len(items), nil
}

// ---------- Подбор ----------

// Similar — похожие релизы, сначала самые близкие по смыслу, жанрам и зрителям; та же франшиза — выше.
func (s *Service) Similar(ctx context.Context, release *Release, limit int) ([]Release, error) {
	take := min(max(limit, 1), 24)
	return cache.Load(ctx, s.cache, fmt.Sprintf("similar:%d:%d", release.ID, take), func() ([]Release, error) {
		return s.similar(ctx, release, take)
	})
}

type candidate struct {
	emb, genres, cowatch float64
}

func (s *Service) similar(ctx context.Context, release *Release, take int) ([]Release, error) {
	cands := map[int]*candidate{}
	get := func(id int) *candidate {
		c := cands[id]
		if c == nil {
			c = &candidate{}
			cands[id] = c
		}
		return c
	}

	// 1. Смысл описания
	withAI := false
	if s.embedder != nil {
		near := s.index.nearest(release.ID, similarCandidates)
		if near == nil {
			// Вектора ещё нет — посчитаем в первую очередь
			if _, err := s.db.Exec(ctx, `INSERT INTO "AnimeEmbeddingWanted" ("releaseId") VALUES ($1) ON CONFLICT DO NOTHING`,
				release.ID); err == nil {
				s.nudgeEmbeddings()
			}
		} else {
			withAI = true
			best, floor := near[0].cos, near[len(near)-1].cos
			for _, n := range near {
				v := 1.0
				if best > floor {
					v = float64((n.cos - floor) / (best - floor))
				}
				get(n.id).emb = v
			}
		}
	}

	// 2. Общие жанры (кандидаты — прежний подбор по жанрам)
	byGenre, err := s.q.SimilarReleases(ctx, animedb.SimilarReleasesParams{ID: release.ID, Franchise: release.Franchise, Take: similarCandidates})
	if err != nil {
		return nil, err
	}
	for _, r := range byGenre {
		get(r.ID)
	}

	// 3. Кто смотрел этот, смотрел и те
	rows, err := s.db.Query(ctx, `
		SELECT b."releaseId", count(*)::int
		FROM "AnimeListEntry" a
		JOIN "AnimeListEntry" b ON b."userId" = a."userId" AND b."releaseId" <> a."releaseId"
		WHERE a."releaseId" = $1 AND a.status IN ('watching', 'completed')
		  AND b.status IN ('watching', 'completed') AND (b.score IS NULL OR b.score >= 6)
		GROUP BY b."releaseId" ORDER BY count(*) DESC LIMIT $2`, release.ID, similarCandidates)
	if err != nil {
		return nil, err
	}
	var id, n int
	maxCo := 0
	co := map[int]int{}
	if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error {
		co[id] = n
		maxCo = max(maxCo, n)
		return nil
	}); err != nil {
		return nil, err
	}
	for id, n := range co {
		get(id).cowatch = float64(n) / float64(maxCo)
	}
	if len(cands) == 0 {
		return []Release{}, nil
	}

	ids := make([]int, 0, len(cands))
	for id := range cands {
		ids = append(ids, id)
	}
	// Доля общих жанров
	if len(release.Genres) > 0 {
		rows, err := s.db.Query(ctx, `
			SELECT rg."B", count(*)::int FROM "_AnimeReleaseGenres" rg
			WHERE rg."B" = ANY($2::int[]) AND rg."A" IN (SELECT "A" FROM "_AnimeReleaseGenres" WHERE "B" = $1)
			GROUP BY rg."B"`, release.ID, ids)
		if err != nil {
			return nil, err
		}
		if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error {
			if c := cands[id]; c != nil {
				c.genres = float64(n) / float64(len(release.Genres))
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}

	found, err := s.q.PublishedReleasesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	score := func(r animedb.AnimeRelease) float64 {
		c := cands[r.ID]
		v := 0.6*c.genres + 0.4*c.cowatch
		if withAI {
			v = 0.5*c.emb + 0.25*c.genres + 0.25*c.cowatch
		}
		if release.Franchise != "" && r.Franchise == release.Franchise {
			v += 0.4
		}
		return v
	}
	slices.SortFunc(found, func(a, b animedb.AnimeRelease) int {
		sa, sb := score(a), score(b)
		switch {
		case sa > sb:
			return -1
		case sa < sb:
			return 1
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		return a.ID - b.ID
	})
	if len(found) > take {
		found = found[:take]
	}
	return s.cards(ctx, found)
}
