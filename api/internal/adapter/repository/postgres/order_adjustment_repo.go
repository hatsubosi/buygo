package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// WriteOrderAdjustment runs a manager's adjustment change; see
// groupbuy.Repository. Every write of an order's adjustments holds the
// order row, so they queue on it.
func (r *GroupBuyRepository) WriteOrderAdjustment(ctx context.Context, orderID, adjustmentID string,
	change func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*groupbuy.AdjustmentWrite, error),
) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if adjustmentID != "" {
			var owners []string
			if err := tx.Raw(`SELECT order_id FROM order_adjustments WHERE id = ?`, adjustmentID).Scan(&owners).Error; err != nil {
				return err
			}
			if len(owners) == 0 {
				return domainerr.ErrNotFound
			}
			orderID = owners[0]
		}
		var gbIDs []string
		if err := tx.Raw(`SELECT group_buy_id FROM orders WHERE id = ? FOR UPDATE`, orderID).Scan(&gbIDs).Error; err != nil {
			return err
		}
		if len(gbIDs) == 0 {
			return domainerr.ErrNotFound
		}
		var err error
		if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
			return err
		}
		o, err := getOrder(tx, orderID)
		if err != nil {
			return err
		}
		if adjustmentID != "" && o.FindAdjustment(adjustmentID) == nil {
			return domainerr.ErrNotFound // deleted while waiting for the order lock
		}
		w, err := change(gb, o)
		if err != nil {
			return err
		}
		var res *gorm.DB
		switch {
		case w.Insert != nil:
			res = tx.Create(model.FromDomainAdjustment(w.Insert))
		case w.Update != nil:
			res = tx.Exec(`UPDATE order_adjustments SET label = ?, amount = ?, updated_at = ? WHERE id = ? AND order_id = ?`,
				w.Update.Label, w.Update.Amount, w.Update.UpdatedAt, w.Update.ID, orderID)
		case w.DeleteID != "":
			res = tx.Exec(`DELETE FROM order_adjustments WHERE id = ? AND order_id = ?`, w.DeleteID, orderID)
		default:
			return nil
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		if stored, err = getOrder(tx, orderID); err != nil {
			return err
		}
		return writeOrderNotices(tx, w.Notices, gb, stored)
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}
