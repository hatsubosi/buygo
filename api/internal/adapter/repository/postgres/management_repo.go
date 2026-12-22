package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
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

// AcceptManagerInvite is A-1c. It locks in the order of algorithms.md: the
// group buy or event row FOR SHARE, the acceptor's users row, then the
// invite row. A delete of the group buy or event, a demotion (which holds
// the users rows when it revokes) and a deletion of the acceptor therefore
// wait for the accept or make it wait, and never each hold what the other
// needs.
func (r *ManagementRepository) AcceptManagerInvite(ctx context.Context, tokenHash []byte, userID string, now time.Time) (*user.ManagerInviteTarget, error) {
	var target *user.ManagerInviteTarget
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var peek []struct {
			GroupBuyID *string
			EventID    *string
		}
		if err := tx.Raw(`SELECT group_buy_id, event_id FROM manager_invites WHERE token_hash = ?`, tokenHash).Scan(&peek).Error; err != nil {
			return err
		}
		if len(peek) == 0 {
			return domainerr.ErrNotFound
		}
		k, ownerID := groupBuyKind, ""
		switch {
		case peek[0].GroupBuyID != nil:
			ownerID = *peek[0].GroupBuyID
			target = &user.ManagerInviteTarget{GroupBuyID: ownerID}
		case peek[0].EventID != nil:
			k, ownerID = eventKind, *peek[0].EventID
			target = &user.ManagerInviteTarget{EventID: ownerID}
		default:
			return domainerr.ErrNotFound
		}
		var locked []string
		if err := tx.Raw(`SELECT id FROM `+k.table+` WHERE id = ? FOR SHARE`, ownerID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		if err := lockLiveUser(tx, userID); err != nil {
			return err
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
		var already bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM `+k.table+` WHERE id = @id AND creator_id = @u)
			OR EXISTS (SELECT 1 FROM `+k.managersTable+` WHERE `+k.inviteColumn+` = @id AND user_id = @u)`,
			map[string]any{"id": ownerID, "u": userID}).Scan(&already).Error; err != nil {
			return err
		}
		if already {
			return nil
		}
		if err := tx.Exec(`INSERT INTO `+k.managersTable+` (`+k.inviteColumn+`, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, ownerID, userID).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE manager_invites SET used_at = ?, used_by = ? WHERE id = ?`, now, userID, inv.ID).Error
	})
	if err != nil {
		return nil, txError(err)
	}
	return target, nil
}

// GetManagerInvite reads what a usable invite is for, without locking or
// changing anything. Every reason it is not usable is domainerr.ErrNotFound.
func (r *ManagementRepository) GetManagerInvite(ctx context.Context, tokenHash []byte, now time.Time) (*user.ManagerInviteInfo, error) {
	var rows []struct {
		GroupBuyID *string
		Title      string
		CreatedBy  string
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT i.group_buy_id, COALESCE(g.title, e.title, '') AS title, i.created_by
FROM manager_invites i
LEFT JOIN group_buys g ON g.id = i.group_buy_id
LEFT JOIN events e ON e.id = i.event_id
WHERE i.token_hash = @hash AND i.revoked_at IS NULL AND i.used_at IS NULL AND i.expires_at > @now`,
		map[string]any{"hash": tokenHash, "now": now}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, domainerr.ErrNotFound
	}
	var inviter model.User
	if err := r.db.WithContext(ctx).Where("id = ?", rows[0].CreatedBy).Take(&inviter).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainerr.ErrNotFound
		}
		return nil, err
	}
	info := &user.ManagerInviteInfo{Kind: user.ManagerInviteKindEvent, Title: rows[0].Title, Inviter: inviter.ToDomain()}
	if rows[0].GroupBuyID != nil {
		info.Kind = user.ManagerInviteKindGroupBuy
	}
	return info, nil
}

// managesSomethingOf reports whether userID currently manages a group buy
// or an event whose creator_id is ownerID. Only creator_id counts: a
// sysadmin is not the creator of everyone's group buys here (FM-01).
func managesSomethingOf(tx *gorm.DB, ownerID, userID string) (bool, error) {
	var found bool
	err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM group_buy_managers m JOIN group_buys g ON g.id = m.group_buy_id
		WHERE g.creator_id = @owner AND m.user_id = @user)
	OR EXISTS (
		SELECT 1 FROM event_managers m JOIN events e ON e.id = m.event_id
		WHERE e.creator_id = @owner AND m.user_id = @user)`,
		map[string]any{"owner": ownerID, "user": userID}).Scan(&found).Error
	return found, err
}

// ListFavoriteManagers lists one page of ownerID's favourite managers by
// display name, then user ID, with the total (PG-01).
func (r *ManagementRepository) ListFavoriteManagers(ctx context.Context, ownerID string, limit, offset int) ([]*user.User, int, error) {
	var models []*model.User
	var total int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT count(*) FROM favorite_managers WHERE owner_id = ?`, ownerID).Scan(&total).Error; err != nil {
			return err
		}
		return tx.Raw(`SELECT u.* FROM favorite_managers f JOIN users u ON u.id = f.user_id
			WHERE f.owner_id = ? ORDER BY u.display_name, u.id LIMIT ? OFFSET ?`, ownerID, limit, offset).Scan(&models).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	out := make([]*user.User, 0, len(models))
	for _, m := range models {
		out = append(out, m.ToDomain())
	}
	return out, int(total), nil
}

// AddFavoriteManager is A-1d. The owner's users row is locked first so two
// requests of the same owner queue and the cap of 50 holds. NO KEY, so that
// two owners adding each other do not wait on each other.
func (r *ManagementRepository) AddFavoriteManager(ctx context.Context, ownerID, userID string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM users WHERE id = ? AND deleted_at IS NULL FOR NO KEY UPDATE`, ownerID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		if err := lockLiveUser(tx, userID); err != nil {
			return err
		}
		manages, err := managesSomethingOf(tx, ownerID, userID)
		if err != nil {
			return err
		}
		if !manages {
			return domainerr.ErrNotFound
		}
		var st struct {
			N      int
			Listed bool
		}
		if err := tx.Raw(`SELECT count(*) AS n, COALESCE(bool_or(user_id = @user), false) AS listed
			FROM favorite_managers WHERE owner_id = @owner`,
			map[string]any{"owner": ownerID, "user": userID}).Scan(&st).Error; err != nil {
			return err
		}
		if st.Listed {
			return nil
		}
		if st.N >= user.MaxFavoriteManagers {
			return fmt.Errorf("%w: 常用管理員最多 %d 位", domainerr.ErrFailedPrecondition, user.MaxFavoriteManagers)
		}
		err = tx.Exec(`INSERT INTO favorite_managers (owner_id, user_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
			ownerID, userID, now).Error
		if isForeignKeyViolation(err) {
			return domainerr.ErrNotFound
		}
		return err
	})
}

// RemoveFavoriteManager deletes one row of ownerID's list, if there is one.
func (r *ManagementRepository) RemoveFavoriteManager(ctx context.Context, ownerID, userID string) error {
	return r.db.WithContext(ctx).Exec(`DELETE FROM favorite_managers WHERE owner_id = ? AND user_id = ?`, ownerID, userID).Error
}

// ListFavoriteVips lists one page of ownerID's favourite VIPs by display
// name, then user ID, with the total (PG-01).
func (r *ManagementRepository) ListFavoriteVips(ctx context.Context, ownerID string, limit, offset int) ([]*user.User, int, error) {
	var models []*model.User
	var total int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT count(*) FROM favorite_vips WHERE owner_id = ?`, ownerID).Scan(&total).Error; err != nil {
			return err
		}
		return tx.Raw(`SELECT u.* FROM favorite_vips f JOIN users u ON u.id = f.user_id
			WHERE f.owner_id = ? ORDER BY u.display_name, u.id LIMIT ? OFFSET ?`, ownerID, limit, offset).Scan(&models).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	out := make([]*user.User, 0, len(models))
	for _, m := range models {
		out = append(out, m.ToDomain())
	}
	return out, int(total), nil
}

// AddFavoriteVip is VP-10. As AddFavoriteManager, the owner's users row is
// locked first so two requests of the same owner queue and the cap holds.
func (r *ManagementRepository) AddFavoriteVip(ctx context.Context, ownerID, userID string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM users WHERE id = ? AND deleted_at IS NULL FOR NO KEY UPDATE`, ownerID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		if err := lockLiveUser(tx, userID); err != nil {
			return err
		}
		var st struct {
			N      int
			Listed bool
		}
		if err := tx.Raw(`SELECT count(*) AS n, COALESCE(bool_or(user_id = @user), false) AS listed
			FROM favorite_vips WHERE owner_id = @owner`,
			map[string]any{"owner": ownerID, "user": userID}).Scan(&st).Error; err != nil {
			return err
		}
		if st.Listed {
			return nil
		}
		if st.N >= user.MaxFavoriteVips {
			return fmt.Errorf("%w: 常用 VIP 最多 %d 位", domainerr.ErrFailedPrecondition, user.MaxFavoriteVips)
		}
		err := tx.Exec(`INSERT INTO favorite_vips (owner_id, user_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
			ownerID, userID, now).Error
		if isForeignKeyViolation(err) {
			return domainerr.ErrNotFound
		}
		return err
	})
}

// RemoveFavoriteVip deletes one row of ownerID's list, if there is one.
func (r *ManagementRepository) RemoveFavoriteVip(ctx context.Context, ownerID, userID string) error {
	return r.db.WithContext(ctx).Exec(`DELETE FROM favorite_vips WHERE owner_id = ? AND user_id = ?`, ownerID, userID).Error
}
