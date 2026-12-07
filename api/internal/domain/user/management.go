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
}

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
