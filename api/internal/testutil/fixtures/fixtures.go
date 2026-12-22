// Package fixtures creates the rows tests build on, through the real
// repositories, so foreign keys hold the same way they do in production.
// Orders and payments are the exception: they are written in SQL (package orderrow).
package fixtures

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// ID returns the fixed uuid for a readable test name such as "creator-1":
// the same name gives the same ID on every call and every run.
func ID(name string) string {
	return testid.ID(name)
}

// User inserts a user named name with the given role. Its ID is ID(name) and
// its email is derived from the name, so both are unique per name.
func User(t testing.TB, db *gorm.DB, name string, role user.Role) *user.User {
	t.Helper()
	u := &user.User{
		ID:          ID(name),
		DisplayName: "User " + name,
		Email:       name + "@example.test",
		Role:        role,
		CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := postgres.NewUserRepository(db).Create(context.Background(), u); err != nil {
		t.Fatalf("fixtures.User(%q): %v", name, err)
	}
	return u
}

// AuthContext returns a context authenticated as u, the way the auth
// interceptor sets it for a request.
func AuthContext(u *user.User) context.Context {
	return auth.NewContext(context.Background(), auth.Identity{UserID: u.ID, Role: u.Role})
}

// OrderLine is one order item for Order. A zero Status means unordered, an
// empty SpecID the product's default spec, a zero OrderedAt the order's
// created_at.
type OrderLine = orderrow.Line

// Order inserts an order named name (its ID is ID(name)) placed by userID in
// groupBuyID at orderrow.DefaultTime, with one order item per line, and
// returns the order ID. The rows are written in SQL by package orderrow.
func Order(t testing.TB, db *gorm.DB, name, groupBuyID, userID string, lines ...OrderLine) string {
	t.Helper()
	return OrderAt(t, db, name, groupBuyID, userID, orderrow.DefaultTime, lines...)
}

// OrderAt is Order with the order's created_at given (pass the test clock's
// Now), and the items' ordered_at defaulting to it.
func OrderAt(t testing.TB, db *gorm.DB, name, groupBuyID, userID string, createdAt time.Time, lines ...OrderLine) string {
	t.Helper()
	orderID := ID(name)
	orderrow.InsertAt(t, db, orderID, groupBuyID, userID, createdAt, lines...)
	return orderID
}

// OrderPickup records that the order chose the pickup type.
func OrderPickup(t testing.TB, db *gorm.DB, orderID string, pickupType groupbuy.PickupType) {
	t.Helper()
	orderrow.ChoosePickup(t, db, orderID, pickupType)
}

// PaymentRow describes a payment for Payment; see orderrow.Payment for the
// defaults (the ID is set by Payment).
type PaymentRow = orderrow.Payment

// StatusTo is the SET list that puts a group buy or event in the status of
// its one argument: UPDATE group_buys SET `+StatusTo+` WHERE id = ?. An
// archived one needs its archived_at (GB-22), the others must have none.
const StatusTo = `(status, archived_at) = (SELECT s, CASE WHEN s = 'archived' THEN now() END FROM (VALUES (?::text)) AS v (s))`

// Payment inserts a payment named name (its ID is ID(name)) on p.OrderID, in
// the status, method, amount, paid_at and recorded_by p gives, and returns
// the payment ID.
func Payment(t testing.TB, db *gorm.DB, name string, p PaymentRow) string {
	t.Helper()
	p.ID = ID(name)
	orderrow.InsertPayment(t, db, p)
	return p.ID
}

// FavoriteManager puts userID on ownerID's favourite-manager list, straight in
// SQL, without the checks AddFavoriteManager makes (the user need not manage
// anything of the owner's).
func FavoriteManager(t testing.TB, db *gorm.DB, ownerID, userID string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO favorite_managers (owner_id, user_id) VALUES (?, ?)`, ownerID, userID).Error; err != nil {
		t.Fatalf("fixtures.FavoriteManager(%s, %s): %v", ownerID, userID, err)
	}
}

// FavoriteVip puts userID on ownerID's favourite-VIP list, straight in SQL.
func FavoriteVip(t testing.TB, db *gorm.DB, ownerID, userID string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO favorite_vips (owner_id, user_id) VALUES (?, ?)`, ownerID, userID).Error; err != nil {
		t.Fatalf("fixtures.FavoriteVip(%s, %s): %v", ownerID, userID, err)
	}
}

// GroupBuyManager makes userID a manager of the group buy, straight in SQL,
// for tests that need a manager but are not about the invite flow.
func GroupBuyManager(t testing.TB, db *gorm.DB, groupBuyID, userID string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, groupBuyID, userID).Error; err != nil {
		t.Fatalf("fixtures.GroupBuyManager(%s, %s): %v", groupBuyID, userID, err)
	}
}
