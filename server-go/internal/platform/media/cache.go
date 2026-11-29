package media

import (
	"context"
	"encoding/hex"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Кэш готовых картинок по хешу исходника (таблица "ImageCache").
//
// Имя файлов картинки — хеш сжатого результата, поэтому одинаковые картинки и так лежат одним набором
// файлов. Но чтобы узнать это имя, картинку приходится сжать (полсекунды и больше). Кэш запоминает,
// во что превратился исходник с таким sha256, и повторная загрузка той же картинки (мем, репост,
// та же аватарка) не идёт ни в media, ни в бакет.

// UseCache подключает кэш. Без него каждая загрузка сжимается заново, как раньше.
func (c *Client) UseCache(pool *pgxpool.Pool) { c.cache = pool }

// cacheKey — ключ записи; "" — эту загрузку не кэшируем (кэша нет или каталог зашифрован:
// у вложений сообщений свой учёт и права).
func (c *Client) cacheKey(sum []byte, dir string, avatar bool) string {
	if c.cache == nil || c.files.Sealed(dir) {
		return ""
	}
	kind := "image"
	if avatar {
		kind = "avatar"
	}
	return hex.EncodeToString(sum) + "|" + dir + "|" + kind
}

// cached — готовая картинка по ключу, если её файлы ещё на месте. Устаревшую запись удаляет.
// Любая ошибка — промах: картинка просто сожмётся заново.
func (c *Client) cached(ctx context.Context, key string) (SavedImage, bool) {
	if key == "" {
		return SavedImage{}, false
	}
	var img SavedImage
	err := c.cache.QueryRow(ctx,
		`SELECT medium, small, vertical, type, width, height FROM "ImageCache" WHERE key = $1`, key,
	).Scan(&img.Medium, &img.Small, &img.Vertical, &img.Type, &img.Width, &img.Height)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			c.log.Warn("кэш картинок недоступен", "err", err)
		}
		return SavedImage{}, false
	}
	for _, stem := range img.Paths() {
		if stem == "" {
			continue
		}
		ok, err := c.files.Exists(ctx, stem+".webp")
		if err != nil {
			return SavedImage{}, false
		}
		if !ok {
			// Файлы удалили, когда картинка стала никому не нужна: запись больше не верна
			_, _ = c.cache.Exec(context.WithoutCancel(ctx), `DELETE FROM "ImageCache" WHERE key = $1`, key)
			return SavedImage{}, false
		}
	}
	return img, true
}

// remember запоминает готовую картинку. Ошибка не мешает загрузке: в худшем случае сожмём ещё раз.
func (c *Client) remember(ctx context.Context, key string, img SavedImage) {
	if key == "" {
		return
	}
	_, err := c.cache.Exec(context.WithoutCancel(ctx), `
		INSERT INTO "ImageCache" (key, medium, small, vertical, type, width, height)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (key) DO UPDATE SET medium = EXCLUDED.medium, small = EXCLUDED.small,
			vertical = EXCLUDED.vertical, type = EXCLUDED.type, width = EXCLUDED.width, height = EXCLUDED.height`,
		key, img.Medium, img.Small, img.Vertical, img.Type, img.Width, img.Height)
	if err != nil {
		c.log.Warn("не удалось запомнить картинку в кэше", "err", err)
	}
}
