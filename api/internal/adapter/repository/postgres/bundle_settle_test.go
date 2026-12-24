package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// Settling named bundles settles those and no other, and says which, so a
// caller can tell what it did not get.
func TestBundleSettleOnlyTheNamed(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, t.Context(), "gb1", testid.ID("u1"))
	require.NoError(t, db.Exec(`UPDATE products SET bundle_opening = 'members', bundle_max = 5`).Error)
	require.NoError(t, db.Exec(`UPDATE product_specs SET name = 'A', is_default = false, price_original = 1,
		max_quantity = NULL, bundle_quantity = 2`).Error)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	ids := []string{testid.ID("b1"), testid.ID("b2"), testid.ID("b3")}
	for i, id := range ids {
		require.NoError(t, db.Exec(`INSERT INTO bundles (id, product_id, number, owner_id, self_opened, created_at)
			VALUES (?, ?, ?, ?, false, ?)`, id, testid.ID("gb1-prod"), i+1, testid.ID("u1"), now).Error)
	}
	require.NoError(t, db.Exec(`UPDATE bundles SET failed_at = ? WHERE id = ?`, now, ids[2]).Error)
	orderrow.Insert(t, db, testid.ID("o1"), testid.ID("gb1"), testid.ID("u1"),
		orderrow.Line{ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 1, BundleID: ids[0]})

	settled := func(only ...string) []string {
		var out []groupbuy.SettledBundle
		require.NoError(t, db.Transaction(func(tx *gorm.DB) (err error) {
			out, err = settleOnly(tx, testid.ID("gb1"), only, now, now)
			return err
		}))
		got := []string{}
		for _, b := range out {
			got = append(got, b.BundleID)
		}
		return got
	}
	unsettled := func() int {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM bundles WHERE settled_at IS NULL`).Scan(&n).Error)
		return n
	}

	assert.Empty(t, settled())
	assert.Empty(t, settled([]string{}...))
	assert.Equal(t, 3, unsettled(), "an empty list names nothing")

	assert.Equal(t, []string{ids[0]}, settled(strings.ToUpper(ids[0])))
	assert.Equal(t, 2, unsettled())

	// Settled already and failed: absent from the answer.
	assert.Equal(t, []string{ids[1]}, settled(ids[0], ids[1], ids[2]))
	assert.Equal(t, 1, unsettled())
}
