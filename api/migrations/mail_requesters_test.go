package migrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/migrations"
)

func TestRule_NT10_MigrationKeepsTheRequester(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) })
	_, err = p.DownTo(ctx, 22)
	require.NoError(t, err)
	mustExec(t, db, `INSERT INTO mail_sends (id, sent_at, class, address_hash, requester_hash)
		VALUES (gen_random_uuid(), now(), 'confirm', 'a', 'r'), (gen_random_uuid(), now(), 'activity', 'a', NULL)`)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM mail_sends WHERE requester_hashes = ARRAY['r'::bytea]`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM mail_sends WHERE requester_hashes IS NULL`))
	assert.Error(t, db.Exec(`UPDATE mail_sends SET requester_hashes = ARRAY['r'::bytea] WHERE class = 'activity'`).Error)
	mustExec(t, db, `UPDATE mail_sends SET requester_hashes = ARRAY['r'::bytea, 's'] WHERE class = 'confirm'`)

	_, err = p.DownTo(ctx, 22)
	require.NoError(t, err)
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM mail_sends WHERE requester_hash = 'r'`), "the first one stays")
	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}
