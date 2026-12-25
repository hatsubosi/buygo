package model

import "time"

// ImagePreview is a row of image_previews: the JPEG copy of the cover whose
// file is named by FileID.
type ImagePreview struct {
	FileID    string `gorm:"primaryKey"`
	Width     int
	Height    int
	CreatedAt time.Time
}

func (ImagePreview) TableName() string { return "image_previews" }
