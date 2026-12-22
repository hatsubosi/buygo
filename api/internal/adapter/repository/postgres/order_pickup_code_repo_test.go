package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// The lookup by pickup code gives the order's ID and its group buy with the
// managers; an unknown code is ErrNotFound.
func TestGroupBuyRepository_GetOrderByPickupCode(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("pc-creator"), "Creator", "c@example.com")
	seedUser(t, db, testid.ID("pc-member"), "Member", "m@example.com")
	seedGroupBuy(t, repo, ctx, "pc-gb", testid.ID("pc-creator"))
	orderID := testid.ID("pc-order")
	orderrow.Insert(t, db, orderID, testid.ID("pc-gb"), testid.ID("pc-member"))
	require.NoError(t, db.Exec(`UPDATE orders SET pickup_code = 'pc-pickup-code-0123456789' WHERE id = ?`, orderID).Error)

	got, gb, err := repo.GetOrderByPickupCode(ctx, "pc-pickup-code-0123456789")
	require.NoError(t, err)
	assert.Equal(t, orderID, got)
	assert.Equal(t, testid.ID("pc-gb"), gb.ID)
	assert.True(t, gb.IsManager(testid.ID("pc-creator")))

	stored, err := repo.GetOrder(ctx, orderID)
	require.NoError(t, err)
	assert.Equal(t, "pc-pickup-code-0123456789", stored.PickupCode)

	for _, code := range []string{"pc-pickup-code-9999999999", ""} {
		_, _, err = repo.GetOrderByPickupCode(ctx, code)
		assert.ErrorIs(t, err, domainerr.ErrNotFound, code)
	}
}
