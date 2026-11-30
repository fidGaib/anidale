package post

import (
	"slices"
	"strings"
	"testing"
)

func TestParseMarks(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		mentions []string
		tags     []string
	}{
		{"пусто", "", nil, nil},
		{"обычный текст", "просто текст без разметки", nil, nil},
		{"упоминание и тег", "Привет, @Sakura! Смотрим #Фрирен вечером", []string{"sakura"}, []string{"фрирен"}},
		{"в начале текста", "@naruto #аниме", []string{"naruto"}, []string{"аниме"}},
		{"точка и дефис в конце — конец предложения", "спасибо @vasya. и @petya- тоже", []string{"vasya", "petya"}, nil},
		{"точка и дефис внутри логина", "@kot.ya-2 привет", []string{"kot.ya-2"}, nil},
		{"логин по умолчанию с #", "@bot#123 привет", []string{"bot#123"}, nil},
		{"почта не упоминание", "пиши на mail@example.com", nil, nil},
		{"C# и номер не теги", "люблю C# и #2024 и #_", nil, nil},
		{"цифры с буквой — тег", "#2024год", nil, []string{"2024год"}},
		{"html-сущность не тег", "&#123;", nil, nil},
		{"повторы без учёта регистра", "#Аниме #аниме @A @a", []string{"a"}, []string{"аниме"}},
		{"после знаков препинания", "(@sakura) [#тег], «#цитата»", []string{"sakura"}, []string{"тег", "цитата"}},
		{"перенос строки", "строка\n#тег\n@login", []string{"login"}, []string{"тег"}},
		{"тег обрывается на знаке", "#тег-второй #тег.", nil, []string{"тег"}},
		{"внутри ссылки — часть адреса", "https://example.com/@user/#anchor и www.site.ru/#x", nil, nil},
		{"после ссылки", "https://example.com @user #tag", []string{"user"}, []string{"tag"}},
		{"ссылка не с начала слова", "xhttps://a.com/#t", nil, []string{"t"}},
		{"неразрывный пробел заканчивает ссылку", "www.a.ru #тег", nil, []string{"тег"}},
		{"@ без логина", "@ и # и @. и #.", nil, nil},
		{"двойные знаки", "@@kot ##tag", []string{"kot"}, []string{"tag"}},
		{"знаки в логине — до пробела, в конце отрезаны", "привет @Admin[F.I.D.], как дела", []string{"admin[f.i.d"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := ParseMarks(c.text)
			if !slices.Equal(m.Mentions, orNil(c.mentions)) {
				t.Errorf("упоминания %q: %q, ждали %q", c.text, m.Mentions, c.mentions)
			}
			if !slices.Equal(m.Tags, orNil(c.tags)) {
				t.Errorf("теги %q: %q, ждали %q", c.text, m.Tags, c.tags)
			}
		})
	}
}

// Варианты логина: от целого слова до слова без знаков в конце; длинный проверяется первым.
func TestLoginVariants(t *testing.T) {
	m := ParseMarks("привет @Admin[F.I.D.], и @vasya!")
	want := [][]string{{"admin[f.i.d.],", "admin[f.i.d.]", "admin[f.i.d.", "admin[f.i.d"}, {"vasya!", "vasya"}}
	if len(m.MentionLogins) != len(want) {
		t.Fatalf("варианты: %q", m.MentionLogins)
	}
	for i := range want {
		if !slices.Equal(m.MentionLogins[i], want[i]) {
			t.Errorf("варианты %d: %q, ждали %q", i, m.MentionLogins[i], want[i])
		}
	}
}

func orNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestParseMarksLimits(t *testing.T) {
	long := strings.Repeat("я", MaxTagLength)
	if m := ParseMarks("#" + long); !slices.Equal(m.Tags, []string{long}) {
		t.Errorf("тег предельной длины: %q", m.Tags)
	}
	if m := ParseMarks("#" + long + "я"); len(m.Tags) != 0 {
		t.Errorf("слишком длинный тег: %q", m.Tags)
	}
	var b strings.Builder
	for i := range 50 {
		b.WriteString(" @u" + strings.Repeat("x", i) + " #t" + strings.Repeat("x", i))
	}
	m := ParseMarks(b.String())
	if len(m.Mentions) != maxMentions || len(m.Tags) != maxTags {
		t.Errorf("ограничения: %d упоминаний, %d тегов", len(m.Mentions), len(m.Tags))
	}
}

func TestNormalizeTag(t *testing.T) {
	for in, want := range map[string]string{"#Аниме": "аниме", " Naruto ": "naruto", "тег_2": "тег_2"} {
		if got, ok := NormalizeTag(in); !ok || got != want {
			t.Errorf("%q → %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "#", "123", "два слова", "тег!", "<script>"} {
		if got, ok := NormalizeTag(bad); ok {
			t.Errorf("%q принят как %q", bad, got)
		}
	}
}
