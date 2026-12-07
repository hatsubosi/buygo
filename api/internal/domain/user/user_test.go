package user

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRole_Valid(t *testing.T) {
	for _, r := range []Role{RoleUser, RoleOrganizer, RoleSysAdmin} {
		assert.True(t, r.Valid(), r)
	}
	for _, r := range []Role{"", "creator", "admin", "USER"} {
		assert.False(t, r.Valid(), r)
	}
}

func TestUser_IsAdmin(t *testing.T) {
	assert.True(t, (&User{Role: RoleSysAdmin}).IsAdmin())
	assert.False(t, (&User{Role: RoleOrganizer}).IsAdmin())
	assert.False(t, (&User{Role: RoleUser}).IsAdmin())
}
