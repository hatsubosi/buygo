package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// ManagementRepository answers whether a user creates or manages anything.
type ManagementRepository struct {
	db *gorm.DB
}

func NewManagementRepository(db *gorm.DB) *ManagementRepository {
	return &ManagementRepository{db: db}
}

// ManagesAnything reports whether userID is the creator or a current manager
// of at least one group buy or event.
func (r *ManagementRepository) ManagesAnything(ctx context.Context, userID string) (bool, error) {
	var found bool
	err := r.db.WithContext(ctx).Raw(`
SELECT EXISTS (SELECT 1 FROM group_buys WHERE creator_id = @id)
    OR EXISTS (SELECT 1 FROM group_buy_managers WHERE user_id = @id)
    OR EXISTS (SELECT 1 FROM events WHERE creator_id = @id)
    OR EXISTS (SELECT 1 FROM event_managers WHERE user_id = @id)`,
		map[string]any{"id": userID}).Scan(&found).Error
	return found, err
}

// AcceptManagerInvite is A-1c. The group buy row is locked FOR SHARE before
// the invite row (the lock order of algorithms.md: group_buys first), so a
// delete of the group buy and an accept cannot wait on each other.
func (r *ManagementRepository) AcceptManagerInvite(ctx context.Context, tokenHash []byte, userID string, now time.Time) (*user.ManagerInviteTarget, error) {
	var target *user.ManagerInviteTarget
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var peek []struct{ GroupBuyID *string }
		if err := tx.Raw(`SELECT group_buy_id FROM manager_invites WHERE token_hash = ?`, tokenHash).Scan(&peek).Error; err != nil {
			return err
		}
		// Event invites are accepted from work item 5-2 on; until then no
		// event invite can exist, so one found here is treated as unknown.
		if len(peek) == 0 || peek[0].GroupBuyID == nil {
			return domainerr.ErrNotFound
		}
		groupBuyID := *peek[0].GroupBuyID
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, groupBuyID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var rows []struct {
			ID        string
			ExpiresAt time.Time
			RevokedAt *time.Time
			UsedAt    *time.Time
		}
		if err := tx.Raw(`SELECT id, expires_at, revoked_at, used_at FROM manager_invites WHERE token_hash = ? FOR UPDATE`, tokenHash).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return domainerr.ErrNotFound
		}
		inv := rows[0]
		if inv.RevokedAt != nil || inv.UsedAt != nil || !inv.ExpiresAt.After(now) {
			return domainerr.WithReason(domainerr.ErrFailedPrecondition, domainerr.ReasonInviteUnusable, "這個邀請連結已過期、已撤銷或已被使用")
		}
		target = &user.ManagerInviteTarget{GroupBuyID: groupBuyID}
		var already bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM group_buys WHERE id = @gb AND creator_id = @u)
			OR EXISTS (SELECT 1 FROM group_buy_managers WHERE group_buy_id = @gb AND user_id = @u)`,
			map[string]any{"gb": groupBuyID, "u": userID}).Scan(&already).Error; err != nil {
			return err
		}
		if already {
			return nil
		}
		if err := tx.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, groupBuyID, userID).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE manager_invites SET used_at = ?, used_by = ? WHERE id = ?`, now, userID, inv.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return target, nil
}
