package media

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"anidale/internal/platform/apperr"
	"anidale/internal/platform/mediapb"
)

// MaxImage — предел картинки: больше media не примет.
const MaxImage = 5 << 20

var (
	errTooBig      = apperr.New("Картинка больше 5 МБ")
	errUnavailable = apperr.New("Сервис обработки картинок недоступен, попробуйте чуть позже")
)

// Client — сервис media на Rust (gRPC): картинки в webp и сжатие видео. Состояния у media нет:
// он пишет файлы в общее хранилище и возвращает пути, а база и очередь остаются здесь.
type Client struct {
	conn        *grpc.ClientConn
	api         mediapb.MediaClient
	log         *slog.Logger
	warnedProbe atomic.Bool
}

// Dial не ждёт соединения: media может запуститься позже, вызовы подключатся сами.
func Dial(addr string, log *slog.Logger) (*Client, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(MaxImage+(1<<20))))
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, api: mediapb.NewMediaClient(conn), log: log}, nil
}

func (c *Client) Close() error { return c.conn.Close() }

// SavedImage — пути без расширения (на диске .webp). Small пуст у аватара.
type SavedImage struct {
	Medium   string
	Small    string
	Vertical bool
	Type     string
}

// Paths — все файлы картинки, для удаления.
func (s SavedImage) Paths() []string { return []string{s.Medium, s.Small} }

// SaveImage читает загрузку (не больше 5 МБ) и сохраняет её в каталог dir ("posts/").
func (c *Client) SaveImage(ctx context.Context, src io.Reader, dir string, avatar bool) (SavedImage, error) {
	data, err := io.ReadAll(io.LimitReader(src, MaxImage+1))
	if err != nil {
		return SavedImage{}, err
	}
	if len(data) > MaxImage {
		return SavedImage{}, errTooBig
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	res, err := c.api.SaveImage(ctx, &mediapb.SaveImageRequest{Data: data, Dir: dir, Avatar: avatar})
	if err != nil {
		return SavedImage{}, c.publicError(err, "картинка")
	}
	return SavedImage{Medium: res.Medium, Small: res.Small, Vertical: res.Vertical, Type: res.Type}, nil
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
// С hlsDir ("anime/hls/") вместо файла AV1 нарезается HLS.
func (c *Client) Transcode(ctx context.Context, source, hlsDir string) (TranscodeResult, error) {
	res, err := c.api.Transcode(ctx, &mediapb.TranscodeRequest{Source: source, HlsDir: hlsDir})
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
