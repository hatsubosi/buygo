package fixtures_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func TestUser_IsStoredAndAuthenticates(t *testing.T) {
	db := pgtest.New(t)

	u := fixtures.User(t, db, "creator-1", user.UserRoleCreator)

	got, err := postgres.NewUserRepository(db).GetByID(t.Context(), "creator-1")
	require.NoError(t, err)
	assert.Equal(t, user.UserRoleCreator, got.Role)

	id, role, ok := auth.FromContext(fixtures.AuthContext(u))
	require.True(t, ok)
	assert.Equal(t, "creator-1", id)
	assert.Equal(t, int(user.UserRoleCreator), role)
}
