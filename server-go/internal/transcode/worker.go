// Package transcode — фоновое сжатие всех видео в AV1: серий аниме и роликов пользователей.
//
// Очереди как отдельной сущности нет: у записи есть поле transcode (pending → processing → done | failed),
// новая загрузка получает pending по умолчанию. Само кодирование делает сервис media (Rust, ffmpeg),
// а здесь — выбор следующего видео, запись результата и уборка файлов. Пока видео не сжато,
// раздаётся исходник. Видео обрабатываются по одному. Рассчитано на один экземпляр сервера.
package transcode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"anidale/internal/anime"
	"anidale/internal/platform/db"
	"anidale/internal/platform/media"
	"anidale/internal/platform/storage"
	"anidale/internal/transcode/transcodedb"
	"anidale/internal/video"
)

const (
	pollInterval  = time.Minute
	retryInterval = 30 * time.Second
)

type Worker struct {
	q     *transcodedb.Queries
	media *media.Client
	files *storage.Root
	log   *slog.Logger
	nudge chan struct{}
	// episodeDone — серия сжата и нарезана: модуль аниме ищет в ней опенинг и эндинг
	episodeDone func(ctx context.Context, episodeID int)
	// parallel — сколько видео сжимается одновременно (TRANSCODE_WORKERS). Больше одного имеет смысл,
	// когда media нарезает часть серий на видеоядре (HLS_GPU=amf): видеоядро и процессор работают вместе
	parallel int
	// passthrough — нарезка выключена (по умолчанию, пока не на чем кодировать): видео проверяется,
	// mp4 переупаковывается для быстрого старта, оригинал уходит в бакет и сразу считается готовым.
	// Уже нарезанные видео сохраняют свой HLS. Включить нарезку — TRANSCODE=on.
	passthrough bool
}

// SetPassthrough выключает (true) или включает нарезку видео в HLS.
func (w *Worker) SetPassthrough(on bool) { w.passthrough = on }

// SetParallel задаёт, сколько видео сжимать одновременно (не меньше одного).
func (w *Worker) SetParallel(n int) { w.parallel = max(n, 1) }

// OnEpisodeDone задаёт, что делать после готовой серии.
func (w *Worker) OnEpisodeDone(fn func(ctx context.Context, episodeID int)) { w.episodeDone = fn }

func New(pool *pgxpool.Pool, client *media.Client, files *storage.Root, log *slog.Logger) *Worker {
	return &Worker{q: transcodedb.New(pool), media: client, files: files, log: log, nudge: make(chan struct{}, 1)}
}

// Nudge — появилось новое видео: проверить очередь сразу, не дожидаясь опроса. Не блокирует.
func (w *Worker) Nudge() {
	select {
	case w.nudge <- struct{}{}:
	default:
	}
}

// Run работает до отмены ctx. Отмена прерывает текущее кодирование: видео вернётся в очередь при запуске.
func (w *Worker) Run(ctx context.Context) {
	if w.passthrough {
		w.log.Info("нарезка видео выключена: оригиналы уходят в бакет без перекодирования (TRANSCODE=on — включить)")
	} else if !w.waitForMedia(ctx) {
		return
	}
	// После падения или перезапуска часть видео осталась «в работе» — возвращаем их в очередь
	if err := w.q.ResetEpisodes(ctx); err != nil {
		w.log.Error("очередь сжатия: не удалось сбросить серии", "err", err)
	}
	if err := w.q.ResetVideos(ctx); err != nil {
		w.log.Error("очередь сжатия: не удалось сбросить видео", "err", err)
	}
	if !w.passthrough {
		w.log.Info("сжатие видео в AV1 включено", "parallel", max(w.parallel, 1))
	}
	// Несколько одинаковых циклов: ClaimEpisode/ClaimVideo отдают видео только одному из них
	var wg sync.WaitGroup
	for range max(w.parallel, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.loop(ctx)
		}()
	}
	wg.Wait()
}

func (w *Worker) loop(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-w.nudge:
		}
		w.drain(ctx)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(pollInterval)
	}
}

// waitForMedia ждёт запуска media. false — сжатие недоступно (нет ffmpeg, выключено) или сервер останавливается.
func (w *Worker) waitForMedia(ctx context.Context) bool {
	warned := false
	for {
		ok, reason, err := w.media.CanTranscode(ctx)
		if err == nil {
			if !ok {
				w.log.Warn("видео не сжимаются в AV1: " + reason)
			}
			return ok
		}
		if !warned {
			w.log.Warn("сервис media недоступен, сжатие видео начнётся после его запуска", "err", err)
			warned = true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(retryInterval):
		}
	}
}

// drain обрабатывает очередь, пока она не опустеет. Серии идут первыми: их смотрят больше всего.
func (w *Worker) drain(ctx context.Context) {
	for ctx.Err() == nil {
		more, err := w.nextEpisode(ctx)
		if err == nil && !more {
			more, err = w.nextVideo(ctx)
		}
		if err != nil {
			if ctx.Err() == nil {
				w.log.Error("ошибка очереди сжатия видео", "err", err)
			}
			return
		}
		if !more {
			return
		}
	}
}

// failState — куда вернуть видео после ошибки. Остановка сервера и недоступный media — не вина файла:
// видео остаётся в очереди. Отказ media (битый файл) и прочие ошибки — failed, чтобы не крутить его вечно.
func failState(ctx context.Context, err error) string {
	if ctx.Err() != nil || status.Code(err) == codes.Unavailable || status.Code(err) == codes.Canceled {
		return "pending"
	}
	return "failed"
}

func (w *Worker) nextEpisode(ctx context.Context) (bool, error) {
	ep, err := w.q.NextEpisode(ctx)
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	claimed, err := w.q.ClaimEpisode(ctx, transcodedb.ClaimEpisodeParams{ID: ep.ID, Video: ep.Video})
	if err != nil || claimed == 0 {
		return err == nil, err
	}
	// Серии раздаются через HLS: лестница качеств вместо отдельного файла AV1
	out, err := w.transcode(ctx, ep.Video, anime.HLSDir+"/", false, media.TranscodeResult{AV1: ep.VideoAv1, HLS: ep.Hls})
	if err != nil {
		w.fail(ctx, err, "серию", ep.Video, func(c context.Context, state string) error {
			return w.q.FailEpisode(c, transcodedb.FailEpisodeParams{State: state, ID: ep.ID, Source: ep.Video})
		})
		return failState(ctx, err) == "failed", nil
	}
	compat := out.Compat
	if compat == "" {
		compat = ep.Video
	}
	done, err := w.q.FinishEpisode(context.WithoutCancel(ctx), transcodedb.FinishEpisodeParams{
		Compat: compat, Av1: out.AV1, Hls: out.HLS, ID: ep.ID, Source: ep.Video})
	if err != nil || done == 0 {
		// Пока кодировали, серию удалили или заменили видео: результат никому не нужен
		w.remove(out.Compat, out.AV1)
		w.files.RemoveDir(out.HLS)
		return true, err
	}
	if out.Compat != "" {
		w.remove(ep.Video)
	} else {
		w.files.PublishAsync(ep.Video)
	}
	// Прежние AV1-файл и HLS (серия нарезалась заново) больше не нужны
	if ep.VideoAv1 != out.AV1 {
		w.remove(ep.VideoAv1)
	}
	if ep.Hls != "" && ep.Hls != out.HLS {
		w.files.RemoveDir(ep.Hls)
	}
	w.log.Info(w.doneText("серия"), "id", ep.ID, "hls", out.HLS != "")
	if w.episodeDone != nil {
		w.episodeDone(ctx, ep.ID)
	}
	return true, nil
}

// nextVideo — видео пользователей сжимаются по файлу: один файл бывает прикреплён к нескольким записям копиями.
func (w *Worker) nextVideo(ctx context.Context) (bool, error) {
	next, err := w.q.NextVideo(ctx)
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	file := next.File
	claimed, err := w.q.ClaimVideo(ctx, file)
	if err != nil || claimed == 0 {
		return err == nil, err
	}
	// HLS с лестницей качеств и запасной mp4 в H.264 для браузеров без AV1
	out, err := w.transcode(ctx, file, video.HLSDir+"/", true, media.TranscodeResult{AV1: next.FileAv1, HLS: next.Hls})
	if err != nil {
		w.fail(ctx, err, "видео", file, func(c context.Context, state string) error {
			return w.q.FailVideo(c, transcodedb.FailVideoParams{State: state, Source: file})
		})
		return failState(ctx, err) == "failed", nil
	}
	compat := out.Compat
	if compat == "" {
		compat = file
	}
	done, err := w.q.FinishVideo(context.WithoutCancel(ctx), transcodedb.FinishVideoParams{
		Compat: compat, Av1: out.AV1, Hls: out.HLS, Source: file, CompatSize: int(out.CompatSize)})
	if err != nil || done == 0 {
		w.remove(out.Compat, out.AV1)
		w.files.RemoveDir(out.HLS)
		return true, err
	}
	if out.Compat != "" {
		// Исходник уходит: тот же ролик, загруженный ещё раз, найдёт по хешу сжатый файл
		if err := w.q.MoveFileHash(context.WithoutCancel(ctx), transcodedb.MoveFileHashParams{FromFile: file, ToFile: out.Compat}); err != nil {
			w.log.Warn("не удалось перенести хеш видео на сжатый файл", "file", file, "err", err)
		}
		w.remove(file)
	} else {
		w.files.PublishAsync(file)
	}
	// Видео нарезали заново: прежние файл AV1 и HLS больше не нужны (все копии получили новые)
	if next.FileAv1 != "" && next.FileAv1 != out.AV1 {
		w.remove(next.FileAv1)
	}
	if next.Hls != "" && next.Hls != out.HLS {
		w.files.RemoveDir(next.Hls)
	}
	w.log.Info(w.doneText("видео"), "file", file, "hls", out.HLS != "")
	return true, nil
}

func (w *Worker) fail(ctx context.Context, err error, what, file string, mark func(context.Context, string) error) {
	state := failState(ctx, err)
	if state == "failed" {
		level := slog.LevelError
		if errors.Is(err, media.ErrBadVideo) {
			level = slog.LevelWarn
		}
		w.log.Log(ctx, level, "не удалось сжать "+what, "file", file, "err", err)
	}
	if err := mark(context.WithoutCancel(ctx), state); err != nil {
		w.log.Error("не удалось отметить ошибку сжатия", "err", err)
	}
}

// transcode — сжатие с бакетом: исходник, которого нет на диске (перенарезка), скачивается из бакета,
// а результат уходит в бакет до того, как видео отмечено готовым, — клиент сразу найдёт файлы.
// Без нарезки (passthrough) возвращается keep — прежние AV1 и HLS видео, если они были: тогда вызывающий
// ничего не удаляет, а раздаётся исходник.
func (w *Worker) transcode(ctx context.Context, source, hlsDir string, userVideo bool, keep media.TranscodeResult) (media.TranscodeResult, error) {
	if w.passthrough {
		return keep, w.passOriginal(ctx, source, userVideo)
	}
	if _, err := w.files.Local(ctx, source); err != nil {
		return media.TranscodeResult{}, err
	}
	out, err := w.media.Transcode(ctx, source, hlsDir, userVideo)
	if err != nil {
		return out, err
	}
	if err := w.files.Publish(ctx, out.HLS, out.Compat, out.AV1); err != nil {
		w.remove(out.Compat, out.AV1)
		w.files.RemoveDir(out.HLS)
		return media.TranscodeResult{}, status.Error(codes.Unavailable, err.Error())
	}
	return out, nil
}

func (w *Worker) remove(keys ...string) {
	for _, k := range keys {
		if k != "" {
			w.files.Remove(k, "")
		}
	}
}

// passOriginal — режим без нарезки: видео пользователя проверяется в media (ffprobe) и mp4 с индексом
// в конце переупаковывается, чтобы ролик начинал играть сразу; серии это уже прошли при загрузке.
// Потом оригинал уходит в бакет. Уже отправленный (его нет на диске) пропускается.
func (w *Worker) passOriginal(ctx context.Context, source string, userVideo bool) error {
	if _, err := os.Stat(w.files.Full(source)); err != nil {
		return nil
	}
	if userVideo {
		if _, err := w.media.PrepareVideo(ctx, source, strings.HasSuffix(source, ".mp4")); err != nil {
			var rejected *media.ErrRejected
			if errors.As(err, &rejected) {
				return fmt.Errorf("%w: %s", media.ErrBadVideo, rejected.Reason)
			}
			return err
		}
	}
	if err := w.files.Publish(ctx, source); err != nil {
		return status.Error(codes.Unavailable, err.Error())
	}
	return nil
}

func (w *Worker) doneText(what string) string {
	if w.passthrough {
		return what + ": оригинал в бакете, без нарезки"
	}
	return what + ": нарезка готова"
}
