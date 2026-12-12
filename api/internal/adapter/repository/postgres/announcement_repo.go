package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/announcement"
)

// AnnouncementRepository stores site-wide announcements.
type AnnouncementRepository struct {
	db *gorm.DB
}

func NewAnnouncementRepository(db *gorm.DB) *AnnouncementRepository {
	return &AnnouncementRepository{db: db}
}

var _ announcement.Repository = (*AnnouncementRepository)(nil)

// List orders pinned first, then newest start, then id. "Active" is judged
// at f.Now, which the caller takes from its clock, not from the database.
func (r *AnnouncementRepository) List(ctx context.Context, f announcement.ListFilter) ([]*announcement.Announcement, int, error) {
	q := r.db.WithContext(ctx).Model(&model.Announcement{})
	if !f.IncludeInactive {
		q = q.Where("starts_at <= ? AND (ends_at IS NULL OR ends_at > ?)", f.Now, f.Now)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []*model.Announcement
	if err := q.Order("pinned DESC, starts_at DESC, id").Limit(f.Limit).Offset(f.Offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*announcement.Announcement, 0, len(rows))
	for _, m := range rows {
		out = append(out, m.ToDomain())
	}
	return out, int(total), nil
}

func (r *AnnouncementRepository) Create(ctx context.Context, a *announcement.Announcement) error {
	return r.db.WithContext(ctx).Create(model.FromDomainAnnouncement(a)).Error
}

// Update writes the editable fields and the new updated_at in one
// statement and reads the row back in the same transaction.
func (r *AnnouncementRepository) Update(ctx context.Context, a *announcement.Announcement) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Announcement{}).Where("id = ?", a.ID).
			Select("title", "body", "pinned", "starts_at", "ends_at", "updated_at").
			UpdateColumns(model.FromDomainAnnouncement(a)) // not Updates: GORM would overwrite updated_at with its own time.Now()
		if err := rowsOrNotFound(res); err != nil {
			return err
		}
		var m model.Announcement
		if err := tx.First(&m, "id = ?", a.ID).Error; err != nil {
			return err
		}
		*a = *m.ToDomain()
		return nil
	})
}

func (r *AnnouncementRepository) Delete(ctx context.Context, id string) error {
	return rowsOrNotFound(r.db.WithContext(ctx).Delete(&model.Announcement{}, "id = ?", id))
}
