package migrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestMigrations_BundleLetters checks 00031 (BD-47, BD-48): rows already in
// the outbox stay, the two new kinds can be written, and the down step
// deletes the rows of the new kinds, sent or not, and keeps every other.
func TestMigrations_BundleLetters(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 30)
	require.NoError(t, err)
	old := []string{"confirm_email", "amount_due", "amount_due_reminder", "arrived", "store_link", "payment_confirmed",
		"payment_rejected", "payment_reported", "manager_added", "made_creator", "deadline_soon",
		"discord_opened", "discord_deadline_soon", "discord_closed", "discord_arrived",
		"proposal_accepted", "proposal_rejected"}
	insert := func(kind string) error {
		return db.Exec(`INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (gen_random_uuid(), ?, ?, ?, gen_random_uuid(), now(), now())`,
			kind, testid.ID("bl-user"), testid.ID("bl-context")).Error
	}
	for _, k := range old {
		require.NoError(t, insert(k), k)
	}
	assert.Error(t, insert("bundle_settled"), "before the step")

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, len(old), count(t, db, `SELECT count(*) FROM notifications`))
	require.NoError(t, insert("bundle_settled"))
	require.NoError(t, insert("bundle_owner"))
	require.NoError(t, db.Exec(`UPDATE notifications SET done_at = now(), outcome = 'sent' WHERE kind = 'bundle_owner'`).Error)
	assert.Error(t, insert("bundle_failed"))

	_, err = p.DownTo(ctx, 30)
	require.NoError(t, err)
	assert.EqualValues(t, len(old), count(t, db, `SELECT count(*) FROM notifications`), "the new kinds' rows go, the others stay")
	assert.Error(t, insert("bundle_owner"))

	_, err = p.Up(ctx)
	require.NoError(t, err)
	require.NoError(t, insert("bundle_settled"))
}
