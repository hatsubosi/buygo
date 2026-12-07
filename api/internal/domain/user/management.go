package user

import (
	"context"
	"time"
)

// ManagementRepository Port: whether a user runs anything.
type ManagementRepository interface {
	// ManagesAnything reports whether the user is the creator or a current
	// manager of at least one group buy or event.
	ManagesAnything(ctx context.Context, userID string) (bool, error)
	// AcceptManagerInvite is A-1c: in one transaction it finds the invite by
	// the hash of its token and, when it is usable at now, makes userID a
	// manager of its group buy or event and marks it used. A caller who is
	// already the creator or a manager changes nothing. domainerr.ErrNotFound
	// if no invite has the hash; an unusable invite is
	// domainerr.ErrFailedPrecondition with reason ReasonInviteUnusable.
	AcceptManagerInvite(ctx context.Context, tokenHash []byte, userID string, now time.Time) (*ManagerInviteTarget, error)
	// ListFavoriteManagers returns ownerID's favourite managers ordered by
	// display name, then user ID.
	ListFavoriteManagers(ctx context.Context, ownerID string) ([]*User, error)
	// AddFavoriteManager is the repository half of A-1d AddFavoriteManager: in
	// one transaction it locks the owner's users row, checks that userID
	// currently manages a group buy (or, from stage 5, an event) that ownerID
	// created (domainerr.ErrNotFound if not), that the list has room
	// (domainerr.ErrFailedPrecondition when it holds 50 others) and inserts.
	// Someone already on the list is no error.
	AddFavoriteManager(ctx context.Context, ownerID, userID string, now time.Time) error
	// RemoveFavoriteManager takes userID off ownerID's list; not being on it is
	// no error. It never changes who manages what.
	RemoveFavoriteManager(ctx context.Context, ownerID, userID string) error
}

// MaxFavoriteManagers is the size of one favourite-manager list (FM-01).
const MaxFavoriteManagers = 50

// ManagerInviteTarget is where an accepted invite made the caller a manager.
// Exactly one field is set; event invites arrive with stage 5.
type ManagerInviteTarget struct {
	GroupBuyID string
	EventID    string
}

// CanManageAnything reports whether role alone grants the management entry:
// organizers and sysadmins. Other users qualify only by creating or managing
// a group buy or event (see ManagementRepository).
func CanManageAnything(role Role) bool {
	return role == RoleOrganizer || role == RoleSysAdmin
}
