package post

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Разметка текста: упоминания @логин и хэштеги #тег. Правила те же, что у клиента
// (client/src/shared/ui/rich-text/marks.ts) — что сервер сохранил, то клиент и подсветит:
//   - ссылки (http(s)://, www.) разбираются первыми: @ и # внутри адреса — часть адреса;
//   - @ и # считаются, только если перед ними начало текста или не буква/цифра/«_»
//     (почта a@b.ru и «C#» не упоминание и не тег);
//   - логин — всё до пробела (логины бывают любыми: bot#123, Admin[F.I.D.]); знаки в конце
//     («@vasya,», «(@sakura)») могут относиться и к предложению, поэтому у упоминания несколько
//     вариантов логина — от целого слова до слова без знаков в конце, и берётся самый длинный,
//     который есть среди пользователей (MentionLogins);
//   - тег — буквы, цифры и «_», хотя бы одна буква, не длиннее MaxTagLength; хранится в нижнем регистре.

const (
	// MaxTagLength — длиннее тег не считается тегом.
	MaxTagLength = 64
	// maxLoginLength — длиннее логин не ищем.
	maxLoginLength = 64
	// maxMentions, maxTags — сколько разных упоминаний и тегов берётся из одного текста (защита от рассылки).
	maxMentions = 20
	maxTags     = 30
)

// Пробелы — как \s в JavaScript (в Go \s только ASCII): ещё \v, неразрывные и прочие пробелы Unicode, BOM.
var markToken = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s\v\p{Z}\x{FEFF}<>"']+|@[^\s\v\p{Z}\x{FEFF}<>"'@]+|#[\p{L}\p{N}_]+`)

// Marks — что нашлось в тексте: логины и теги в нижнем регистре, без повторов, в порядке появления.
type Marks struct {
	// Mentions — логин каждого упоминания без знаков в конце (самый короткий вариант).
	Mentions []string
	// MentionLogins — варианты логина каждого упоминания из Mentions, от самого длинного.
	MentionLogins [][]string
	Tags          []string
}

// loginVariants — варианты логина упоминания: всё слово, потом без последнего знака, и так, пока
// в конце не останется буква, цифра или «_». «admin[f.i.d.],» → «admin[f.i.d.],», «admin[f.i.d.]»,
// «admin[f.i.d.», «admin[f.i.d». Пусто, если букв и цифр нет совсем.
func loginVariants(body string) []string {
	out := []string{}
	for body != "" {
		if utf8.RuneCountInString(body) <= maxLoginLength {
			out = append(out, body)
		}
		last, size := utf8.DecodeLastRuneInString(body)
		if isWordRune(last) {
			return out
		}
		body = body[:len(body)-size]
	}
	// Одни знаки без букв и цифр («@.», «@!») — не упоминание
	return nil
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

func isASCIIWord(r rune) bool {
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// ParseMarks разбирает текст на упоминания и теги.
func ParseMarks(text string) Marks {
	m := Marks{Mentions: []string{}, MentionLogins: [][]string{}, Tags: []string{}}
	seenLogin, seenTag := map[string]bool{}, map[string]bool{}
	pos := 0
	for pos < len(text) {
		loc := markToken.FindStringIndex(text[pos:])
		if loc == nil {
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		token := text[start:end]
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if start == 0 {
			prev = ' '
		}
		switch token[0] {
		case '@':
			if isWordRune(prev) {
				pos = start + 1
				continue
			}
			variants := loginVariants(strings.ToLower(token[1:]))
			if len(variants) > 0 {
				login := variants[len(variants)-1]
				if !seenLogin[login] && len(m.Mentions) < maxMentions {
					seenLogin[login] = true
					m.Mentions = append(m.Mentions, login)
					m.MentionLogins = append(m.MentionLogins, variants)
				}
			}
		case '#':
			if isWordRune(prev) || prev == '&' {
				pos = start + 1
				continue
			}
			if tag, ok := NormalizeTag(token[1:]); ok && !seenTag[tag] && len(m.Tags) < maxTags {
				seenTag[tag] = true
				m.Tags = append(m.Tags, tag)
			}
		default: // ссылка: начало слова, как \b у клиента
			if isASCIIWord(prev) {
				pos = start + 1
				continue
			}
		}
		pos = end
	}
	return m
}

// NormalizeTag — тег в том виде, в каком он хранится (без #, в нижнем регистре); ok = false, если это не тег.
func NormalizeTag(raw string) (string, bool) {
	tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	if tag == "" || utf8.RuneCountInString(tag) > MaxTagLength {
		return "", false
	}
	letter := false
	for _, r := range tag {
		if !isWordRune(r) {
			return "", false
		}
		letter = letter || unicode.IsLetter(r)
	}
	return tag, letter
}
