package postgres

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// AcceptProposal accepts a proposal; see groupbuy.Repository.
func (r *GroupBuyRepository) AcceptProposal(ctx context.Context, id, reviewerID string,
	check func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error,
	newOrder func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal, contact *groupbuy.ProposerContact) (*groupbuy.Order, error),
	build func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, p *groupbuy.Proposal, o *groupbuy.Order, isNew, suspended bool) (*groupbuy.Product, *groupbuy.OrderWrite, error),
) (*groupbuy.Proposal, *groupbuy.Order, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Proposal
	var order *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p *groupbuy.Proposal
		var err error
		if gb, p, err = lockProposal(tx, id); err != nil {
			return err
		}
		if err := check(gb, p); err != nil {
			return err
		}
		contact, err := readContact(tx, proposerSQL, p.GroupBuyID, p.UserID)
		if err != nil {
			return err
		}
		suspended, err := lockReviewUsers(tx, p.UserID, reviewerID)
		if err != nil {
			return err
		}

		row, err := newOrder(gb, p, contact)
		if err != nil {
			return err
		}
		isNew := false
		if row != nil {
			m := model.FromDomainOrder(row)
			res := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "group_buy_id"}, {Name: "user_id"}},
				DoNothing: true,
			}).Omit("User", "Items").Create(m)
			if res.Error != nil {
				return res.Error
			}
			isNew = res.RowsAffected == 1
		}
		var ids []string
		if err := tx.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ? FOR UPDATE`, p.GroupBuyID, p.UserID).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			if row != nil {
				return conflict() // cancelled while this waited for it
			}
			return domainerr.ErrFailedPrecondition
		}
		o, err := getOrder(tx, ids[0])
		if err != nil {
			return err
		}
		// Read again, as SaveOrder does: what is owed is computed from what
		// holds now that the order is locked.
		if gb, err = getGroupBuy(tx, p.GroupBuyID); err != nil {
			return err
		}
		product, w, err := build(orderTx{tx: tx}, gb, p, o, isNew, suspended)
		if err != nil {
			return err
		}
		if err := tx.Omit("Proposer").Create(model.FromDomainProduct(product)).Error; err != nil {
			return err
		}
		if err := writeOrder(tx, o.ID, w); err != nil {
			return err
		}
		if err := decide(tx, p); err != nil {
			return err
		}
		if stored, err = getProposal(tx, p.ID); err != nil {
			return err
		}
		if order, err = getOrder(tx, o.ID); err != nil {
			return err
		}
		return writeOrderNotices(tx, w.Notices, gb, order)
	})
	if err != nil {
		return nil, nil, nil, txError(err)
	}
	return stored, order, gb, nil
}

// lockReviewUsers takes the proposer's and the reviewer's user rows FOR KEY
// SHARE, in ID order, before anything that refers to either is written: a
// change of role or suspension locks two users in that order, and the
// foreign keys would otherwise take these two in the order of the writes
// (algorithms.md, lock order). It then reads whether the proposer is
// suspended, which no change can alter while the lock is held.
func lockReviewUsers(tx *gorm.DB, proposerID, reviewerID string) (suspended bool, err error) {
	if err := lockLiveUsers(tx, []string{proposerID, reviewerID}); err != nil {
		if !errors.Is(err, domainerr.ErrNotFound) {
			return false, err
		}
		if gone := lockLiveUser(tx, reviewerID); errors.Is(gone, domainerr.ErrNotFound) {
			return false, domainerr.ErrUnauthorized
		}
		return false, err
	}
	err = tx.Raw(`SELECT suspended_at IS NOT NULL FROM users WHERE id = ?`, proposerID).Scan(&suspended).Error
	return suspended, err
}

// decide writes what was decided about a pending proposal: its status,
// reason, product, who and when.
func decide(tx *gorm.DB, p *groupbuy.Proposal) error {
	res := tx.Model(&model.Proposal{}).Where("id = ? AND status = 'pending'", p.ID).
		Select("Status", "RejectReason", "ProductID", "DecidedBy", "DecidedAt", "UpdatedAt").
		UpdateColumns(model.FromDomainProposal(p))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return conflict()
	}
	return nil
}

// RejectProposal rejects a proposal; see groupbuy.Repository.
func (r *GroupBuyRepository) RejectProposal(ctx context.Context, id, reviewerID string,
	reject func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) ([]notify.Pending, error),
) (*groupbuy.Proposal, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Proposal
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p *groupbuy.Proposal
		var err error
		if gb, p, err = lockProposal(tx, id); err != nil {
			return err
		}
		letters, err := reject(gb, p)
		if err != nil {
			return err
		}
		if err := lockLiveUser(tx, reviewerID); err != nil {
			if errors.Is(err, domainerr.ErrNotFound) {
				return domainerr.ErrUnauthorized
			}
			return err
		}
		if err := decide(tx, p); err != nil {
			return err
		}
		if stored, err = getProposal(tx, p.ID); err != nil {
			return err
		}
		// Last: the outbox is the last layer of the lock order.
		return writeNotifications(tx, letters)
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// ConvertProposedProduct lists a proposed product; see groupbuy.Repository.
// The group buy is held FOR UPDATE: an order save reads proposed_by without
// locking the product, so it must not run alongside.
func (r *GroupBuyRepository) ConvertProposedProduct(ctx context.Context, productID string,
	check func(gb *groupbuy.GroupBuy, p *groupbuy.Product) error,
) (*groupbuy.Product, error) {
	var stored *groupbuy.Product
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var gbIDs []string
		if err := tx.Raw(`SELECT group_buy_id FROM products WHERE id = ?`, productID).Scan(&gbIDs).Error; err != nil {
			return err
		}
		if len(gbIDs) == 0 {
			return domainerr.ErrNotFound
		}
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR UPDATE`, gbIDs[0]).Scan(&locked).Error; err != nil {
			return err
		}
		gb, err := getGroupBuy(tx, gbIDs[0])
		if err != nil {
			return err
		}
		p, err := findProduct(gb, productID)
		if err != nil {
			return err
		}
		if err := check(gb, p); err != nil {
			return err
		}
		if err := tx.Raw(`SELECT id FROM product_specs WHERE product_id = ? ORDER BY id FOR UPDATE`, productID).Scan(&locked).Error; err != nil {
			return err
		}
		if err := tx.Raw(`SELECT id FROM orders WHERE id IN (SELECT order_id FROM order_items WHERE product_id = ?)
			ORDER BY id FOR UPDATE`, productID).Scan(&locked).Error; err != nil {
			return err
		}
		res := tx.Exec(`UPDATE products SET proposed_by = NULL, sort_order =
				(SELECT COALESCE(MAX(sort_order) + 1, 0) FROM products WHERE group_buy_id = ? AND proposed_by IS NULL)
			WHERE id = ? AND proposed_by IS NOT NULL`, gbIDs[0], productID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		// A listed product has no proxy fee (PX-32): what it was proposed
		// with goes, off its lines too, and the specs' locks keep a save
		// from pinning it again.
		if err := tx.Exec(`UPDATE product_specs SET proxy_fee_final = 0, vip_proxy_fee_final = NULL WHERE product_id = ?`, productID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE order_items SET unit_fee = 0 WHERE product_id = ? AND unit_fee <> 0`, productID).Error; err != nil {
			return err
		}
		if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
			return err
		}
		stored, err = findProduct(gb, productID)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return stored, nil
}
