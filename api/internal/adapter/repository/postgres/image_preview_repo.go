package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
)

// ImagePreviewRepository records which covers have a JPEG copy.
type ImagePreviewRepository struct{ db *gorm.DB }

// NewImagePreviewRepository gives a repository over db.
func NewImagePreviewRepository(db *gorm.DB) *ImagePreviewRepository {
	return &ImagePreviewRepository{db: db}
}

// SaveCopy writes the row of the file, or writes over the one it has: one
// statement of its own, which takes no lock in the lock order
// (docs/algorithms.md).
func (r *ImagePreviewRepository) SaveCopy(ctx context.Context, fileID string, width, height int, at time.Time) error {
	return saveCopy(r.db.WithContext(ctx), fileID, width, height, at)
}

func saveCopy(db *gorm.DB, fileID string, width, height int, at time.Time) error {
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "file_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"width", "height", "created_at"}),
	}).Create(&model.ImagePreview{FileID: fileID, Width: width, Height: height, CreatedAt: at}).Error
}
