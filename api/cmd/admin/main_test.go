package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func TestRule_AU10_PromoteCommandMakesSysadmin(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	repo := postgres.NewUserRepository(db)
	u := fixtures.User(t, db, "first-admin", user.RoleUser)
	bystander := fixtures.User(t, db, "bystander", user.RoleOrganizer)

	var out bytes.Buffer
	require.NoError(t, run(ctx, db, []string{"promote", u.ID}, &out))
	got, err := repo.GetByID(ctx, u.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleSysAdmin, got.Role)
	assert.Contains(t, out.String(), u.ID, "it prints who was changed")
	assert.Contains(t, out.String(), u.DisplayName)
	assert.Contains(t, out.String(), "sysadmin")

	other, err := repo.GetByID(ctx, bystander.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleOrganizer, other.Role, "nobody else changes")

	t.Run("promoting a sysadmin again is harmless", func(t *testing.T) {
		out.Reset()
		require.NoError(t, run(ctx, db, []string{"promote", u.ID}, &out))
		assert.Contains(t, out.String(), u.ID)
	})

	t.Run("bad input fails and changes nothing", func(t *testing.T) {
		for name, args := range map[string][]string{
			"no command": {},
			"unknown":    {"demote", u.ID},
			"no id":      {"promote"},
			"extra args": {"promote", u.ID, u.ID},
			"not a uuid": {"promote", "not-a-uuid"},
			"unknown id": {"promote", fixtures.ID("nobody")},
			"blank id":   {"promote", "  "},
		} {
			out.Reset()
			assert.Error(t, run(ctx, db, args, &out), name)
			assert.Empty(t, out.String(), name)
		}
		var admins int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM users WHERE role = 'sysadmin'`).Scan(&admins).Error)
		assert.Equal(t, int64(1), admins)
	})

	t.Run("the display name is printed quoted", func(t *testing.T) {
		evil := fixtures.User(t, db, "evil", user.RoleUser)
		require.NoError(t, db.Exec(`UPDATE users SET display_name = E'x\u001b[2Jy' WHERE id = ?`, evil.ID).Error)
		out.Reset()
		require.NoError(t, run(ctx, db, []string{"promote", evil.ID}, &out))
		assert.NotContains(t, out.String(), "\x1b", "control characters never reach the terminal")
	})
}
