package moderation

import (
	"strings"
	"testing"

	"anidale/internal/anime"
	"anidale/internal/testenv"
	"anidale/internal/testenv/testsvc"
)

func TestReviewReport(t *testing.T) {
	d := testsvc.New(t)
	pool := testenv.DB(t)
	images, _ := testsvc.Media(t, d.Files)
	animeService := anime.NewService(pool, d.Redis, d.Users, d.Files.Full(""), images, testenv.Log())
	animeService.SetFiles(d.Files)
	animeService.SetImages(images)
	s := New(pool, d.Users, nil, animeService, nil, d.Limiter, testenv.Log())

	admin := testenv.Ctx(t, testenv.NewUser(t, testenv.Admin()))
	published := true
	rel, err := animeService.SaveRelease(admin, anime.ReleaseInput{Title: "Рецензируемое", Year: 2024, Season: "Осень",
		Type: "ТВ", AgeRating: "16+", Status: "ongoing", IsPublished: &published, Poster: testsvc.Image("постер")})
	if err != nil {
		t.Fatal(err)
	}
	author, reporter := testenv.NewUser(t), testenv.NewUser(t)
	review, err := animeService.SaveReview(testenv.Ctx(t, author), anime.ReviewInput{ReleaseID: rel.ID, Score: 2,
		Text: strings.Repeat("Купите у меня ключи дёшево, пишите в личку. ", 4)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Report(testenv.Ctx(t, author), TargetReview, review.ID, "spam"); msg(err) != "Нельзя пожаловаться на себя" {
		t.Errorf("на себя: %v", err)
	}
	if ok, err := s.Report(testenv.Ctx(t, reporter), TargetReview, review.ID, "spam"); !ok || err != nil {
		t.Fatalf("жалоба на рецензию: %v", err)
	}
	if ok, err := s.Resolve(admin, TargetReview, review.ID, ActionRemove); !ok || err != nil {
		t.Fatalf("удаление: %v", err)
	}
	if gone, _ := animeService.ReviewByID(testenv.Guest(t), review.ID); gone != nil {
		t.Error("рецензия не удалена")
	}
}
