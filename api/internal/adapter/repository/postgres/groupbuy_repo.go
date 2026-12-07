package postgres

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

type GroupBuyRepository struct {
	db *gorm.DB
}

func NewGroupBuyRepository(db *gorm.DB) *GroupBuyRepository {
	return &GroupBuyRepository{db: db}
}

// GroupBuy Core
func (r *GroupBuyRepository) Create(ctx context.Context, gb *groupbuy.GroupBuy) error {
	return r.CreateWithTx(ctx, gb)
}

func (r *GroupBuyRepository) CreateWithTx(ctx context.Context, gb *groupbuy.GroupBuy) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m := model.FromDomainGroupBuy(gb)

		// 1. Create GroupBuy (and Products by cascade, excluding Users)
		if err := tx.Omit("Creator", "Managers").Create(m).Error; err != nil {
			return err
		}

		// 2. Associate Managers
		if len(m.Managers) > 0 {
			if err := tx.Model(m).Omit("Managers.*").Association("Managers").Replace(m.Managers); err != nil {
				return err
			}
		}

		return nil
	})
}

func (r *GroupBuyRepository) GetByID(ctx context.Context, id string) (*groupbuy.GroupBuy, error) {
	var m model.GroupBuy
	if err := r.db.WithContext(ctx).
		Preload("Creator").
		Preload("Managers").
		Preload("Products.Specs").
		First(&m, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainerr.ErrNotFound
		}
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *GroupBuyRepository) List(ctx context.Context, limit, offset int, userID string, isSysAdmin bool, manageOnly bool) ([]*groupbuy.GroupBuy, error) {
	var models []*model.GroupBuy

	query := r.db.WithContext(ctx).
		Limit(limit).Offset(offset).
		Preload("Creator")

	// Filter Logic:
	// If SysAdmin: Show ALL
	// Else If userID provided:
	//   If manageOnly: Show (Creator=userID OR Manager=userID)
	//   Else: Show (Active/Ended) OR (Creator=userID OR Manager=userID)
	// Else: Show (Active/Ended) ONLY

	if isSysAdmin {
		// No filter
	} else if userID != "" {
		if manageOnly {
			// Strict Manager View
			query = query.Where(
				r.db.Where("creator_id = ?", userID).
					Or("id IN (?)", r.db.Table("project_managers").Select("group_buy_id").Where("user_id = ?", userID)),
			)
		} else {
			// Public + My Items View
			query = query.Where(
				r.db.Where("status IN ?", []int{int(groupbuy.GroupBuyStatusActive), int(groupbuy.GroupBuyStatusEnded)}).
					Or("creator_id = ?", userID).
					Or("id IN (?)", r.db.Table("project_managers").Select("group_buy_id").Where("user_id = ?", userID)),
			)
		}
	} else {
		// Public Only
		query = query.Where("status IN ?", []int{int(groupbuy.GroupBuyStatusActive), int(groupbuy.GroupBuyStatusEnded)})
	}

	if err := query.Find(&models).Error; err != nil {
		return nil, err
	}

	var res []*groupbuy.GroupBuy
	for _, m := range models {
		res = append(res, m.ToDomain())
	}
	return res, nil
}

func (r *GroupBuyRepository) Update(ctx context.Context, gb *groupbuy.GroupBuy) error {
	m := model.FromDomainGroupBuy(gb)

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Update basic fields
		// Use Select + Updates(struct) to ensure GORM serializers (JSON) run and zero values are updated.
		if err := tx.Model(&model.GroupBuy{ID: m.ID}).
			Select("Title", "Description", "Status", "CoverImage", "Deadline", "PaymentMethods", "ShippingConfigs", "ExchangeRate", "RoundingMethod", "RoundingDigit", "SourceCurrency").
			Updates(m).Error; err != nil {
			return err
		}

		// 2. Replace Products
		if len(m.Products) > 0 {
			// Using Association.Replace works for relationships, but for updating fields on the child models
			// (like ExchangeRate on an existing Product), it might depend on GORM configuration (FullSaveAssociations).
			// To be safe and explicit:
			// 1. Replace the association (handles FKs and insertions/deletions from the set)
			if err := tx.Model(&model.GroupBuy{ID: m.ID}).Association("Products").Replace(m.Products); err != nil {
				return err
			}

			// 2. Explicitly Save products to ensure all fields are updated (Upsert)
			// This addresses the issue where "Replace" might just manage the relationship and not sending UPDATE for changed fields of existing records.
			// Batched Upsert constraint on ID.
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				UpdateAll: true,
			}).Create(m.Products).Error; err != nil {
				return err
			}
		} else {
			// ... (clear logic)
			if err := tx.Model(&model.GroupBuy{ID: m.ID}).Association("Products").Clear(); err != nil {
				return err
			}
		}

		// 3. Replace Managers
		if err := tx.Model(&model.GroupBuy{ID: m.ID}).Omit("Managers.*").Association("Managers").Replace(m.Managers); err != nil {
			return err
		}

		return nil
	})
}

// Product Methods
func (r *GroupBuyRepository) AddProduct(ctx context.Context, product *groupbuy.Product) error {
	m := model.FromDomainProduct(product)
	return r.db.WithContext(ctx).Create(m).Error
}

func (r *GroupBuyRepository) DeleteProduct(ctx context.Context, groupBuyID, productID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Check existing orders
		var count int64
		if err := tx.Model(&model.OrderItem{}).
			Joins("JOIN orders ON orders.id = order_items.order_id").
			Where("orders.group_buy_id = ? AND order_items.product_id = ?", groupBuyID, productID).
			Count(&count).Error; err != nil {
			return err
		}

		if count > 0 {
			return errors.New("cannot delete product: existing orders found")
		}

		// 2. Delete the specs first: fk_products_specs has no ON DELETE CASCADE.
		// Only when the product belongs to this group buy.
		owned := tx.Model(&model.Product{}).Select("id").Where("id = ? AND group_buy_id = ?", productID, groupBuyID)
		if err := tx.Where("product_id IN (?)", owned).Delete(&model.ProductSpec{}).Error; err != nil {
			return err
		}

		// 3. Delete the product
		return tx.Where("id = ? AND group_buy_id = ?", productID, groupBuyID).Delete(&model.Product{}).Error
	})
}

// Category Methods

func (r *GroupBuyRepository) CreateCategory(ctx context.Context, c *groupbuy.Category) error {
	m := model.FromDomainCategory(c)
	return r.db.WithContext(ctx).Create(m).Error
}

func (r *GroupBuyRepository) ListCategories(ctx context.Context) ([]*groupbuy.Category, error) {
	var models []*model.Category
	if err := r.db.WithContext(ctx).Find(&models).Error; err != nil {
		return nil, err
	}

	var res []*groupbuy.Category
	for _, m := range models {
		res = append(res, m.ToDomain())
	}
	return res, nil
}
