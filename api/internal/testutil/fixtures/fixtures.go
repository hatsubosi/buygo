// Package fixtures creates the rows tests build on, through the real
// repositories, so foreign keys hold the same way they do in production.
// Orders are the exception: Order writes them in SQL (package legacyorder).
package fixtures

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/legacyorder"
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

// OrderLine is one order item for Order. A zero Status means unordered.
type OrderLine = legacyorder.Line

// Order inserts an order named name (its ID is ID(name)) placed by userID in
// groupBuyID, with one order item per line, and returns the order ID. The
// rows are written in SQL by package legacyorder; see there why.
func Order(t testing.TB, db *gorm.DB, name, groupBuyID, userID string, lines ...OrderLine) string {
	t.Helper()
	orderID := ID(name)
	legacyorder.Insert(t, db, orderID, groupBuyID, userID, lines...)
	return orderID
}

// OrderPickup records that the order chose the pickup option pickupOptionID
// (see legacyorder.ChoosePickup).
func OrderPickup(t testing.TB, db *gorm.DB, orderID, pickupOptionID string) {
	t.Helper()
	legacyorder.ChoosePickup(t, db, orderID, pickupOptionID)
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

// GroupBuyManager makes userID a manager of the group buy, straight in SQL,
// for tests that need a manager but are not about the invite flow.
func GroupBuyManager(t testing.TB, db *gorm.DB, groupBuyID, userID string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, groupBuyID, userID).Error; err != nil {
		t.Fatalf("fixtures.GroupBuyManager(%s, %s): %v", groupBuyID, userID, err)
	}
}
