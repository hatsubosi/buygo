package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
)

// The part of PictureRefRepository that make-previews uses (PV-10).

// conn is the connection that holds the lock, while it is held, as for
// IsReferenced.
func (r *PictureRefRepository) conn(ctx context.Context) *gorm.DB {
	if r.locked != nil {
		return r.locked.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

// CoverKeys is what the cover column of every group buy and event holds,
// whatever the row's status.
func (r *PictureRefRepository) CoverKeys(ctx context.Context) ([]string, error) {
	var keys []string
	err := r.conn(ctx).Raw(`SELECT cover_image_key FROM group_buys WHERE cover_image_key <> ''
		UNION SELECT cover_image_key FROM events WHERE cover_image_key <> ''`).Scan(&keys).Error
	return keys, err
}

// PreviewFileIDs is the file id of every copy recorded.
func (r *PictureRefRepository) PreviewFileIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := r.conn(ctx).Raw(`SELECT file_id::text FROM image_previews`).Scan(&ids).Error
	return ids, err
}

// SaveCopy writes the row of the file, or writes over the one it has.
func (r *PictureRefRepository) SaveCopy(ctx context.Context, fileID string, width, height int, at time.Time) error {
	return saveCopy(r.conn(ctx), fileID, width, height, at)
}

// DeleteCopy deletes the file's row; a file with none is not an error.
func (r *PictureRefRepository) DeleteCopy(ctx context.Context, fileID string) error {
	return r.conn(ctx).Delete(&model.ImagePreview{}, "file_id = ?", fileID).Error
}
