package storage

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
)

// BackupPrefix — папка резервных копий в закрытом бакете.
const BackupPrefix = "backups/"

// ErrNoBackupBucket — нет бакета S3 или S3_PRIVATE_BUCKET: копии остаются только на диске.
var ErrNoBackupBucket = errors.New("не заданы бакет S3 и S3_PRIVATE_BUCKET")

// backupBucket — только закрытый бакет: в публичном дамп базы был бы виден по ссылке.
func (r *Root) backupBucket() (string, error) {
	if r.s3 == nil || r.s3.private == "" {
		return "", ErrNoBackupBucket
	}
	return r.s3.private, nil
}

// UploadBackup кладёт файл резервной копии в закрытый бакет (backups/<имя файла>).
func (r *Root) UploadBackup(ctx context.Context, file string) (string, error) {
	bucket, err := r.backupBucket()
	if err != nil {
		return "", err
	}
	key := BackupPrefix + filepath.Base(file)
	_, err = r.s3.c.FPutObject(ctx, bucket, key, file, minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return key, err
}

// PruneBackups удаляет из бакета копии старше cutoff и возвращает их имена.
func (r *Root) PruneBackups(ctx context.Context, cutoff time.Time) ([]string, error) {
	bucket, err := r.backupBucket()
	if err != nil {
		return nil, err
	}
	var removed []string
	for obj := range r.s3.c.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: BackupPrefix}) {
		if obj.Err != nil {
			return removed, obj.Err
		}
		if !strings.HasPrefix(path.Base(obj.Key), "anidale-") || !obj.LastModified.Before(cutoff) {
			continue
		}
		if err := r.s3.c.RemoveObject(ctx, bucket, obj.Key, minio.RemoveObjectOptions{}); err != nil {
			return removed, err
		}
		removed = append(removed, obj.Key)
	}
	return removed, nil
}
