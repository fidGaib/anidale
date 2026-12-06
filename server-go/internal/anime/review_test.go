package anime_test

import (
	"strings"
	"testing"

	"anidale/internal/anime"
	"anidale/internal/testenv"
)

func TestReviews(t *testing.T) {
	f := newFixture(t)
	r := f.release(t, "Стальной алхимик")
	a, b := testenv.NewUser(t), testenv.NewUser(t)
	actx, bctx := testenv.Ctx(t, a), testenv.Ctx(t, b)
	long := strings.Repeat("Отличная история о братьях и цене ошибок. ", 5)

	// Проверки ввода
	if _, err := f.s.SaveReview(actx, anime.ReviewInput{ReleaseID: r.ID, Score: 9, Text: "коротко"}); !strings.HasPrefix(msg(err), "Рецензия — не короче") {
		t.Errorf("короткая рецензия: %v", err)
	}
	if _, err := f.s.SaveReview(actx, anime.ReviewInput{ReleaseID: r.ID, Score: 0, Text: long}); msg(err) != "Поставьте оценку от 1 до 10" {
		t.Errorf("оценка: %v", err)
	}
	if _, err := f.s.SaveReview(actx, anime.ReviewInput{ReleaseID: -1, Score: 9, Text: long}); msg(err) != "Релиз не найден" {
		t.Errorf("нет релиза: %v", err)
	}
	if _, err := f.s.SaveReview(testenv.Ctx(t, testenv.NewUser(t, testenv.Unverified())), anime.ReviewInput{ReleaseID: r.ID, Score: 9, Text: long}); err == nil {
		t.Error("рецензия без подтверждённой почты")
	}

	// Сохранение и правка: одна рецензия на человека, оценка уходит в список
	first, err := f.s.SaveReview(actx, anime.ReviewInput{ReleaseID: r.ID, Score: 9, Text: long})
	if err != nil || first.Score != 9 || first.Author.ID != a.ID {
		t.Fatalf("рецензия: %+v, %v", first, err)
	}
	edited, err := f.s.SaveReview(actx, anime.ReviewInput{ReleaseID: r.ID, Score: 8, Text: long + "Финал слабее.", Spoiler: true})
	if err != nil || edited.ID != first.ID || edited.Score != 8 || !edited.Spoiler {
		t.Fatalf("правка: %+v, %v", edited, err)
	}
	if entry, _ := f.s.MyListEntry(actx, r); entry == nil || entry.Score == nil || *entry.Score != 8 || entry.Status != "" {
		t.Errorf("оценка в списке: %+v", entry)
	}
	second, err := f.s.SaveReview(bctx, anime.ReviewInput{ReleaseID: r.ID, Score: 6, Text: long})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := f.s.ReviewsCount(testenv.Guest(t), r.ID); n != 2 {
		t.Errorf("количество: %d", n)
	}
	if mine, _ := f.s.MyReview(bctx, r.ID); mine == nil || mine.ID != second.ID {
		t.Errorf("моя рецензия: %+v", mine)
	}

	// «Полезно»: свою нельзя, чужую можно; top поднимает отмеченную
	if _, err := f.s.LikeReview(actx, first.ID, true); msg(err) != "Свою рецензию отметить нельзя" {
		t.Errorf("своя: %v", err)
	}
	liked, err := f.s.LikeReview(bctx, first.ID, true)
	if err != nil || liked.Likes != 1 || !liked.Liked {
		t.Fatalf("отметка: %+v, %v", liked, err)
	}
	if again, _ := f.s.LikeReview(bctx, first.ID, true); again.Likes != 1 {
		t.Error("отметка засчитана дважды")
	}
	top, err := f.s.Reviews(testenv.Guest(t), r.ID, anime.ReviewsTop, nil, nil)
	if err != nil || len(top) != 2 || top[0].ID != first.ID || top[0].Liked {
		t.Fatalf("top: %+v, %v", top, err)
	}
	fresh, _ := f.s.Reviews(testenv.Guest(t), r.ID, anime.ReviewsNew, nil, nil)
	if len(fresh) != 2 || fresh[0].ID != second.ID {
		t.Errorf("new: %+v", fresh)
	}
	if unliked, _ := f.s.LikeReview(bctx, first.ID, false); unliked.Likes != 0 {
		t.Error("отметка не снята")
	}
	if list, _ := f.s.UserReviews(testenv.Guest(t), a.ID, nil, nil); len(list) != 1 || list[0].ID != first.ID {
		t.Errorf("рецензии пользователя: %+v", list)
	}

	// Удалить чужую нельзя, администратор может
	if _, err := f.s.DeleteReview(bctx, first.ID); msg(err) != "Нет доступа" {
		t.Errorf("чужая: %v", err)
	}
	if ok, err := f.s.DeleteReview(f.actx, first.ID); !ok || err != nil {
		t.Fatalf("админ: %v", err)
	}
	if gone, _ := f.s.ReviewByID(testenv.Guest(t), first.ID); gone != nil {
		t.Error("рецензия не удалена")
	}
	// Оценка в списке после удаления рецензии остаётся
	if entry, _ := f.s.MyListEntry(actx, r); entry == nil || entry.Score == nil {
		t.Error("оценка пропала вместе с рецензией")
	}
}
