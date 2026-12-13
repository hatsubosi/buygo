package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// ListRateRoundingTemplates returns one page of the templates, oldest first,
// then by ID, and the total (PG-01).
func (r *GroupBuyRepository) ListRateRoundingTemplates(ctx context.Context, limit, offset int) ([]*groupbuy.RateRoundingTemplate, int, error) {
	var rows []*model.RateRoundingTemplate
	var total int64
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		if err := tx.Model(&model.RateRoundingTemplate{}).Count(&total).Error; err != nil {
			return err
		}
		return tx.Order("created_at, id").Limit(limit).Offset(offset).Find(&rows).Error
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*groupbuy.RateRoundingTemplate, 0, len(rows))
	for _, m := range rows {
		res = append(res, m.ToDomain())
	}
	return res, int(total), nil
}

func (r *GroupBuyRepository) CreateRateRoundingTemplate(ctx context.Context, t *groupbuy.RateRoundingTemplate) error {
	return r.db.WithContext(ctx).Create(model.FromDomainRateRoundingTemplate(t)).Error
}

// UpdateRateRoundingTemplate replaces every field but the ID and the
// creation time.
func (r *GroupBuyRepository) UpdateRateRoundingTemplate(ctx context.Context, t *groupbuy.RateRoundingTemplate) error {
	res := r.db.WithContext(ctx).Model(&model.RateRoundingTemplate{}).Where("id = ?", t.ID).
		Select("name", "source_currency", "exchange_rate", "rounding_method", "rounding_digit").
		Updates(model.FromDomainRateRoundingTemplate(t))
	return rowsOrNotFound(res)
}

func (r *GroupBuyRepository) DeleteRateRoundingTemplate(ctx context.Context, id string) error {
	return rowsOrNotFound(r.db.WithContext(ctx).Delete(&model.RateRoundingTemplate{}, "id = ?", id))
}

// ListSpecTemplates returns one page of the templates, oldest first, then by
// ID, and the total (PG-01).
func (r *GroupBuyRepository) ListSpecTemplates(ctx context.Context, limit, offset int) ([]*groupbuy.SpecTemplate, int, error) {
	var rows []*model.SpecTemplate
	var total int64
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		if err := tx.Model(&model.SpecTemplate{}).Count(&total).Error; err != nil {
			return err
		}
		return tx.Order("created_at, id").Limit(limit).Offset(offset).Find(&rows).Error
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*groupbuy.SpecTemplate, 0, len(rows))
	for _, m := range rows {
		res = append(res, m.ToDomain())
	}
	return res, int(total), nil
}

func (r *GroupBuyRepository) CreateSpecTemplate(ctx context.Context, t *groupbuy.SpecTemplate) error {
	return r.db.WithContext(ctx).Create(model.FromDomainSpecTemplate(t)).Error
}

// UpdateSpecTemplate replaces the name and the spec names.
func (r *GroupBuyRepository) UpdateSpecTemplate(ctx context.Context, t *groupbuy.SpecTemplate) error {
	res := r.db.WithContext(ctx).Model(&model.SpecTemplate{}).Where("id = ?", t.ID).
		Select("name", "spec_names").
		Updates(model.FromDomainSpecTemplate(t))
	return rowsOrNotFound(res)
}

func (r *GroupBuyRepository) DeleteSpecTemplate(ctx context.Context, id string) error {
	return rowsOrNotFound(r.db.WithContext(ctx).Delete(&model.SpecTemplate{}, "id = ?", id))
}

// ManagesAnything answers like ManagementRepository, which owns the query.
func (r *GroupBuyRepository) ManagesAnything(ctx context.Context, userID string) (bool, error) {
	return NewManagementRepository(r.db).ManagesAnything(ctx, userID)
}

func rowsOrNotFound(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return nil
}
