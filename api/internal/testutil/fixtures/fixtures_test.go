package fixtures_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func TestUser_IsStoredAndAuthenticates(t *testing.T) {
	db := pgtest.New(t)

	u := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	assert.Equal(t, fixtures.ID("creator-1"), u.ID)

	got, err := postgres.NewUserRepository(db).GetByID(t.Context(), fixtures.ID("creator-1"))
	require.NoError(t, err)
	assert.Equal(t, user.RoleOrganizer, got.Role)

	id, ok := auth.FromContext(fixtures.AuthContext(u))
	require.True(t, ok)
	assert.Equal(t, auth.Identity{UserID: fixtures.ID("creator-1"), Role: user.RoleOrganizer}, id)
}

func TestOrder_InsertsTheOrderAndItsItems(t *testing.T) {
	db := pgtest.New(t)
	buyer := fixtures.User(t, db, "buyer-1", user.RoleUser)

	orderID := fixtures.Order(t, db, "order-1", fixtures.ID("gb-1"), buyer.ID,
		fixtures.OrderLine{ProductID: fixtures.ID("product-1"), SpecID: fixtures.ID("spec-1"), Quantity: 2},
		fixtures.OrderLine{ProductID: fixtures.ID("product-1"), Quantity: 1, Status: groupbuy.OrderItemStatusSent},
	)
	assert.Equal(t, fixtures.ID("order-1"), orderID)

	type row struct {
		Quantity int
		Status   int
		SpecID   *string
	}
	var rows []row
	require.NoError(t, db.Raw(
		`SELECT quantity, status, spec_id FROM order_items WHERE order_id = ? ORDER BY quantity DESC`, orderID,
	).Scan(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, 2, rows[0].Quantity)
	assert.Equal(t, int(groupbuy.OrderItemStatusUnordered), rows[0].Status)
	require.NotNil(t, rows[0].SpecID)
	assert.Equal(t, fixtures.ID("spec-1"), *rows[0].SpecID)
	assert.Equal(t, int(groupbuy.OrderItemStatusSent), rows[1].Status)
	assert.Nil(t, rows[1].SpecID)

	var userID string
	require.NoError(t, db.Raw(`SELECT user_id FROM orders WHERE id = ?`, orderID).Scan(&userID).Error)
	assert.Equal(t, buyer.ID, userID)
}
