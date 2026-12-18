package postgres

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// UserAdminRepository serves the sysadmin's user management.
type UserAdminRepository struct {
	db *gorm.DB
}

func NewUserAdminRepository(db *gorm.DB) *UserAdminRepository {
	return &UserAdminRepository{db: db}
}

var _ user.AdminRepository = (*UserAdminRepository)(nil)

// adminRow is one users row with its counts.
type adminRow struct {
	model.User       `gorm:"embedded"`
	GroupBuysCreated int
	EventsCreated    int
	ManagedCount     int
}

// adminSelect reads users with their counts in one statement, so a page costs
// a fixed number of queries however many rows it has.
const adminSelect = `
SELECT u.*,
  (SELECT count(*) FROM group_buys g WHERE g.creator_id = u.id) AS group_buys_created,
  (SELECT count(*) FROM events e WHERE e.creator_id = u.id) AS events_created,
  (SELECT count(*) FROM group_buy_managers pm JOIN group_buys g ON g.id = pm.group_buy_id
     WHERE pm.user_id = u.id AND g.creator_id IS DISTINCT FROM u.id)
  + (SELECT count(*) FROM event_managers em JOIN events e ON e.id = em.event_id
     WHERE em.user_id = u.id AND e.creator_id IS DISTINCT FROM u.id) AS managed_count
FROM users u`

// escapeLike makes s match itself inside a LIKE pattern that uses ESCAPE '\'.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (r *UserAdminRepository) ListUsers(ctx context.Context, f user.ListFilter) ([]*user.AdminUser, int, error) {
	where := []string{"u.deleted_at IS NULL"}
	args := map[string]any{}
	if f.Query != "" {
		where = append(where, `(u.display_name ILIKE @pattern ESCAPE '\' OR u.email ILIKE @pattern ESCAPE '\')`)
		args["pattern"] = "%" + escapeLike(f.Query) + "%"
	}
	if f.Role != "" {
		where = append(where, "u.role = @role")
		args["role"] = string(f.Role)
	}
	if f.SuspendedOnly {
		where = append(where, "u.suspended_at IS NOT NULL")
	}
	cond := strings.Join(where, " AND ")

	var total int64
	count := r.db.WithContext(ctx)
	if len(args) == 0 {
		count = count.Raw("SELECT count(*) FROM users u WHERE " + cond) // a bare map would count as one argument
	} else {
		count = count.Raw("SELECT count(*) FROM users u WHERE "+cond, args)
	}
	if err := count.Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	args["limit"], args["offset"] = f.Limit, f.Offset
	var rows []adminRow
	err := r.db.WithContext(ctx).
		Raw(adminSelect+" WHERE "+cond+" ORDER BY u.created_at, u.id LIMIT @limit OFFSET @offset", args).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	users, err := withProviders(r.db.WithContext(ctx), rows)
	return users, int(total), err
}

// withProviders converts rows and attaches their login methods, oldest first,
// with one query for the whole page.
func withProviders(db *gorm.DB, rows []adminRow) ([]*user.AdminUser, error) {
	out := make([]*user.AdminUser, 0, len(rows))
	byID := make(map[string]*user.AdminUser, len(rows))
	ids := make([]string, 0, len(rows))
	for i := range rows {
		a := &user.AdminUser{
			User:             rows[i].User.ToDomain(),
			GroupBuysCreated: rows[i].GroupBuysCreated,
			EventsCreated:    rows[i].EventsCreated,
			ManagedCount:     rows[i].ManagedCount,
		}
		out = append(out, a)
		byID[a.User.ID] = a
		ids = append(ids, a.User.ID)
	}
	if len(ids) == 0 {
		return out, nil
	}
	var idents []model.UserIdentity
	if err := db.Where("user_id IN ?", ids).Order("created_at, provider").Find(&idents).Error; err != nil {
		return nil, err
	}
	for i := range idents {
		a := byID[idents[i].UserID]
		a.Providers = append(a.Providers, user.Provider(idents[i].Provider))
	}
	return out, nil
}

// adminUser loads one user in the same shape as ListUsers.
func adminUser(db *gorm.DB, id string) (*user.AdminUser, error) {
	var rows []adminRow
	if err := db.Raw(adminSelect+" WHERE u.id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, domainerr.ErrNotFound
	}
	users, err := withProviders(db, rows)
	if err != nil {
		return nil, err
	}
	return users[0], nil
}

// revokeDemotedInvites is GB-24 for a system administrator who stops being
// one: the invites they made for a group buy or event they neither create
// nor manage (GB-09 let them make those as a sysadmin).
const revokeDemotedInvites = `UPDATE manager_invites mi SET revoked_at = @now
	WHERE mi.created_by = @id AND mi.used_at IS NULL AND mi.revoked_at IS NULL
	AND NOT EXISTS (SELECT 1 FROM group_buys g WHERE g.id = mi.group_buy_id AND g.creator_id = @id)
	AND NOT EXISTS (SELECT 1 FROM group_buy_managers m WHERE m.group_buy_id = mi.group_buy_id AND m.user_id = @id)
	AND NOT EXISTS (SELECT 1 FROM events ev WHERE ev.id = mi.event_id AND ev.creator_id = @id)
	AND NOT EXISTS (SELECT 1 FROM event_managers m WHERE m.event_id = mi.event_id AND m.user_id = @id)`

// SetRole also revokes the invites of a demoted sysadmin (GB-24), in the
// same transaction. change has locked both users rows; the invite rows are
// then taken by the UPDATE, users before manager_invites as in
// AcceptManagerInvite and DeleteMe, so an accept ends before the revoke (and
// the invite is then used, untouched) or after it (and is refused).
func (r *UserAdminRepository) SetRole(ctx context.Context, actorID, targetID string, role user.Role, now time.Time) (*user.AdminUser, error) {
	return r.change(ctx, actorID, targetID, func(tx *gorm.DB) error {
		var before string
		if err := tx.Raw(`SELECT role FROM users WHERE id = ?`, targetID).Scan(&before).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", targetID).Update("role", string(role)).Error; err != nil {
			return err
		}
		if before != string(user.RoleSysAdmin) || role == user.RoleSysAdmin {
			return nil
		}
		return tx.Exec(revokeDemotedInvites, map[string]any{"id": targetID, "now": now}).Error
	})
}

func (r *UserAdminRepository) SetSuspended(ctx context.Context, actorID, targetID string, suspendedAt *time.Time) (*user.AdminUser, error) {
	return r.change(ctx, actorID, targetID, func(tx *gorm.DB) error {
		if suspendedAt == nil {
			return tx.Model(&model.User{}).Where("id = ?", targetID).Update("suspended_at", nil).Error
		}
		// An already suspended user keeps the time of the first suspension.
		err := tx.Model(&model.User{}).Where("id = ? AND suspended_at IS NULL", targetID).
			Update("suspended_at", *suspendedAt).Error
		if err != nil {
			return err
		}
		return tx.Where("user_id = ?", targetID).Delete(&model.Session{}).Error
	})
}

// change runs apply on the target in a transaction, after locking the actor's
// and the target's rows in id order (so two admins acting on each other lock
// in the same order and cannot deadlock). The actor is checked under the lock:
// if a concurrent change just demoted or suspended them, the check sees it,
// so two sysadmins cannot remove each other and leave none.
func (r *UserAdminRepository) change(ctx context.Context, actorID, targetID string, apply func(tx *gorm.DB) error) (*user.AdminUser, error) {
	if actorID == targetID {
		return nil, domainerr.ErrSelfChange
	}
	var result *user.AdminUser
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []model.User
		if err := tx.Raw(`SELECT * FROM users WHERE id IN ? AND deleted_at IS NULL ORDER BY id FOR UPDATE`, []string{actorID, targetID}).Scan(&locked).Error; err != nil {
			return err
		}
		var actor, target *model.User
		for i := range locked {
			switch locked[i].ID {
			case actorID:
				actor = &locked[i]
			case targetID:
				target = &locked[i]
			}
		}
		if actor == nil || actor.Role != string(user.RoleSysAdmin) || actor.SuspendedAt != nil {
			return domainerr.ErrPermissionDenied
		}
		if target == nil {
			return domainerr.ErrNotFound
		}
		if err := apply(tx); err != nil {
			return err
		}
		var err error
		result, err = adminUser(tx, targetID)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return result, nil
}
