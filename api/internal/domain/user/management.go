package user

import "context"

// ManagementRepository Port: whether a user runs anything.
type ManagementRepository interface {
	// ManagesAnything reports whether the user is the creator or a current
	// manager of at least one group buy or event.
	ManagesAnything(ctx context.Context, userID string) (bool, error)
}

// CanManageAnything reports whether role alone grants the management entry:
// organizers and sysadmins. Other users qualify only by creating or managing
// a group buy or event (see ManagementRepository).
func CanManageAnything(role Role) bool {
	return role == RoleOrganizer || role == RoleSysAdmin
}
