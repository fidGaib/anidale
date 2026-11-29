package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"

	"anidale/internal/platform/seal"
)

// Зашифрованные папки (вложения личных сообщений). Их файлы перед отправкой в бакет шифруются
// (seal.SealFile) и лежат в закрытом бакете (S3_PRIVATE_BUCKET), если он задан. Отдаёт их только
// сервер приложения — расшифровывая, после проверки прав; ни nginx, ни браузер в бакет за ними не ходят.

// UseSeal включает шифрование файлов в папках prefixes ("messages/").
func (r *Root) UseSeal(keys *seal.Keys, prefixes ...string) {
	r.keys, r.sealedDirs = keys, prefixes
}

// Sealed — файл rel шифруется.
func (r *Root) Sealed(rel string) bool {
	if r.keys == nil {
		return false
	}
	for _, p := range r.sealedDirs {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

// bucketFor — бакет файла: зашифрованные — в закрытом, если он есть.
func (r *Root) bucketFor(rel string) string {
	if r.s3.private != "" && r.Sealed(rel) {
		return r.s3.private
	}
	return r.s3.bucket
}

// sealLocal шифрует файл на диске на месте (если он ещё открытый).
func (r *Root) sealLocal(rel string) error {
	full := r.Full(rel)
	src, err := os.Open(full)
	if err != nil {
		return err
	}
	head := make([]byte, seal.HeaderSize)
	n, _ := io.ReadFull(src, head)
	if seal.IsSealed(head[:n]) {
		return src.Close()
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		src.Close()
		return err
	}
	tmp := full + ".seal.tmp"
	dst, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		src.Close()
		return err
	}
	err = r.keys.SealFile(dst, src, rel)
	src.Close()
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, full)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("шифрование %s: %w", rel, err)
	}
	return nil
}

// Content — файл хранилища для отдачи: уже расшифрованный, с произвольным доступом (Range).
type Content struct {
	io.ReadSeeker
	Size    int64
	ModTime time.Time
	close   func() error
}

func (c *Content) Close() error { return c.close() }

// ErrNoFile — файла нет ни на диске, ни в бакете.
var ErrNoFile = errors.New("файл не найден")

// Open открывает файл для отдачи: с диска или из бакета (закрытого, затем общего — для файлов, ещё не
// перенесённых командой storage seal). Зашифрованный файл расшифровывается на лету, открытый отдаётся как есть.
func (r *Root) Open(ctx context.Context, rel string) (*Content, error) {
	clean := Clean(rel)
	if clean == "" {
		return nil, ErrNoFile
	}
	var src io.ReaderAt
	var c Content
	if f, err := os.Open(r.Full(clean)); err == nil {
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			f.Close()
			return nil, ErrNoFile
		}
		src, c.Size, c.ModTime, c.close, c.ReadSeeker = f, info.Size(), info.ModTime(), f.Close, f
	} else if r.s3 != nil {
		buckets := []string{r.bucketFor(clean)}
		if buckets[0] != r.s3.bucket {
			buckets = append(buckets, r.s3.bucket)
		}
		for _, b := range buckets {
			obj, err := r.s3.c.GetObject(ctx, b, clean, minio.GetObjectOptions{})
			if err != nil {
				return nil, err
			}
			info, err := obj.Stat()
			if err != nil {
				obj.Close()
				if minio.ToErrorResponse(err).Code == "NoSuchKey" {
					continue
				}
				return nil, err
			}
			src, c.Size, c.ModTime, c.close, c.ReadSeeker = obj, info.Size, info.LastModified, obj.Close, obj
			break
		}
	}
	if src == nil {
		return nil, ErrNoFile
	}
	head := make([]byte, seal.HeaderSize)
	if n, _ := src.ReadAt(head, 0); r.keys != nil && seal.IsSealed(head[:n]) {
		dec, err := r.keys.OpenFile(src, c.Size, clean)
		if err != nil {
			c.close()
			return nil, err
		}
		c.ReadSeeker, c.Size = dec, dec.Size()
	} else if _, err := c.Seek(0, io.SeekStart); err != nil {
		c.close()
		return nil, err
	}
	return &c, nil
}

// SealRemote шифрует файлы папки prefix, которые уже лежат в бакете открытыми (до включения шифрования),
// и переносит их в закрытый бакет. Повторный запуск продолжает с того места, где остановился.
func (r *Root) SealRemote(ctx context.Context, prefix string, progress func(rel string, size int64)) error {
	if r.s3 == nil {
		return errors.New("бакет не настроен")
	}
	if r.keys == nil {
		return errors.New("не задан ключ шифрования (MESSAGE_KEY)")
	}
	tmpDir := r.Full("tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	for o := range r.s3.c.ListObjects(ctx, r.s3.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return o.Err
		}
		if !r.Sealed(o.Key) {
			continue
		}
		if err := r.sealObject(ctx, o.Key, tmpDir); err != nil {
			return fmt.Errorf("%s: %w", o.Key, err)
		}
		if progress != nil {
			progress(o.Key, o.Size)
		}
	}
	return ctx.Err()
}

func (r *Root) sealObject(ctx context.Context, key, tmpDir string) error {
	obj, err := r.s3.c.GetObject(ctx, r.s3.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer obj.Close()
	head := make([]byte, seal.HeaderSize)
	n, err := obj.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	target := r.bucketFor(key)
	if seal.IsSealed(head[:n]) && target == r.s3.bucket {
		return nil // уже зашифрован и переносить некуда
	}
	if _, err := obj.Seek(0, io.SeekStart); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(tmpDir, "seal-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if seal.IsSealed(head[:n]) {
		_, err = io.Copy(tmp, obj)
	} else {
		err = r.keys.SealFile(tmp, obj, key)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if _, err := r.s3.c.FPutObject(ctx, target, key, tmp.Name(), sealedPut()); err != nil {
		return err
	}
	if target != r.s3.bucket {
		return r.s3.c.RemoveObject(ctx, r.s3.bucket, key, minio.RemoveObjectOptions{})
	}
	return nil
}

// sealedPut — зашифрованный файл: для бакета это просто байты, кэшировать его в общих кэшах незачем.
func sealedPut() minio.PutObjectOptions {
	return minio.PutObjectOptions{ContentType: "application/octet-stream", CacheControl: "private, max-age=31536000, immutable"}
}

// sealOnDisk — Publish без бакета: зашифрованные папки шифруются прямо на диске.
func (r *Root) sealOnDisk(rels []string) error {
	for _, rel := range rels {
		if rel = Clean(rel); rel == "" || !r.Sealed(rel) {
			continue
		}
		if info, err := os.Stat(r.Full(rel)); err != nil || info.IsDir() {
			continue
		}
		if err := r.sealLocal(rel); err != nil {
			return err
		}
	}
	return nil
}

// sealedOnDisk — файл на диске уже зашифрован.
func (r *Root) sealedOnDisk(rel string) bool {
	f, err := os.Open(r.Full(rel))
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, seal.HeaderSize)
	n, _ := io.ReadFull(f, head)
	return seal.IsSealed(head[:n])
}

// MakePrivateBucket создаёт закрытый бакет S3_PRIVATE_BUCKET, если его ещё нет (без публичного доступа:
// политика и публичный домен не задаются, читать его может только владелец ключей).
func (r *Root) MakePrivateBucket(ctx context.Context) error {
	if r.s3 == nil || r.s3.private == "" {
		return errors.New("не заданы бакет S3 и S3_PRIVATE_BUCKET")
	}
	exists, err := r.s3.c.BucketExists(ctx, r.s3.private)
	if err != nil || exists {
		return err
	}
	return r.s3.c.MakeBucket(ctx, r.s3.private, minio.MakeBucketOptions{Region: r.s3.region})
}
