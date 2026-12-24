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

// TestMigrations_ProposalLetters checks 00028 (PX-35): rows already in the
// outbox stay, the two new kinds can be written and no other, and the down
// step deletes the rows of the new kinds, which the older CHECK does not
// know, and keeps every other.
func TestMigrations_ProposalLetters(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 27)
	require.NoError(t, err)
	old := []string{"confirm_email", "amount_due", "amount_due_reminder", "arrived", "store_link", "payment_confirmed",
		"payment_rejected", "payment_reported", "manager_added", "made_creator", "deadline_soon",
		"discord_opened", "discord_deadline_soon", "discord_closed", "discord_arrived"}
	insert := func(kind string) error {
		return db.Exec(`INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (gen_random_uuid(), ?, ?, ?, gen_random_uuid(), now(), now())`,
			kind, testid.ID("pl-user"), testid.ID("pl-context")).Error
	}
	for _, k := range old {
		require.NoError(t, insert(k), k)
	}
	assert.Error(t, insert("proposal_accepted"), "before the step")

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, len(old), count(t, db, `SELECT count(*) FROM notifications`))
	require.NoError(t, insert("proposal_accepted"))
	require.NoError(t, insert("proposal_rejected"))
	assert.Error(t, insert("proposal_withdrawn"))

	_, err = p.DownTo(ctx, 27)
	require.NoError(t, err)
	assert.EqualValues(t, len(old), count(t, db, `SELECT count(*) FROM notifications`), "the new kinds' rows go, the others stay")
	assert.Error(t, insert("proposal_rejected"))

	_, err = p.Up(ctx)
	require.NoError(t, err)
	require.NoError(t, insert("proposal_rejected"))
}
