package media

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/mediapb"
	"anidale/internal/platform/storage"
)

// tempDir — каталог хранилища для загрузок, которые ещё обрабатываются. Наружу не отдаётся:
// fileaccess не знает такой папки.
const tempDir = "tmp"

var (
	errUnavailable = apperr.New("Сервис обработки картинок недоступен, попробуйте чуть позже")
	errTooBig      = apperr.New("Картинка больше 2 ГБ")
)

// Client — сервис media на Rust (gRPC): картинки в webp и сжатие видео. Состояния у media нет:
// он пишет файлы в общее хранилище и возвращает пути, а база и очередь остаются здесь.
type Client struct {
	conn        *grpc.ClientConn
	api         mediapb.MediaClient
	files       *storage.Root
	log         *slog.Logger
	warnedProbe atomic.Bool
	cache       *pgxpool.Pool // nil — без кэша готовых картинок (cache.go)
}

// Dial не ждёт соединения: media может запуститься позже, вызовы подключатся сами.
// files — то же хранилище, что у media: картинка кладётся туда потоком, а media получает путь.
func Dial(addr string, files *storage.Root, log *slog.Logger) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, api: mediapb.NewMediaClient(conn), files: files, log: log}, nil
}

func (c *Client) Close() error { return c.conn.Close() }

// SavedImage — пути без расширения (на диске .webp). Small пуст у аватара.
type SavedImage struct {
	Medium   string
	Small    string
	Vertical bool
	Type     string
	// Width, Height — размер загруженной картинки, px.
	Width  int
	Height int
	// Original — исходный файл без сжатия (<medium>-orig.<формат>), если его просили сохранить.
	Original     string
	OriginalSize int64
}

// Paths — все файлы картинки, для удаления. Оригинал удаляется вместе с medium (storage.Remove).
func (s SavedImage) Paths() []string { return []string{s.Medium, s.Small} }

// SaveImage сохраняет загрузку в каталог dir ("posts/") в webp и AVIF разных размеров.
func (c *Client) SaveImage(ctx context.Context, src io.Reader, dir string, avatar bool) (SavedImage, error) {
	p, err := c.process(ctx, src, dir, avatar)
	if p.temp != "" {
		c.files.Remove(p.temp, "")
	}
	if err != nil || p.hit {
		return p.img, err
	}
	if err := c.publish(ctx, p.img); err != nil {
		return p.img, err
	}
	c.remember(ctx, p.key, p.img)
	return p.img, nil
}

// publish отправляет готовую картинку (все размеры и оригинал) в бакет, если он подключён.
func (c *Client) publish(ctx context.Context, img SavedImage) error {
	if img.Small != "" && img.Small != img.Medium {
		return c.files.PublishImage(ctx, img.Medium, img.Small)
	}
	return c.files.PublishImage(ctx, img.Medium)
}

// SaveOriginal — как SaveImage, но исходный файл тоже остаётся, байт в байт: его открывают по клику
// в полном качестве. Лежит рядом с medium и наследует его права доступа.
func (c *Client) SaveOriginal(ctx context.Context, src io.Reader, dir string) (SavedImage, error) {
	p, err := c.process(ctx, src, dir, false)
	if err != nil {
		if p.temp != "" {
			c.files.Remove(p.temp, "")
		}
		return p.img, err
	}
	img := p.img
	img.Original = img.Medium + "-orig." + originalExt(img.Type)
	// Из кэша: сжатые файлы уже есть; оригинал — тот же исходник байт в байт, если он уже лежит — не нужен
	if p.hit {
		if ok, err := c.files.Exists(ctx, img.Original); err == nil && ok {
			c.files.Remove(p.temp, "")
			return img, nil
		}
	}
	if err := c.files.Move(p.temp, img.Original); err != nil {
		c.files.Remove(p.temp, "")
		return SavedImage{}, err
	}
	if err := c.publish(ctx, img); err != nil {
		return img, err
	}
	if !p.hit {
		c.remember(ctx, p.key, img)
	}
	return img, nil
}

// processed — результат process. temp — временный файл с исходником (удаляет вызывающий);
// hit — картинка взята из кэша: media не вызывался, файлы уже в хранилище; key — ключ кэша.
type processed struct {
	img  SavedImage
	temp string
	key  string
	hit  bool
}

// process пишет загрузку во временный файл и отдаёт его media — или берёт готовый результат из кэша.
func (c *Client) process(ctx context.Context, src io.Reader, dir string, avatar bool) (processed, error) {
	anyFile := func([]byte) (storage.Format, bool) { return storage.Format{}, true }
	// sha256 считается на лету, пока файл пишется на диск: повторно читать его не нужно
	sum := sha256.New()
	saved, err := c.files.Save(io.TeeReader(src, sum), tempDir, storage.MaxUserFile, anyFile, errTooBig.Error(), "Не удалось сохранить картинку")
	if err != nil {
		return processed{}, err
	}
	p := processed{temp: saved.File, key: c.cacheKey(sum.Sum(nil), dir, avatar)}
	if img, ok := c.cached(ctx, p.key); ok {
		img.OriginalSize = saved.Size
		p.img, p.hit = img, true
		c.log.Info("картинка из кэша: сжимать не нужно", "medium", img.Medium)
		return p, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	res, err := c.api.SaveImage(ctx, &mediapb.SaveImageRequest{Source: saved.File, Dir: dir, Avatar: avatar})
	if err != nil {
		return p, c.publicError(err, "картинка")
	}
	p.img = SavedImage{Medium: res.Medium, Small: res.Small, Vertical: res.Vertical, Type: res.Type,
		Width: int(res.Width), Height: int(res.Height), OriginalSize: saved.Size}
	return p, nil
}

// originalExt — расширение оригинала по формату, который определил media (не по имени от клиента).
func originalExt(kind string) string {
	switch kind {
	case "jpg", "jpeg", "png", "webp", "avif", "bmp", "tif", "tiff", "ico", "tga", "qoi", "pnm", "exr", "hdr", "ff":
		return kind
	}
	return "bin"
}

// TranscodeResult — новые файлы видео; пустая строка — файла нет (исходник годится, AV1 не дал выигрыша).
type TranscodeResult struct {
	Compat     string
	AV1        string
	CompatSize int64
	// HLS — каталог с плейлистами, если его просили.
	HLS string
}

// ErrBadVideo — media отказался обрабатывать видео: файл повреждён или это не видео. Повтор не поможет.
var ErrBadVideo = errors.New("видео не подходит для сжатия")

// Transcode сжимает видео (путь относительно хранилища). Длится часами; отмена ctx прерывает ffmpeg.
// С hlsDir ("anime/hls/") вместо файла AV1 нарезается HLS. userVideo — видео пользователя: в HLS вся
// лестница AV1 1080/720/480, и рядом остаётся запасной mp4 в H.264.
func (c *Client) Transcode(ctx context.Context, source, hlsDir string, userVideo bool) (TranscodeResult, error) {
	res, err := c.api.Transcode(ctx, &mediapb.TranscodeRequest{Source: source, HlsDir: hlsDir, UserVideo: userVideo})
	if err != nil {
		if status.Code(err) == codes.InvalidArgument {
			return TranscodeResult{}, errors.Join(ErrBadVideo, errors.New(status.Convert(err).Message()))
		}
		return TranscodeResult{}, err
	}
	return TranscodeResult{Compat: res.Compat, AV1: res.Av1, CompatSize: res.CompatSize, HLS: res.Hls}, nil
}

// VideoInfo — параметры загруженного видео.
type VideoInfo struct {
	Duration   float64
	Width      int
	Height     int
	VideoCodec string
	AudioCodec string
}

// PrepareVideo проверяет загруженное видео (путь относительно хранилища) и переупаковывает mp4
// с индексом в конце. Битый файл — *ErrRejected. nil без ошибки — проверить нечем (media не запущен
// или у него нет ffprobe): файл принимается по сигнатуре, как раньше без ffmpeg.
func (c *Client) PrepareVideo(ctx context.Context, source string, faststart bool) (*VideoInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Minute)
	defer cancel()
	res, err := c.api.PrepareVideo(ctx, &mediapb.PrepareVideoRequest{Source: source, Faststart: faststart})
	switch status.Code(err) {
	case codes.OK:
		return &VideoInfo{Duration: res.Duration, Width: int(res.Width), Height: int(res.Height),
			VideoCodec: res.VideoCodec, AudioCodec: res.AudioCodec}, nil
	case codes.InvalidArgument:
		return nil, &ErrRejected{Reason: status.Convert(err).Message()}
	case codes.Unavailable, codes.FailedPrecondition:
		if !c.warnedProbe.Swap(true) {
			c.log.Warn("видео принимаются без проверки: сервис media недоступен или в нём нет ffprobe", "err", err)
		}
		return nil, nil
	default:
		return nil, err
	}
}

// CanTranscode — есть ли у media ffmpeg с нужными кодерами. Ошибка — media недоступен.
func (c *Client) CanTranscode(ctx context.Context) (bool, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := c.api.Capabilities(ctx, &mediapb.CapabilitiesRequest{})
	if err != nil {
		return false, "", err
	}
	return res.Transcode, res.Reason, nil
}

// publicError: отказ media (InvalidArgument) показывается человеку как есть, недоступность — общим текстом.
func (c *Client) publicError(err error, what string) error {
	st := status.Convert(err)
	switch st.Code() {
	case codes.InvalidArgument:
		return apperr.New(st.Message())
	case codes.Unavailable, codes.DeadlineExceeded:
		c.log.Error("media недоступен", "what", what, "err", err)
		return errUnavailable
	default:
		return err
	}
}

// Repeats — опенинг и эндинг серии в секундах; начало и конец 0 — не нашлось.
type Repeats struct {
	OpeningStart, OpeningEnd, EndingStart, EndingEnd float64
}

// FindRepeats ищет опенинг и эндинг серии source по совпадению звука с серией other того же релиза.
func (c *Client) FindRepeats(ctx context.Context, source, other string) (Repeats, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	res, err := c.api.FindRepeats(ctx, &mediapb.FindRepeatsRequest{Source: source, Other: other})
	if err != nil {
		return Repeats{}, err
	}
	return Repeats{OpeningStart: res.OpeningStart, OpeningEnd: res.OpeningEnd, EndingStart: res.EndingStart, EndingEnd: res.EndingEnd}, nil
}
