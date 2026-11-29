package article

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"anidale/internal/platform/apperr"
)

// Предельные размеры статьи: защита от гигантских запросов и мусора в базе.
const (
	maxTitle     = 120
	maxBlocks    = 300
	maxText      = 5000
	maxListItems = 50
	maxListItem  = 500
	maxCaption   = 200
	maxTotalText = 60000
	maxImages    = 30
	maxExcerpt   = 160
)

// Block — блок статьи в том виде, в котором он хранится в базе (JSON с теми же ключами, что писал Node).
// Картинка до сохранения ссылается на загруженный файл по номеру (File).
type Block struct {
	Type    string
	Text    string
	Items   []string
	Src     string
	Small   string
	Caption string
	File    *int
}

// MarshalJSON — ключи в том же порядке и том же наборе, что у прежнего сервера.
func (b Block) MarshalJSON() ([]byte, error) {
	switch b.Type {
	case "list":
		return encode(struct {
			Type  string   `json:"type"`
			Items []string `json:"items"`
		}{b.Type, b.Items})
	case "image":
		return encode(struct {
			Type    string `json:"type"`
			Src     string `json:"src"`
			Small   string `json:"small"`
			Caption string `json:"caption"`
		}{b.Type, b.Src, b.Small, b.Caption})
	default:
		return encode(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{b.Type, b.Text})
	}
}

// encode — JSON без экранирования <, > и &, как JSON.stringify.
func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// StoredImage — картинка статьи, уже лежащая в хранилище.
type StoredImage struct {
	Src   string
	Small string
}

var errUnreadable = apperr.New("Не удалось прочитать содержимое статьи")

func runes(s string) int { return utf8.RuneCountInString(s) }

func cleanText(value any, max int, tooLong string) (string, error) {
	s, ok := value.(string)
	if !ok {
		return "", nil
	}
	text := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
	if runes(text) > max {
		return "", apperr.New(tooLong)
	}
	return text, nil
}

// cleanTitle — заголовок обязателен и не длиннее предела.
func cleanTitle(value string) (string, error) {
	title := strings.Join(strings.Fields(value), " ")
	if title == "" {
		return "", apperr.New("Введите заголовок статьи")
	}
	if runes(title) > maxTitle {
		return "", apperr.Newf("Заголовок длиннее %d символов", maxTitle)
	}
	return title, nil
}

// parseContent проверяет содержимое, пришедшее от клиента JSON-строкой, и приводит его к единому виду.
// Пустые абзацы и списки отбрасываются. Картинка ссылается либо на загруженный файл по номеру,
// либо на картинку, которая уже есть в этой статье (при редактировании).
func parseContent(raw string, fileCount int, existing []StoredImage) ([]Block, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var items []any
	if err := dec.Decode(&items); err != nil {
		return nil, errUnreadable
	}
	if len(items) > maxBlocks {
		return nil, apperr.New("Статья слишком длинная")
	}
	var blocks []Block
	usedFiles := map[int]bool{}
	total, images := 0, 0
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, errUnreadable
		}
		kind, _ := obj["type"].(string)
		switch kind {
		case "p", "h", "quote":
			text, err := cleanText(obj["text"], maxText, "Абзац слишком длинный")
			if err != nil {
				return nil, err
			}
			total += runes(text)
			if text != "" {
				blocks = append(blocks, Block{Type: kind, Text: text})
			}
		case "list":
			list, ok := obj["items"].([]any)
			if !ok {
				return nil, errUnreadable
			}
			if len(list) > maxListItems {
				return nil, apperr.New("В списке слишком много пунктов")
			}
			var clean []string
			for _, entry := range list {
				text, err := cleanText(entry, maxListItem, "Пункт списка слишком длинный")
				if err != nil {
					return nil, err
				}
				if text != "" {
					clean = append(clean, text)
					total += runes(text)
				}
			}
			if len(clean) > 0 {
				blocks = append(blocks, Block{Type: "list", Items: clean})
			}
		case "image":
			images++
			if images > maxImages {
				return nil, apperr.Newf("В статье не больше %d картинок", maxImages)
			}
			caption, err := cleanText(obj["caption"], maxCaption, "Подпись к картинке слишком длинная")
			if err != nil {
				return nil, err
			}
			if num, ok := obj["file"].(json.Number); ok {
				file, err := num.Int64()
				if err != nil || file < 0 || int(file) >= fileCount {
					return nil, apperr.New("Картинка не найдена среди загруженных файлов")
				}
				if usedFiles[int(file)] {
					return nil, apperr.New("Один файл нельзя использовать дважды")
				}
				usedFiles[int(file)] = true
				f := int(file)
				blocks = append(blocks, Block{Type: "image", File: &f, Caption: caption})
				continue
			}
			src, _ := obj["src"].(string)
			var known *StoredImage
			for i := range existing {
				if existing[i].Src == src {
					known = &existing[i]
					break
				}
			}
			if known == nil {
				return nil, apperr.New("Картинка не найдена в статье")
			}
			blocks = append(blocks, Block{Type: "image", Src: known.Src, Small: known.Small, Caption: caption})
		default:
			return nil, apperr.New("Неизвестный тип блока статьи")
		}
	}
	if total > maxTotalText {
		return nil, apperr.New("Статья слишком длинная")
	}
	if len(blocks) == 0 {
		return nil, apperr.New("Статья пуста")
	}
	return blocks, nil
}

// makeExcerpt — начало статьи для карточки на стене: первый абзац (или цитата), в одну строку.
func makeExcerpt(blocks []Block) string {
	text := ""
	for _, kind := range []string{"p", "quote"} {
		found := false
		for _, b := range blocks {
			if b.Type == kind {
				text, found = b.Text, true
				break
			}
		}
		if found {
			break
		}
	}
	flat := strings.Join(strings.Fields(text), " ")
	if r := []rune(flat); len(r) > maxExcerpt {
		return strings.TrimRight(string(r[:maxExcerpt-1]), " \t\n") + "…"
	}
	return flat
}

// storedImages — картинки, которые есть в сохранённом содержимом.
func storedImages(content string) []StoredImage {
	var blocks []struct {
		Type  string `json:"type"`
		Src   string `json:"src"`
		Small string `json:"small"`
	}
	if json.Unmarshal([]byte(content), &blocks) != nil {
		return nil
	}
	var out []StoredImage
	for _, b := range blocks {
		if b.Type == "image" {
			out = append(out, StoredImage{Src: b.Src, Small: b.Small})
		}
	}
	return out
}
