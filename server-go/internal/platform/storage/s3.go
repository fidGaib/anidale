package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/cors"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/sync/errgroup"

	"anidale/internal/platform/seal"
)

// S3Config — бакет, где файлы живут постоянно. Локальный каталог тогда — только рабочий: загрузки,
// нарезка и сжатие идут на диске, готовый файл уходит в бакет и с диска удаляется.
type S3Config struct {
	Endpoint  string // s3.ru-7.storage.selcloud.ru
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	// PublicURL — адрес, по которому бакет открыт на чтение (домен Selectel). Через него nginx и сервер
	// отдают файлы, а клиент берёт публичные папки напрямую.
	PublicURL string
	// PrivateBucket — закрытый бакет для зашифрованных файлов (вложения сообщений); "" — они лежат в Bucket.
	PrivateBucket string
}

func (c S3Config) Enabled() bool {
	return c.Endpoint != "" && c.Bucket != "" && c.AccessKey != "" && c.SecretKey != ""
}

type remote struct {
	c         *minio.Client
	bucket    string
	publicURL string
	private   string
	region    string
}

func init() {
	// Без этого плейлисты HLS ушли бы в бакет как application/octet-stream, и Safari бы их не открыл
	_ = mime.AddExtensionType(".m3u8", "application/vnd.apple.mpegurl")
	_ = mime.AddExtensionType(".m4s", "video/iso.segment")
	_ = mime.AddExtensionType(".avif", "image/avif")
	_ = mime.AddExtensionType(".vtt", "text/vtt")
	_ = mime.AddExtensionType(".webp", "image/webp")
	_ = mime.AddExtensionType(".mp4", "video/mp4")
}

// UseS3 подключает бакет. Без него Root работает только с диском, как раньше.
func (r *Root) UseS3(cfg S3Config) error {
	if !cfg.Enabled() {
		return nil
	}
	endpoint := strings.TrimPrefix(strings.TrimPrefix(cfg.Endpoint, "https://"), "http://")
	c, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: !strings.HasPrefix(cfg.Endpoint, "http://"),
		Region: cfg.Region,
	})
	if err != nil {
		return err
	}
	r.s3 = &remote{c: c, bucket: cfg.Bucket, publicURL: strings.TrimRight(cfg.PublicURL, "/"), private: cfg.PrivateBucket, region: cfg.Region}
	return nil
}

// Remote — подключён ли бакет.
func (r *Root) Remote() bool { return r.s3 != nil }

// PublicURL — адрес файла в бакете ("" — бакета нет или файл зашифрован: его отдаёт только сервер).
func (r *Root) PublicURL(rel string) string {
	if r.s3 == nil || r.s3.publicURL == "" || r.Sealed(rel) {
		return ""
	}
	return r.s3.publicURL + "/" + (&url.URL{Path: rel}).EscapedPath()
}

func contentType(rel string) string {
	if t := mime.TypeByExtension(path.Ext(rel)); t != "" {
		return t
	}
	// Файлы без расширения (вложения сообщений) — только на скачивание
	return "application/octet-stream"
}

func (r *Root) upload(ctx context.Context, rel string) error {
	if r.Sealed(rel) {
		if err := r.sealLocal(rel); err != nil {
			return err
		}
		_, err := r.s3.c.FPutObject(ctx, r.bucketFor(rel), rel, r.Full(rel), sealedPut())
		return err
	}
	opts := minio.PutObjectOptions{ContentType: contentType(rel)}
	// Плейлисты меняются при перенарезке, остальное с тем же именем не меняется никогда
	if path.Ext(rel) == ".m3u8" {
		opts.CacheControl = "public, max-age=60"
	} else {
		opts.CacheControl = "public, max-age=31536000, immutable"
	}
	_, err := r.s3.c.FPutObject(ctx, r.s3.bucket, rel, r.Full(rel), opts)
	return err
}

// Publish отправляет готовые файлы и каталоги (HLS) в бакет и удаляет их с диска. Без бакета ничего не делает.
// Отсутствующий на диске путь пропускается: значит, он уже в бакете или его не было.
func (r *Root) Publish(ctx context.Context, rels ...string) error {
	if r.s3 == nil {
		return r.sealOnDisk(rels)
	}
	var files, dirs []string
	for _, rel := range rels {
		if rel = Clean(rel); rel == "" {
			continue
		}
		info, err := os.Stat(r.Full(rel))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.IsDir() {
			dirs = append(dirs, rel)
		} else {
			files = append(files, rel)
		}
	}
	// Отдельные файлы (картинка — это 6–9 файлов) — все сразу: каждый запрос к бакету ждёт
	// ответа ~0,1 с, и по очереди они складывались бы в секунду.
	if err := r.uploadAll(ctx, files); err != nil {
		return err
	}
	for _, rel := range files {
		r.removeLocal(rel)
	}
	for _, rel := range dirs {
		var segments, playlists []string
		err := filepath.WalkDir(r.Full(rel), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			sub, err := filepath.Rel(r.dir, p)
			if err != nil {
				return err
			}
			if sub = filepath.ToSlash(sub); path.Ext(sub) == ".m3u8" {
				playlists = append(playlists, sub)
			} else {
				segments = append(segments, sub)
			}
			return nil
		})
		if err != nil {
			return err
		}
		// Плейлисты — последними: пока сегменты не залиты, плеер не должен увидеть новый плейлист
		if err := r.uploadAll(ctx, segments); err != nil {
			return err
		}
		if err := r.uploadAll(ctx, playlists); err != nil {
			return err
		}
		if err := os.RemoveAll(r.Full(rel)); err != nil {
			r.log.Warn("каталог в бакете, но с диска не удалился", "dir", rel, "err", err)
		}
	}
	return nil
}

// uploadParallel — сколько файлов отправляется в бакет одновременно.
const uploadParallel = 8

// uploadAll отправляет файлы в бакет параллельно; при первой ошибке остальные отменяются.
func (r *Root) uploadAll(ctx context.Context, rels []string) error {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(uploadParallel)
	for _, rel := range rels {
		g.Go(func() error {
			if err := r.upload(ctx, rel); err != nil {
				return fmt.Errorf("загрузка %s в бакет: %w", rel, err)
			}
			return nil
		})
	}
	return g.Wait()
}

// Exists — есть ли файл на диске или в бакете.
func (r *Root) Exists(ctx context.Context, rel string) (bool, error) {
	clean := Clean(rel)
	if clean == "" {
		return false, nil
	}
	if _, err := os.Stat(r.Full(clean)); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if r.s3 == nil {
		return false, nil
	}
	_, err := r.s3.c.StatObject(ctx, r.bucketFor(clean), clean, minio.StatObjectOptions{})
	if err == nil {
		return true, nil
	}
	// На HEAD бакет отвечает без тела, поэтому смотрим и на код ответа
	if resp := minio.ToErrorResponse(err); resp.Code == "NoSuchKey" || resp.StatusCode == 404 {
		return false, nil
	}
	return false, err
}

// PublishImage — Publish для картинок по путям без расширения: webp, AVIF, варианты и оригинал.
// Все файлы всех картинок уходят одним параллельным заходом.
func (r *Root) PublishImage(ctx context.Context, stems ...string) error {
	var rels []string
	for _, stem := range stems {
		if (r.s3 == nil && !r.Sealed(stem)) || Clean(stem) == "" {
			continue
		}
		rels = append(rels, ImageFiles(stem)...)
		rels = append(rels, localOriginals(r.dir, stem)...)
	}
	if len(rels) == 0 {
		return nil
	}
	return r.Publish(ctx, rels...)
}

// PublishAsync — Publish в фоне для вызовов, которым незачем ждать загрузки (видео перед сжатием).
// Ошибка — в журнал: файл остаётся на диске и будет отправлен при следующей попытке (s3-sync).
func (r *Root) PublishAsync(rels ...string) {
	if r.s3 == nil && r.keys == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		if err := r.Publish(ctx, rels...); err != nil {
			r.log.Error("не удалось отправить файлы в бакет", "files", rels, "err", err)
		}
	}()
}

// Copy — загрузить файл в бакет, оставив его на диске (исходник видео: он ещё нужен для сжатия,
// а смотреть его можно уже сейчас).
func (r *Root) Copy(ctx context.Context, rel string) error {
	if r.s3 == nil || Clean(rel) == "" {
		return nil
	}
	return r.upload(ctx, Clean(rel))
}

// Local — файл на диске: если его там нет, он скачивается из бакета (видео для перенарезки).
func (r *Root) Local(ctx context.Context, rel string) (string, error) {
	clean := Clean(rel)
	if clean == "" {
		return "", errors.New("неверный путь в хранилище")
	}
	full := r.Full(clean)
	if _, err := os.Stat(full); err == nil || r.s3 == nil {
		return full, nil
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := r.s3.c.FGetObject(ctx, r.bucketFor(clean), clean, full, minio.GetObjectOptions{}); err != nil {
		return "", fmt.Errorf("скачивание %s из бакета: %w", clean, err)
	}
	return full, nil
}

func (r *Root) removeLocal(rel string) {
	if err := os.Remove(r.Full(rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
		go r.retryRemove(rel, err)
	}
}

// removeRemote удаляет объекты из бакета; prefix — каталог целиком (HLS).
func (r *Root) removeRemote(keys []string, prefix string) {
	if r.s3 == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// Зашифрованные файлы — в закрытом бакете (и, пока не перенесены, могут быть ещё в общем)
	if r.s3.private != "" {
		var private []string
		for _, k := range keys {
			if r.Sealed(k) {
				private = append(private, k)
			}
		}
		if len(private) > 0 || r.Sealed(prefix) {
			r.removeFrom(ctx, r.s3.private, private, prefix)
		}
	}
	r.removeFrom(ctx, r.s3.bucket, keys, prefix)
}

func (r *Root) removeFrom(ctx context.Context, bucket string, keys []string, prefix string) {
	objects := make(chan minio.ObjectInfo)
	go func() {
		defer close(objects)
		for _, k := range keys {
			objects <- minio.ObjectInfo{Key: k}
		}
		if prefix != "" {
			for o := range r.s3.c.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
				if o.Err != nil {
					r.log.Error("не удалось перечислить каталог в бакете", "dir", prefix, "err", o.Err)
					break
				}
				objects <- o
			}
		}
	}()
	for e := range r.s3.c.RemoveObjects(ctx, bucket, objects, minio.RemoveObjectsOptions{}) {
		if e.Err != nil {
			r.log.Error("не удалось удалить файл из бакета", "file", e.ObjectName, "err", e.Err)
		}
	}
}

// remoteOriginals — оригиналы картинки в бакете (<stem>-orig.*).
func (r *Root) remoteOriginals(stem string) []string {
	if r.s3 == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var out []string
	for o := range r.s3.c.ListObjects(ctx, r.bucketFor(stem), minio.ListObjectsOptions{Prefix: stem + "-orig."}) {
		if o.Err != nil {
			r.log.Error("не удалось найти оригинал картинки в бакете", "stem", stem, "err", o.Err)
			break
		}
		out = append(out, o.Key)
	}
	return out
}

// Sync отправляет в бакет всё, что лежит на диске в каталогах dirs (перенос старого хранилища,
// досылка после сбоев). Временные и недокачанные файлы пропускаются. progress — после каждого файла.
func (r *Root) Sync(ctx context.Context, dirs []string, remove bool, progress func(rel string, size int64)) error {
	if r.s3 == nil {
		return errors.New("бакет не настроен (S3_ENDPOINT, S3_BUCKET, S3_ACCESS_KEY, S3_SECRET_KEY)")
	}
	for _, dir := range dirs {
		err := filepath.WalkDir(r.Full(dir), func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				// Служебные каталоги (.a480-new перенарезки) и загрузки, ещё не привязанные к серии
				sub, _ := filepath.Rel(r.dir, p)
				if p != r.Full(dir) && (strings.HasPrefix(name, ".") || filepath.ToSlash(sub) == "anime/incoming") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".tmp") {
				return nil
			}
			sub, err := filepath.Rel(r.dir, p)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(sub)
			info, err := d.Info()
			if err != nil {
				return err
			}
			want := info.Size()
			if r.Sealed(rel) && !r.sealedOnDisk(rel) {
				want = seal.SealedSize(want)
			}
			if st, err := r.s3.c.StatObject(ctx, r.bucketFor(rel), rel, minio.StatObjectOptions{}); err != nil || st.Size != want {
				if err := r.upload(ctx, rel); err != nil {
					return fmt.Errorf("загрузка %s: %w", rel, err)
				}
			}
			if remove {
				r.removeLocal(rel)
			}
			if progress != nil {
				progress(rel, info.Size())
			}
			return ctx.Err()
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// AllowOrigins разрешает сайту читать файлы бакета из браузера (hls.js качает плейлисты и сегменты
// через fetch, оригиналы картинок — с прогрессом). Без CORS браузер отдаст плееру ошибку сети.
func (r *Root) AllowOrigins(ctx context.Context, origins []string) error {
	if r.s3 == nil {
		return errors.New("бакет не настроен")
	}
	return r.s3.c.SetBucketCors(ctx, r.s3.bucket, cors.NewConfig([]cors.Rule{{
		AllowedOrigin: origins,
		AllowedMethod: []string{"GET", "HEAD"},
		AllowedHeader: []string{"*"},
		ExposeHeader:  []string{"Content-Length", "Content-Range", "ETag"},
		MaxAgeSeconds: 86400,
	}}))
}
