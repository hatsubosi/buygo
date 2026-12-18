package user

import (
	"context"
	"time"
)

// AdminUser is a user as a sysadmin sees one: the account, its login
// methods, and how much it creates and manages.
type AdminUser struct {
	User      *User
	Providers []Provider
	// GroupBuysCreated and EventsCreated count what the user created.
	GroupBuysCreated int
	EventsCreated    int
	// ManagedCount counts the group buys and events where the user is a
	// manager but not the creator.
	ManagedCount int
}

// ListFilter selects and pages the users a sysadmin lists. Limit must be
// positive; the service applies the default and the cap.
type ListFilter struct {
	// Query matches display name or email as a case-insensitive substring;
	// empty matches everyone. It is plain text: %, _ and \ match themselves.
	Query string
	// Role keeps one role; empty keeps all.
	Role          Role
	SuspendedOnly bool
	Limit, Offset int
}

// AdminRepository Port: user management for sysadmins.
type AdminRepository interface {
	// ListUsers returns one page ordered by created_at, then id (oldest
	// first), and how many users match the filter ignoring Limit and Offset.
	ListUsers(ctx context.Context, f ListFilter) ([]*AdminUser, int, error)
	// SetRole changes targetID's role on behalf of actorID. In one
	// transaction, with both rows locked, it checks that actorID is still an
	// active sysadmin (domainerr.ErrPermissionDenied if not) and is not
	// targetID (domainerr.ErrSelfChange), then writes the role;
	// domainerr.ErrNotFound if targetID does not exist. When a sysadmin
	// stops being one, their unused, unrevoked invites are revoked at now in
	// the same transaction, except for a group buy or event they create or
	// manage (GB-24).
	SetRole(ctx context.Context, actorID, targetID string, role Role, now time.Time) (*AdminUser, error)
	// SetSuspended suspends targetID (suspendedAt non-nil, deleting all their
	// sessions in the same transaction) or restores them (nil). It makes the
	// same checks as SetRole.
	SetSuspended(ctx context.Context, actorID, targetID string, suspendedAt *time.Time) (*AdminUser, error)
}
