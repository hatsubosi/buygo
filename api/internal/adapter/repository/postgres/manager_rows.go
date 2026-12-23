package postgres

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// What group buys and events share in SQL: their manager invites (one
// table, with either group_buy_id or event_id) and their managers tables.

// ownerKind names the tables of one kind of thing people run. The names are
// constants of this file, never input.
type ownerKind struct {
	table         string // group_buys, events
	inviteColumn  string // the manager_invites column: group_buy_id, event_id
	managersTable string // group_buy_managers, event_managers
}

var (
	groupBuyKind = ownerKind{table: "group_buys", inviteColumn: "group_buy_id", managersTable: "group_buy_managers"}
	eventKind    = ownerKind{table: "events", inviteColumn: "event_id", managersTable: "event_managers"}
)

// listInvites lists the invites A-1b returns: not revoked, and still usable
// or used, newest first.
func listInvites(db *gorm.DB, k ownerKind, ownerID string, now time.Time) ([]*user.ManagerInvite, error) {
	var rows []struct {
		ID        string
		ExpiresAt time.Time
		CreatedAt time.Time
		UsedAt    *time.Time
		UsedBy    *string
	}
	if err := db.Raw(`
		SELECT id, expires_at, created_at, used_at, used_by FROM manager_invites
		WHERE `+k.inviteColumn+` = ? AND revoked_at IS NULL AND (expires_at > ? OR used_at IS NOT NULL)
		ORDER BY created_at DESC, id`, ownerID, now).Scan(&rows).Error; err != nil {
		return nil, err
	}
	// The members who used invites come in one read, not one per row.
	var usedBy []string
	for _, row := range rows {
		if row.UsedBy != nil {
			usedBy = append(usedBy, *row.UsedBy)
		}
	}
	members := map[string]*user.User{}
	if len(usedBy) > 0 {
		var us []model.User
		if err := db.Where("id IN ?", usedBy).Find(&us).Error; err != nil {
			return nil, err
		}
		for i := range us {
			members[us[i].ID] = us[i].ToDomain()
		}
	}
	res := make([]*user.ManagerInvite, 0, len(rows))
	for _, row := range rows {
		inv := &user.ManagerInvite{ID: row.ID, ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt, UsedAt: row.UsedAt}
		if row.UsedBy != nil {
			u, ok := members[*row.UsedBy]
			if !ok {
				return nil, gorm.ErrRecordNotFound // as the per-row read failed before
			}
			inv.UsedBy = u
		}
		res = append(res, inv)
	}
	return res, nil
}

// insertInvite stores an invite for the owner; its row is locked by the caller.
//
// The creator's users row is locked first (A-13c), so an invite cannot appear
// after DeleteMe has revoked the person's invites; a deleted person gets
// ErrNotFound.
func insertInvite(tx *gorm.DB, k ownerKind, id, ownerID string, tokenHash []byte, createdBy string, expiresAt, createdAt time.Time) error {
	if err := lockLiveUser(tx, createdBy); err != nil {
		return err
	}
	// Only a creator or a sysadmin makes invites (GB-09). The caller read
	// that from the request; read it again under the user row's lock, so a
	// demotion that committed meanwhile (whose revoke has already run) is not
	// followed by a new invite.
	var allowed bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM users WHERE id = @u AND role = 'sysadmin')
		OR EXISTS (SELECT 1 FROM `+k.table+` WHERE id = @o AND creator_id = @u)`,
		map[string]any{"u": createdBy, "o": ownerID}).Scan(&allowed).Error; err != nil {
		return err
	}
	if !allowed {
		return domainerr.ErrPermissionDenied
	}
	return tx.Exec(`INSERT INTO manager_invites (id, token_hash, `+k.inviteColumn+`, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, id, tokenHash, ownerID, createdBy, expiresAt, createdAt).Error
}

// revokeInvite sets revoked_at on an invite of this kind (one of the other
// kind is ErrNotFound). The owner row is locked FOR SHARE before the invite
// row, the order AcceptManagerInvite and the deletes use; check gets the
// owner's ID with both locked. Revoking twice succeeds; a used invite
// cannot be revoked.
func revokeInvite(tx *gorm.DB, k ownerKind, inviteID string, now time.Time, check func(ownerID string) error) error {
	var owners []string
	if err := tx.Raw(`SELECT `+k.inviteColumn+` FROM manager_invites WHERE id = ? AND `+k.inviteColumn+` IS NOT NULL`, inviteID).Scan(&owners).Error; err != nil {
		return err
	}
	if len(owners) == 0 {
		return domainerr.ErrNotFound
	}
	var locked []string
	if err := tx.Raw(`SELECT id FROM `+k.table+` WHERE id = ? FOR SHARE`, owners[0]).Scan(&locked).Error; err != nil {
		return err
	}
	if len(locked) == 0 {
		return domainerr.ErrNotFound
	}
	var rows []struct {
		RevokedAt *time.Time
		UsedAt    *time.Time
	}
	if err := tx.Raw(`SELECT revoked_at, used_at FROM manager_invites WHERE id = ? FOR UPDATE`, inviteID).Scan(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return domainerr.ErrNotFound
	}
	if err := check(owners[0]); err != nil {
		return err
	}
	if rows[0].RevokedAt != nil {
		return nil
	}
	if rows[0].UsedAt != nil {
		return fmt.Errorf("%w: 這個連結已經有人用了，要讓他退出請改為移除管理員", domainerr.ErrFailedPrecondition)
	}
	return tx.Exec(`UPDATE manager_invites SET revoked_at = ? WHERE id = ?`, now, inviteID).Error
}

// deleteManager removes one manager; ErrNotFound when userID is not one.
// Their unused invites for this owner are revoked in the same transaction
// (GB-24): the owner row is locked by the caller.
func deleteManager(tx *gorm.DB, k ownerKind, ownerID, userID string, now time.Time) error {
	res := tx.Exec(`DELETE FROM `+k.managersTable+` WHERE `+k.inviteColumn+` = ? AND user_id = ?`, ownerID, userID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return tx.Exec(`UPDATE manager_invites SET revoked_at = ?
		WHERE `+k.inviteColumn+` = ? AND created_by = ? AND used_at IS NULL AND revoked_at IS NULL`, now, ownerID, userID).Error
}

// insertFavoritesAsManagers is the write of A-1d's AddManagersFromFavorites,
// with the owner row locked: every ID must be on listOwnerID's favourite
// list (read FOR SHARE, so a concurrent removal waits), else ErrNotFound
// and nobody is added; the creator is skipped; existing managers stay. It
// returns who was really added.
func insertFavoritesAsManagers(tx *gorm.DB, k ownerKind, ownerID, creatorID, listOwnerID string, userIDs []string) ([]string, error) {
	// Before the favourite rows: a deletion takes the user's row first too, so
	// the two cannot wait on each other.
	for _, id := range userIDs {
		if err := lockLiveUser(tx, id); err != nil {
			return nil, err
		}
	}
	var listed []string
	if err := tx.Raw(`SELECT user_id FROM favorite_managers WHERE owner_id = ? AND user_id IN ? FOR SHARE`, listOwnerID, userIDs).Scan(&listed).Error; err != nil {
		return nil, err
	}
	if len(listed) != len(userIDs) {
		return nil, domainerr.ErrNotFound
	}
	var added []string
	for _, id := range userIDs {
		if id == creatorID {
			continue
		}
		res := tx.Exec(`INSERT INTO `+k.managersTable+` (`+k.inviteColumn+`, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, ownerID, id)
		if isForeignKeyViolation(res.Error) {
			return nil, domainerr.ErrNotFound
		}
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 1 {
			added = append(added, id)
		}
	}
	return added, nil
}

// noticesFor keeps the rows addressed to one of userIDs.
func noticesFor(rows []notify.Pending, userIDs []string) []notify.Pending {
	return slices.DeleteFunc(slices.Clone(rows), func(p notify.Pending) bool { return !slices.Contains(userIDs, p.UserID) })
}

// transferCreator makes newCreatorID the creator (ErrNotFound if no such
// user), the old creator a manager unless deleted, and newCreatorID no longer a manager.
func transferCreator(tx *gorm.DB, k ownerKind, ownerID, oldCreatorID, newCreatorID string, now time.Time) error {
	if err := lockLiveUser(tx, newCreatorID); err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE `+k.table+` SET creator_id = ?, updated_at = ? WHERE id = ?`, newCreatorID, now, ownerID).Error; err != nil {
		return err
	}
	switch err := lockLiveUser(tx, oldCreatorID); {
	case errors.Is(err, domainerr.ErrNotFound): // deleted themselves (AU-18)
	case err != nil:
		return err
	default:
		if err := tx.Exec(`INSERT INTO `+k.managersTable+` (`+k.inviteColumn+`, user_id) VALUES (?, ?)
			ON CONFLICT DO NOTHING`, ownerID, oldCreatorID).Error; err != nil {
			return err
		}
	}
	return tx.Exec(`DELETE FROM `+k.managersTable+` WHERE `+k.inviteColumn+` = ? AND user_id = ?`, ownerID, newCreatorID).Error
}
