package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// WriteOrderPayment runs a member's payment change; see groupbuy.Repository.
func (r *GroupBuyRepository) WriteOrderPayment(ctx context.Context, orderID, paymentID string,
	change func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error),
) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if paymentID != "" {
			var owners []struct{ OrderID *string }
			if err := tx.Raw(`SELECT order_id FROM payments WHERE id = ?`, paymentID).Scan(&owners).Error; err != nil {
				return err
			}
			if len(owners) == 0 || owners[0].OrderID == nil {
				return domainerr.ErrNotFound // none, or a registration's (AZ-01)
			}
			orderID = *owners[0].OrderID
		}
		var gbIDs []string
		if err := tx.Raw(`SELECT group_buy_id FROM orders WHERE id = ? FOR UPDATE`, orderID).Scan(&gbIDs).Error; err != nil {
			return err
		}
		if len(gbIDs) == 0 {
			return domainerr.ErrNotFound
		}
		if paymentID != "" {
			var ids []string
			if err := tx.Raw(`SELECT id FROM payments WHERE id = ? AND order_id = ? FOR UPDATE`, paymentID, orderID).Scan(&ids).Error; err != nil {
				return err
			}
			if len(ids) == 0 {
				return domainerr.ErrNotFound // deleted while waiting for the order lock
			}
		}
		var err error
		if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
			return err
		}
		o, err := getOrder(tx, orderID)
		if err != nil {
			return err
		}
		w, err := change(gb, o)
		if err != nil {
			return err
		}
		if err := writePayment(tx, w, "order_id", orderID); err != nil {
			return err
		}
		if w != nil {
			if err := writeNotifications(tx, w.Notify); err != nil { // the last write: the outbox is the last layer
				return err
			}
		}
		stored, err = getOrder(tx, orderID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// CancelOrder runs A-3c; see groupbuy.Repository.
func (r *GroupBuyRepository) CancelOrder(ctx context.Context, orderID string, check func(gb *groupbuy.GroupBuy, o *groupbuy.Order) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var gbIDs []string
		if err := tx.Raw(`SELECT group_buy_id FROM orders WHERE id = ?`, orderID).Scan(&gbIDs).Error; err != nil {
			return err
		}
		if len(gbIDs) == 0 {
			return domainerr.ErrNotFound
		}
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, gbIDs[0]).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var specIDs []string
		if err := tx.Raw(`SELECT DISTINCT spec_id FROM order_items WHERE order_id = ?`, orderID).Scan(&specIDs).Error; err != nil {
			return err
		}
		lockedSpecs := make(map[string]bool, len(specIDs))
		if len(specIDs) > 0 {
			var ids []string
			if err := tx.Raw(`SELECT id FROM product_specs WHERE id IN ? ORDER BY id FOR UPDATE`, specIDs).Scan(&ids).Error; err != nil {
				return err
			}
			for _, id := range ids {
				lockedSpecs[id] = true
			}
		}
		var ids []string
		if err := tx.Raw(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, orderID).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return domainerr.ErrNotFound // cancelled while waiting for the locks
		}
		o, err := getOrder(tx, orderID)
		if err != nil {
			return err
		}
		for _, it := range o.Items {
			if !lockedSpecs[it.SpecID] {
				return conflict() // an item on another spec came in before the order lock
			}
		}
		gb, err := getGroupBuy(tx, gbIDs[0])
		if err != nil {
			return err
		}
		if err := check(gb, o); err != nil {
			return err
		}
		res := tx.Exec(`DELETE FROM orders WHERE id = ?`, orderID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		return nil
	})
	return txError(err)
}

// writePayment applies w to the payments of one order or registration
// (owner is "order_id" or "registration_id"): every UPDATE and DELETE states
// the status it expects, and anything but one row changed is a conflict.
// A nil w writes nothing.
func writePayment(tx *gorm.DB, w *payment.Write, owner, ownerID string) error {
	if w == nil {
		return nil
	}
	var res *gorm.DB
	switch {
	case w.Insert != nil:
		res = tx.Create(model.FromDomainPayment(w.Insert))
	case w.Update != nil:
		m := model.FromDomainPayment(w.Update)
		res = tx.Exec(`UPDATE payments SET method = ?, account_last5 = ?, amount = ?, paid_at = ?
			WHERE id = ? AND `+owner+` = ? AND status = 'pending'`,
			m.Method, m.AccountLast5, m.Amount, m.PaidAt, m.ID, ownerID)
	case w.DeleteID != "":
		res = tx.Exec(`DELETE FROM payments WHERE id = ? AND `+owner+` = ? AND status = 'pending'`, w.DeleteID, ownerID)
	case w.Review != nil:
		m := model.FromDomainPayment(w.Review.Record)
		res = tx.Exec(`UPDATE payments SET status = ?, reject_reason = ?, confirmed_at = ?, confirmed_by = ?
			WHERE id = ? AND `+owner+` = ? AND status = ? AND amount = ?`,
			m.Status, m.RejectReason, m.ConfirmedAt, m.ConfirmedBy,
			m.ID, ownerID, string(w.Review.FromStatus), w.Review.FromAmount)
	default:
		return nil
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return conflict()
	}
	return nil
}
