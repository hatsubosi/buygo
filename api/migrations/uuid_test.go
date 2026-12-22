package migrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// TestMigrations_AllIDColumnsAreUUID checks that every column named
// id or ending in _id, in every table but goose's own, is uuid.
func TestMigrations_AllIDColumnsAreUUID(t *testing.T) {
	db := pgtest.New(t)

	type column struct {
		TableName  string
		ColumnName string
		DataType   string
	}
	var cols []column
	require.NoError(t, db.Raw(`
		SELECT table_name, column_name, data_type
		FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND table_name <> 'goose_db_version'
		  AND (column_name = 'id' OR column_name LIKE '%\_id')
		ORDER BY table_name, column_name`).Scan(&cols).Error)

	require.NotEmpty(t, cols)
	for _, c := range cols {
		assert.Equal(t, "uuid", c.DataType, "%s.%s", c.TableName, c.ColumnName)
	}
}

// TestMigrations_UserTables checks the user tables exist with the
// shape from docs/schema.sql.
func TestMigrations_UserTables(t *testing.T) {
	db := pgtest.New(t)

	want := map[string][]string{
		"users": {"id", "display_name", "avatar_url", "email", "role", "suspended_at", "default_contact_platform", "default_contact_handle", "created_at", "deleted_at",
			"email_confirmed_at", "notify_activity", "notify_deadline", "unsubscribe_token"},
		"user_identities": {"id", "user_id", "provider", "subject", "created_at"},
		"sessions":        {"id", "token_hash", "user_id", "created_at", "last_seen_at", "expires_at"},
		"access_tokens":   {"id", "user_id", "name", "token_hash", "expires_at", "revoked_at", "last_used_at", "created_at"},
	}
	for table, columns := range want {
		var got []string
		require.NoError(t, db.Raw(`
			SELECT column_name FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = ?
			ORDER BY ordinal_position`, table).Scan(&got).Error)
		assert.ElementsMatch(t, columns, got, table)
	}

	// sessions.created_at and last_seen_at have no default: the program writes them.
	var defaults []string
	require.NoError(t, db.Raw(`
		SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'sessions'
		  AND column_name IN ('created_at', 'last_seen_at') AND column_default IS NOT NULL`).Scan(&defaults).Error)
	assert.Empty(t, defaults)

	// Email is not unique; roles are text.
	require.NoError(t, db.Exec(`INSERT INTO users (id, display_name, email, role) VALUES
		('00000000-0000-0000-0000-000000000001', 'A', 'same@example.test', 'organizer'),
		('00000000-0000-0000-0000-000000000002', 'B', 'same@example.test', 'sysadmin')`).Error)
	assert.Error(t, db.Exec(`INSERT INTO users (id, display_name, role) VALUES
		('00000000-0000-0000-0000-000000000003', 'C', 'creator')`).Error, "unknown role rejected")
	assert.Error(t, db.Exec(`INSERT INTO users (id, display_name) VALUES
		('00000000-0000-0000-0000-000000000004', '')`).Error, "empty display name rejected")
}
