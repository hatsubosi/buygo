package migrations_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestRule_NT02_MigrationConfirmsOnlyProviderVerifiedAddresses checks 00020:
// only an address that came with the Discord or Google identity the user was
// created with counts as confirmed; the rows stay, the new CHECKs hold, and
// the down step can be run again.
func TestRule_NT02_MigrationConfirmsOnlyProviderVerifiedAddresses(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it
	_, err = p.DownTo(ctx, 19)
	require.NoError(t, err)

	created := time.Date(2026, 1, 1, 8, 0, 0, 123456000, time.UTC)
	later := created.Add(time.Hour)
	type identity struct {
		provider string
		at       time.Time
	}
	cases := []struct {
		name       string
		email      any
		identities []identity
		confirmed  bool
	}{
		{"discord", "a@example.com", []identity{{"discord", created}}, true},
		{"google", "b@example.com", []identity{{"google", created}}, true},
		{"line", "c@example.com", []identity{{"line", created}}, false},
		{"line-then-google", "d@example.com", []identity{{"line", created}, {"google", later}}, false},
		{"line-then-google-at-once", "g@example.com", []identity{{"line", created}, {"google", created.Add(30 * time.Second)}}, false},
		{"line-unlinked", "e@example.com", []identity{{"google", later}}, false},
		{"no-email", nil, []identity{{"discord", created}}, false},
	}
	for _, c := range cases {
		id := testid.ID("nt02-" + c.name)
		mustExec(t, db, `INSERT INTO users (id, display_name, email, created_at) VALUES (?, ?, ?, ?)`, id, c.name, c.email, created)
		for _, i := range c.identities {
			mustExec(t, db, `INSERT INTO user_identities (id, user_id, provider, subject, created_at) VALUES (?, ?, ?, ?, ?)`,
				testid.ID(c.name+i.provider), id, i.provider, c.name+i.provider, i.at)
		}
	}
	gone := testid.ID("nt02-gone")
	mustExec(t, db, `INSERT INTO users (id, display_name, deleted_at) VALUES (?, 'gone', now())`, gone)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	for _, c := range cases {
		var at sql.NullTime
		require.NoError(t, db.Raw(`SELECT email_confirmed_at FROM users WHERE id = ?`, testid.ID("nt02-"+c.name)).Scan(&at).Error)
		if c.confirmed {
			assert.True(t, at.Valid && at.Time.Equal(created), "%s: %v", c.name, at)
		} else {
			assert.False(t, at.Valid, c.name)
		}
	}
	assert.EqualValues(t, len(cases), count(t, db, `SELECT count(*) FROM users WHERE notify_activity AND NOT notify_deadline`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM users WHERE NOT notify_activity AND NOT notify_deadline`), "the deleted user")

	for _, sql := range []string{
		`UPDATE users SET notify_activity = true WHERE deleted_at IS NOT NULL`,
		`UPDATE users SET notify_deadline = true WHERE deleted_at IS NOT NULL`,
		`UPDATE users SET email_confirmed_at = now() WHERE deleted_at IS NOT NULL`,
		`UPDATE users SET unsubscribe_token = 'x' WHERE deleted_at IS NOT NULL`,
		`UPDATE users SET unsubscribe_token = 'same' WHERE deleted_at IS NULL`,
	} {
		assert.Error(t, db.Exec(sql).Error, sql)
	}

	_, err = p.DownTo(ctx, 19)
	require.NoError(t, err)
	assert.EqualValues(t, len(cases)+1, count(t, db, `SELECT count(*) FROM users`))
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name IN ('notifications', 'mail_sends', 'email_changes')`))
	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}

// TestRule_NT10_MigrationAddsTheRequester checks 00021: the letters counted
// before it stay, only a confirmation may name a requester, and the down step
// keeps the rows.
func TestRule_NT10_MigrationAddsTheRequester(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) })
	_, err = p.DownTo(ctx, 20)
	require.NoError(t, err)
	mustExec(t, db, `INSERT INTO mail_sends (id, sent_at, class, address_hash) VALUES (gen_random_uuid(), now(), 'activity', 'a')`)

	_, err = p.UpTo(ctx, 21)
	require.NoError(t, err)
	mustExec(t, db, `INSERT INTO mail_sends (id, sent_at, class, address_hash, requester_hash)
		VALUES (gen_random_uuid(), now(), 'confirm', 'a', 'r')`)
	assert.Error(t, db.Exec(`UPDATE mail_sends SET requester_hash = 'r' WHERE class = 'activity'`).Error)

	_, err = p.DownTo(ctx, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM mail_sends`))
	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}
