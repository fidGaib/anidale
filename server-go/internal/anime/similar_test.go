package anime_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"anidale/internal/anime"
	"anidale/internal/testenv"
)

// fakeEmbedder — вектор по ключевым словам: тексты с общими словами близки.
type fakeEmbedder struct {
	mu    sync.Mutex
	texts []string
}

var embedWords = []string{"космос", "пираты", "школа", "романтика", "демоны", "повар"}

func (e *fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.mu.Lock()
	e.texts = append(e.texts, texts...)
	e.mu.Unlock()
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v := make([]float32, len(embedWords)+1)
		v[len(embedWords)] = 0.1 // у всех текстов немного общего
		low := strings.ToLower(t)
		for j, w := range embedWords {
			if strings.Contains(low, w) {
				v[j] = 1
			}
		}
		out[i] = v
	}
	return out, nil
}

func (e *fakeEmbedder) saw(substr string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.texts {
		if strings.Contains(t, substr) {
			return true
		}
	}
	return false
}

// embedAll досчитывает все векторы.
func embedAll(t *testing.T, s *anime.Service) {
	t.Helper()
	for range 10000 {
		n, err := s.EmbedBatch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("векторы не кончаются")
}

func describe(f fixture, t *testing.T, r *anime.Release, description string, genres ...string) {
	t.Helper()
	if _, err := f.s.SaveRelease(f.actx, anime.ReleaseInput{ID: &r.ID, Title: r.Title, Description: &description, Year: 2024,
		Season: "Осень", Type: "ТВ", AgeRating: "16+", Status: "ongoing", IsPublished: ptr(true), Genres: genres}); err != nil {
		t.Fatal(err)
	}
}

func ids(list []anime.Release) []int {
	out := make([]int, len(list))
	for i, r := range list {
		out[i] = r.ID
	}
	return out
}

func TestSimilarByMeaning(t *testing.T) {
	f := newFixture(t)
	tag := fmt.Sprintf("Похожее%d", time.Now().UnixNano())
	g1, g2 := tag+"-фантастика", tag+"-драма"

	target := f.release(t, tag+" цель", g1)
	describe(f, t, target, "Пираты бороздят космос в поисках сокровищ.", g1)
	byText := f.release(t, tag+" по смыслу", g2)
	describe(f, t, byText, "Космос, пираты и погоня за наградой.", g2)
	byGenre := f.release(t, tag+" по жанру", g1)
	describe(f, t, byGenre, "Школа и романтика в маленьком городе.", g1)

	// Без ИИ — только жанры: похож релиз того же жанра
	plain, err := f.s.Similar(testenv.Guest(t), target, 6)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(plain); len(got) == 0 || got[0] != byGenre.ID {
		t.Fatalf("без ИИ: %v, ждали первым %d", got, byGenre.ID)
	}

	// С ИИ: первый запрос ставит релиз в очередь, вектор считается в первую очередь
	emb := &fakeEmbedder{}
	f.s.SetEmbedder(emb, 1_000_000)
	other := f.release(t, tag+" другой", g2)
	describe(f, t, other, "Повар открывает ресторан.", g2)
	if _, err := f.s.Similar(testenv.Guest(t), other, 5); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.EmbedBatch(context.Background()); err != nil || n == 0 || !emb.saw("Повар открывает ресторан") {
		t.Fatalf("релиз из очереди не посчитан первым: %d, %v", n, err)
	}
	embedAll(t, f.s)

	smart, err := f.s.Similar(testenv.Guest(t), target, 7) // другой limit — мимо кэша
	if err != nil {
		t.Fatal(err)
	}
	got := ids(smart)
	if len(got) < 2 || got[0] != byText.ID {
		t.Fatalf("с ИИ: %v, ждали первым %d", got, byText.ID)
	}
	for _, id := range got {
		if id == target.ID {
			t.Error("релиз похож сам на себя")
		}
	}

	// Правка описания — вектор пересчитывается
	describe(f, t, byGenre, "Демоны захватили школу.", g1)
	embedAll(t, f.s)
	if !emb.saw("Демоны захватили школу") {
		t.Error("после правки вектор не пересчитан")
	}

	// Суточный лимит: сегодня уже посчитаны векторы — с лимитом 1 больше не считаем
	describe(f, t, byText, "Новое описание про космос.", g2)
	f.s.SetEmbedder(emb, 1)
	if n, err := f.s.EmbedBatch(context.Background()); err != nil || n != 0 {
		t.Errorf("лимит не соблюдён: %d, %v", n, err)
	}
}
