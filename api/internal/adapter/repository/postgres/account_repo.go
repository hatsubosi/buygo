package postgres

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/account"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// AccountRepository deletes users on their own request (A-13c).
type AccountRepository struct {
	db *gorm.DB
}

func NewAccountRepository(db *gorm.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

var _ account.Repository = (*AccountRepository)(nil)

func (r *AccountRepository) Load(ctx context.Context, userID string) (*account.Holdings, error) {
	var h *account.Holdings
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		h, err = loadHoldings(ctx, tx, userID)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return h, err
}

func loadHoldings(ctx context.Context, tx *gorm.DB, userID string) (*account.Holdings, error) {
	u, err := NewUserRepository(tx).GetByID(ctx, userID)
	if errors.Is(err, user.ErrNotFound) {
		return nil, domainerr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	h := &account.Holdings{User: u}
	if h.Orders, h.GroupBuys, err = NewGroupBuyRepository(tx).ListUserOrders(ctx, userID); err != nil {
		return nil, err
	}
	if h.Registrations, h.Events, _, err = NewEventRepository(tx).ListUserRegistrations(ctx, userID, math.MaxInt32, 0); err != nil {
		return nil, err
	}
	if h.OwnGroupBuys, err = createdBy(tx, groupBuyKind, userID); err != nil {
		return nil, err
	}
	if h.OwnEvents, err = createdBy(tx, eventKind, userID); err != nil {
		return nil, err
	}
	err = tx.Raw(proposedGroupBuys, map[string]any{"id": userID}).Scan(&h.ProposedGroupBuys).Error
	return h, err
}

// proposedGroupBuys are the group buys @id has a proposal or a proposer's row
// in. Both tables: after the 90-day clearing a proposal may have no row left
// in proposers (A-13b).
const proposedGroupBuys = `SELECT group_buy_id FROM proposers WHERE user_id = @id
	UNION SELECT group_buy_id FROM proposals WHERE user_id = @id`

func createdBy(tx *gorm.DB, k ownerKind, userID string) ([]account.Owned, error) {
	var rows []struct{ ID, Title, Status string }
	if err := tx.Raw(`SELECT id, title, status FROM `+k.table+` WHERE creator_id = ? ORDER BY created_at DESC, id`, userID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]account.Owned, 0, len(rows))
	for _, row := range rows {
		out = append(out, account.Owned{ID: row.ID, Title: row.Title, Status: lifecycle.FromText(row.Status)})
	}
	return out, nil
}

// holdingLocks take what Holdings is read from, in the lock order of
// algorithms.md. The user's own row comes last: every other transaction that
// needs it has taken its group buy, event, order or registration before.
var holdingLocks = []string{
	`SELECT id FROM group_buys WHERE creator_id = @id OR id IN (SELECT group_buy_id FROM orders WHERE user_id = @id)
		OR id IN (SELECT group_buy_id FROM group_buy_vips WHERE user_id = @id)
		OR id IN (` + proposedGroupBuys + `) ORDER BY id FOR UPDATE`,
	`SELECT id FROM events WHERE creator_id = @id OR id IN (SELECT event_id FROM registrations WHERE user_id = @id) ORDER BY id FOR UPDATE`,
	`SELECT id FROM orders WHERE user_id = @id ORDER BY id FOR UPDATE`,
	`SELECT id FROM registrations WHERE user_id = @id ORDER BY id FOR UPDATE`,
	`SELECT id FROM users WHERE id = @id FOR UPDATE`,
}

// clearUser is AU-15. The orders', registrations' and payments' updated_at
// and everything about goods, money and attendance stay. The managers' rows
// go before the invites, the order deleteManager uses: the other way round,
// a deletion and the removal of the same person as a manager could each
// hold what the other waits for.
var clearUser = []string{
	`UPDATE orders SET contact_platform = @platform, contact_handle = @handle, note = NULL, recipient_name = NULL, recipient_phone = NULL,
		address = NULL, store_brand = NULL, store_name = NULL, pickup_external_url = NULL WHERE user_id = @id`,
	`DELETE FROM tracking_numbers WHERE order_id IN (SELECT id FROM orders WHERE user_id = @id)`,
	`UPDATE registrations SET contact_platform = @platform, contact_handle = @handle, note = NULL WHERE user_id = @id`,
	`UPDATE payments SET account_last5 = NULL, reject_reason = NULL WHERE (account_last5 IS NOT NULL OR reject_reason IS NOT NULL) AND (order_id IN (SELECT id FROM orders WHERE user_id = @id)
		OR registration_id IN (SELECT id FROM registrations WHERE user_id = @id))`,
	`UPDATE group_buys SET organizer_contacts = '[]', transfer_instructions = NULL, discord_webhook_url = NULL,
		discord_webhook_failed_at = NULL WHERE creator_id = @id`,
	`UPDATE events SET organizer_contacts = '[]', transfer_instructions = NULL, discord_webhook_url = NULL,
		discord_webhook_failed_at = NULL WHERE creator_id = @id`,
	`DELETE FROM group_buy_managers WHERE user_id = @id`,
	`DELETE FROM event_managers WHERE user_id = @id`,
	`UPDATE manager_invites SET revoked_at = @now WHERE created_by = @id AND used_at IS NULL AND revoked_at IS NULL`,
	`DELETE FROM favorite_managers WHERE owner_id = @id OR user_id = @id`,
	`DELETE FROM favorite_vips WHERE owner_id = @id OR user_id = @id`,
	// The VIP rows of group buys with an order stay: whole-order goods are
	// computed on every read, so dropping one would raise the payable of
	// settled and archived orders.
	`DELETE FROM group_buy_vips v WHERE v.user_id = @id
		AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.group_buy_id = v.group_buy_id AND o.user_id = v.user_id)`,
	`DELETE FROM access_tokens WHERE user_id = @id`,
	`DELETE FROM sessions WHERE user_id = @id`,
	`DELETE FROM user_identities WHERE user_id = @id`,
	// The users row is kept, so no cascade removes the pending address; the
	// users row is held, as for every write of email_changes.
	`DELETE FROM email_changes WHERE user_id = @id`,
	// PX-38: what waits or was turned down goes; what was accepted stays, as
	// it says where a line of their order came from, without the link and
	// the note. Their proposed products stay theirs (proposed_by): without
	// it everyone would see them.
	`DELETE FROM proposals WHERE user_id = @id AND status <> 'accepted'`,
	`UPDATE proposals SET url = NULL, note = NULL WHERE user_id = @id AND (url IS NOT NULL OR note IS NOT NULL)`,
	`UPDATE products SET source_url = NULL WHERE proposed_by = @id AND source_url IS NOT NULL`,
	`UPDATE product_specs SET source_url = NULL WHERE source_url IS NOT NULL
		AND product_id IN (SELECT id FROM products WHERE proposed_by = @id)`,
	`DELETE FROM proposers WHERE user_id = @id`,
	`UPDATE users SET display_name = @name, avatar_url = NULL, email = NULL, role = 'user',
		default_contact_platform = NULL, default_contact_handle = NULL, email_confirmed_at = NULL,
		unsubscribe_token = NULL, notify_activity = false, notify_deadline = false, deleted_at = @now WHERE id = @id`,
	// Last, the outbox being the last layer of the lock order; the rows are
	// locked by ID, as everything that locks several of them does (A-20).
	`DELETE FROM notifications WHERE id IN (SELECT id FROM notifications WHERE user_id = @id
		ORDER BY id FOR UPDATE)`,
}

func (r *AccountRepository) Delete(ctx context.Context, userID string, now time.Time, check func(*account.Holdings) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked := make([][]string, len(holdingLocks))
		for i, q := range holdingLocks {
			if err := tx.Raw(q, map[string]any{"id": userID}).Scan(&locked[i]).Error; err != nil {
				return err
			}
		}
		h, err := loadHoldings(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !holdsAll(h, locked) {
			return conflict()
		}
		if err := check(h); err != nil {
			return err
		}
		for _, q := range clearUser {
			if err := tx.Exec(q, map[string]any{
				"id": userID, "now": now, "name": user.DeletedDisplayName,
				"platform": user.DeletedContactPlatform, "handle": user.DeletedContactHandle,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return txError(err)
}

func (r *AccountRepository) IsDeleted(ctx context.Context, userID string) (bool, error) {
	var deleted bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM users WHERE id = ? AND deleted_at IS NOT NULL)`, userID).Scan(&deleted).Error
	return deleted, err
}

// holdsAll reports whether every row of h was locked. One that another
// transaction added between two of the locks was not: it committed before
// the user's row was taken, and none can be added after.
func holdsAll(h *account.Holdings, locked [][]string) bool {
	for _, o := range h.Orders {
		if !slices.Contains(locked[2], o.ID) || !slices.Contains(locked[0], o.GroupBuyID) {
			return false
		}
	}
	for _, reg := range h.Registrations {
		if !slices.Contains(locked[3], reg.ID) || !slices.Contains(locked[1], reg.EventID) {
			return false
		}
	}
	for _, g := range h.OwnGroupBuys {
		if !slices.Contains(locked[0], g.ID) {
			return false
		}
	}
	for _, e := range h.OwnEvents {
		if !slices.Contains(locked[1], e.ID) {
			return false
		}
	}
	for _, id := range h.ProposedGroupBuys {
		if !slices.Contains(locked[0], id) {
			return false
		}
	}
	return true
}
