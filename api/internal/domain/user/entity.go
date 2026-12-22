package user

import (
	"context"
	"errors"
	"time"
)

// Role is what a user may do across the system.
type Role string

const (
	// RoleUser can browse, order and register.
	RoleUser Role = "user"
	// RoleOrganizer can also create and run group buys and events.
	RoleOrganizer Role = "organizer"
	// RoleSysAdmin has full access, including user management.
	RoleSysAdmin Role = "sysadmin"
)

// Valid reports whether r is one of the three roles.
func (r Role) Valid() bool {
	switch r {
	case RoleUser, RoleOrganizer, RoleSysAdmin:
		return true
	}
	return false
}

// User Entity
type User struct {
	ID          string
	DisplayName string
	AvatarURL   string
	Email       string
	// EmailConfirmedAt is when the address became one the site may mail; nil
	// while it is not (NT-02).
	EmailConfirmedAt *time.Time
	// NotifyActivity and NotifyDeadline are the two notification switches.
	NotifyActivity bool
	NotifyDeadline bool
	Role           Role
	// SuspendedAt is set while the user is suspended; nil otherwise.
	SuspendedAt *time.Time
	// DefaultContactPlatform and DefaultContactHandle prefill the contact
	// fields of orders and registrations; both empty when not set.
	DefaultContactPlatform string
	DefaultContactHandle   string
	CreatedAt              time.Time
	// DeletedAt is set once the user deleted themselves (AU-15). The row only
	// stays for the orders, registrations, group buys and events that point
	// at it; it carries no personal data, and Repository does not find it.
	DeletedAt *time.Time
}

// What a deleted user, and the contact of their orders and registrations,
// shows as (AU-15).
const (
	DeletedDisplayName     = "已刪除的使用者"
	DeletedContactPlatform = "other"
	DeletedContactHandle   = "已刪除"
)

// Deleted reports whether the user deleted themselves; false for nil.
func (u *User) Deleted() bool { return u != nil && u.DeletedAt != nil }

func (u *User) IsAdmin() bool {
	return u.Role == RoleSysAdmin
}

var (
	ErrNotFound = errors.New("user not found")
)

// Repository Port. A deleted user is ErrNotFound everywhere in it.
type Repository interface {
	GetByID(ctx context.Context, id string) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	Create(ctx context.Context, user *User) error
	// Update writes the display name and default contact only (NT-03).
	Update(ctx context.Context, user *User) error
	// SetRole writes the role. It checks nobody.
	SetRole(ctx context.Context, id string, role Role) error
	// Suspend marks the user suspended at the given time.
	Suspend(ctx context.Context, id string, at time.Time) error
	// Unsuspend clears the suspension.
	Unsuspend(ctx context.Context, id string) error
}
