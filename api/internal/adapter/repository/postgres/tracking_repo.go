package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// WriteTrackingNumber runs a manager's tracking-number change; see
// groupbuy.Repository. Lock sequence (algorithms.md A-19): the owner is found
// without a lock, then its row is locked (the order FOR UPDATE for a
// domestic number: layer 4, and no group buy row at all, because a domestic
// row has no group buy reference; the group buy FOR UPDATE for an overseas
// one: layer 1), then everything is read again and the cap is counted under
// that lock. The tracking_numbers rows are never locked themselves.
func (r *GroupBuyRepository) WriteTrackingNumber(ctx context.Context, target groupbuy.TrackingTarget, trackingID string,
	change func(gb *groupbuy.GroupBuy, current []*groupbuy.TrackingNumber, existing *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error),
) ([]*groupbuy.TrackingNumber, error) {
	var stored []*groupbuy.TrackingNumber
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if trackingID != "" {
			var owners []model.TrackingNumber
			if err := tx.Raw(`SELECT id, group_buy_id, order_id FROM tracking_numbers WHERE id = ?`, trackingID).Scan(&owners).Error; err != nil {
				return err
			}
			if len(owners) == 0 {
				return domainerr.ErrNotFound
			}
			if owners[0].OrderID != nil {
				target = groupbuy.TrackingTarget{OrderID: *owners[0].OrderID}
			} else {
				target = groupbuy.TrackingTarget{GroupBuyID: *owners[0].GroupBuyID}
			}
		}
		var gb *groupbuy.GroupBuy
		if target.OrderID != "" {
			var gbIDs []string
			if err := tx.Raw(`SELECT group_buy_id FROM orders WHERE id = ? FOR UPDATE`, target.OrderID).Scan(&gbIDs).Error; err != nil {
				return err
			}
			if len(gbIDs) == 0 {
				return domainerr.ErrNotFound
			}
			var err error
			if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
				return err
			}
		} else {
			var err error
			if gb, err = lockGroupBuy(tx, target.GroupBuyID); err != nil {
				return err
			}
		}
		current, err := trackingNumbersOf(tx, target)
		if err != nil {
			return err
		}
		var existing *groupbuy.TrackingNumber
		if trackingID != "" {
			for _, n := range current {
				if n.ID == trackingID {
					existing = n
				}
			}
			if existing == nil {
				return domainerr.ErrNotFound // deleted while waiting for the owner's lock
			}
		}
		w, err := change(gb, current, existing)
		if err != nil {
			return err
		}
		var res *gorm.DB
		switch {
		case w.Insert != nil:
			res = tx.Create(model.FromDomainTrackingNumber(w.Insert))
		case w.Update != nil:
			res = tx.Exec(`UPDATE tracking_numbers SET number = ?, note = ?, updated_at = ? WHERE id = ? AND `+ownerColumn(target)+` = ?`,
				w.Update.Number, w.Update.Note, w.Update.UpdatedAt, w.Update.ID, ownerID(target))
		case w.DeleteID != "":
			res = tx.Exec(`DELETE FROM tracking_numbers WHERE id = ? AND `+ownerColumn(target)+` = ?`, w.DeleteID, ownerID(target))
		default:
			return nil
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		stored, err = trackingNumbersOf(tx, target)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return stored, nil
}

// ownerColumn and ownerID name the one column that holds a tracking number's
// owner, and its value.
func ownerColumn(target groupbuy.TrackingTarget) string {
	if target.OrderID != "" {
		return "order_id"
	}
	return "group_buy_id"
}

func ownerID(target groupbuy.TrackingTarget) string {
	if target.OrderID != "" {
		return target.OrderID
	}
	return target.GroupBuyID
}

// trackingNumbersOf reads the numbers of an owner, oldest first.
func trackingNumbersOf(tx *gorm.DB, target groupbuy.TrackingTarget) ([]*groupbuy.TrackingNumber, error) {
	var rows []*model.TrackingNumber
	if err := tx.Where(ownerColumn(target)+" = ?", ownerID(target)).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*groupbuy.TrackingNumber, len(rows))
	for i, n := range rows {
		out[i] = n.ToDomain()
	}
	return out, nil
}
