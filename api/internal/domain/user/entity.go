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
	Role        Role
	// SuspendedAt is set while the user is suspended; nil otherwise.
	SuspendedAt *time.Time
	// DefaultContactPlatform and DefaultContactHandle prefill the contact
	// fields of orders and registrations; both empty when not set.
	DefaultContactPlatform string
	DefaultContactHandle   string
	CreatedAt              time.Time
}

func (u *User) IsAdmin() bool {
	return u.Role == RoleSysAdmin
}

var (
	ErrNotFound = errors.New("user not found")
)

// Repository Port
type Repository interface {
	GetByID(ctx context.Context, id string) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	Create(ctx context.Context, user *User) error
	Update(ctx context.Context, user *User) error
	List(ctx context.Context, limit, offset int) ([]*User, error)
	// Suspend marks the user suspended at the given time.
	Suspend(ctx context.Context, id string, at time.Time) error
	// Unsuspend clears the suspension.
	Unsuspend(ctx context.Context, id string) error
}
