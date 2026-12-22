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
	// GetManagerInvite is the read-only half of AcceptManagerInvite: what the
	// invite with this token hash is for. It changes nothing.
	// domainerr.ErrNotFound for an unknown, used, revoked or expired invite,
	// the same error for every case, so the answer never tells which.
	GetManagerInvite(ctx context.Context, tokenHash []byte, now time.Time) (*ManagerInviteInfo, error)
	// ListFavoriteManagers returns one page of ownerID's favourite managers
	// ordered by display name, then user ID, and the total (PG-01).
	ListFavoriteManagers(ctx context.Context, ownerID string, limit, offset int) ([]*User, int, error)
	// AddFavoriteManager is the repository half of A-1d AddFavoriteManager: in
	// one transaction it locks the owner's users row, checks that userID
	// currently manages a group buy or an event that ownerID
	// created (domainerr.ErrNotFound if not), that the list has room
	// (domainerr.ErrFailedPrecondition when it holds 50 others) and inserts.
	// Someone already on the list is no error.
	AddFavoriteManager(ctx context.Context, ownerID, userID string, now time.Time) error
	// RemoveFavoriteManager takes userID off ownerID's list; not being on it is
	// no error. It never changes who manages what.
	RemoveFavoriteManager(ctx context.Context, ownerID, userID string) error
	// ListFavoriteVips returns one page of ownerID's favourite VIPs ordered
	// by display name, then user ID, and the total (PG-01).
	ListFavoriteVips(ctx context.Context, ownerID string, limit, offset int) ([]*User, int, error)
	// AddFavoriteVip is VP-10: in one transaction it locks the owner's users
	// row, checks that userID is a live user (domainerr.ErrNotFound) and that
	// the list has room (domainerr.ErrFailedPrecondition when it holds 50
	// others) and inserts. Someone already on the list is no error.
	AddFavoriteVip(ctx context.Context, ownerID, userID string, now time.Time) error
	// RemoveFavoriteVip takes userID off ownerID's list; not being on it is
	// no error.
	RemoveFavoriteVip(ctx context.Context, ownerID, userID string) error
}

// MaxFavoriteVips is the size of one favourite-VIP list (VP-10).
const MaxFavoriteVips = 50

// MaxFavoriteManagers is the size of one favourite-manager list (FM-01).
const MaxFavoriteManagers = 50

// ManagerInviteTarget is where an accepted invite made the caller a manager.
// Exactly one field is set.
type ManagerInviteTarget struct {
	GroupBuyID string
	EventID    string
}

// ManagerInviteKind says what an invite is for.
type ManagerInviteKind int

const (
	ManagerInviteKindGroupBuy ManagerInviteKind = 1
	ManagerInviteKindEvent    ManagerInviteKind = 2
)

// ManagerInviteInfo is what an invitee sees before accepting: what the invite
// is for and who sent it. It carries no IDs of the group buy or event.
type ManagerInviteInfo struct {
	Kind    ManagerInviteKind
	Title   string
	Inviter *User
}

// CanManageAnything reports whether role alone grants the management entry:
// organizers and sysadmins. Other users qualify only by creating or managing
// a group buy or event (see ManagementRepository).
func CanManageAnything(role Role) bool {
	return role == RoleOrganizer || role == RoleSysAdmin
}

// ManagerInvite is an invite link to become a manager of a group buy or an
// event (A-1c); only its state, never the secret.
type ManagerInvite struct {
	ID        string
	ExpiresAt time.Time
	Revoked   bool
	CreatedAt time.Time
	UsedAt    *time.Time
	UsedBy    *User
}
