package fixtures_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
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

// orderTarget creates a group buy "gb-1" with product "product-1", which has
// a default spec ("spec-default") and a named one ("spec-1").
func orderTarget(t *testing.T, db *gorm.DB) {
	t.Helper()
	creator := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	gb := &groupbuy.GroupBuy{
		ID: fixtures.ID("gb-1"), Title: "GB", CreatorID: creator.ID, Status: groupbuy.GroupBuyStatusActive,
		ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY",
		Products: []*groupbuy.Product{{
			ID: fixtures.ID("product-1"), GroupBuyID: fixtures.ID("gb-1"), Name: "P", PriceOriginal: decimal.RequireFromString("100"),
			Specs: []*groupbuy.ProductSpec{
				{ID: fixtures.ID("spec-default"), ProductID: fixtures.ID("product-1"), IsDefault: true},
				{ID: fixtures.ID("spec-1"), ProductID: fixtures.ID("product-1"), Name: "Red", SortOrder: 1},
			},
		}},
	}
	require.NoError(t, postgres.NewGroupBuyRepository(db).Create(t.Context(), gb))
}

func TestOrder_InsertsTheOrderAndItsItems(t *testing.T) {
	db := pgtest.New(t)
	buyer := fixtures.User(t, db, "buyer-1", user.RoleUser)
	orderTarget(t, db)

	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	later := at.Add(time.Hour)
	price := int64(69)
	orderID := fixtures.OrderAt(t, db, "order-1", fixtures.ID("gb-1"), buyer.ID, at,
		fixtures.OrderLine{ProductID: fixtures.ID("product-1"), SpecID: fixtures.ID("spec-1"), Quantity: 2, UnitPrice: &price},
		fixtures.OrderLine{ProductID: fixtures.ID("product-1"), Quantity: 1, Status: groupbuy.OrderItemStatusDelivered, OrderedAt: later},
	)
	assert.Equal(t, fixtures.ID("order-1"), orderID)

	type row struct {
		Quantity  int
		Status    string
		SpecID    string
		UnitPrice *int64
		OrderedAt time.Time
	}
	var rows []row
	require.NoError(t, db.Raw(
		`SELECT quantity, status, spec_id, unit_price, ordered_at FROM order_items WHERE order_id = ? ORDER BY quantity DESC`, orderID,
	).Scan(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, 2, rows[0].Quantity)
	assert.Equal(t, string(groupbuy.OrderItemStatusUnordered), rows[0].Status)
	assert.Equal(t, fixtures.ID("spec-1"), rows[0].SpecID)
	require.NotNil(t, rows[0].UnitPrice)
	assert.Equal(t, int64(69), *rows[0].UnitPrice)
	assert.True(t, at.Equal(rows[0].OrderedAt), "ordered_at defaults to the order's created_at")
	assert.Equal(t, string(groupbuy.OrderItemStatusDelivered), rows[1].Status)
	assert.Equal(t, fixtures.ID("spec-default"), rows[1].SpecID, "no SpecID means the product's default spec")
	assert.Nil(t, rows[1].UnitPrice)
	assert.True(t, later.Equal(rows[1].OrderedAt))

	var o struct {
		UserID    string
		CreatedAt time.Time
	}
	require.NoError(t, db.Raw(`SELECT user_id, created_at FROM orders WHERE id = ?`, orderID).Scan(&o).Error)
	assert.Equal(t, buyer.ID, o.UserID)
	assert.True(t, at.Equal(o.CreatedAt))
}

func TestOrderPickup_SetsThePickupType(t *testing.T) {
	db := pgtest.New(t)
	buyer := fixtures.User(t, db, "buyer-1", user.RoleUser)
	orderTarget(t, db)
	orderID := fixtures.Order(t, db, "order-1", fixtures.ID("gb-1"), buyer.ID)

	var pickup *string
	require.NoError(t, db.Raw(`SELECT pickup_type FROM orders WHERE id = ?`, orderID).Scan(&pickup).Error)
	assert.Nil(t, pickup, "no pickup type until one is chosen")

	fixtures.OrderPickup(t, db, orderID, groupbuy.PickupTypeHome)
	require.NoError(t, db.Raw(`SELECT pickup_type FROM orders WHERE id = ?`, orderID).Scan(&pickup).Error)
	require.NotNil(t, pickup)
	assert.Equal(t, "home", *pickup)
}

func TestPayment_InsertsInTheGivenStatus(t *testing.T) {
	db := pgtest.New(t)
	buyer := fixtures.User(t, db, "buyer-1", user.RoleUser)
	admin := fixtures.User(t, db, "admin-1", user.RoleSysAdmin)
	orderTarget(t, db)
	orderID := fixtures.Order(t, db, "order-1", fixtures.ID("gb-1"), buyer.ID)
	paidAt := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

	pending := fixtures.Payment(t, db, "pay-pending", fixtures.PaymentRow{OrderID: orderID, Amount: 100, RecordedBy: buyer.ID})
	confirmed := fixtures.Payment(t, db, "pay-confirmed", fixtures.PaymentRow{
		OrderID: orderID, Status: orderrow.PaymentConfirmed, Method: orderrow.MethodTransfer, AccountLast5: "12345",
		Amount: 250, PaidAt: paidAt, RecordedBy: buyer.ID, ConfirmedBy: admin.ID,
	})
	rejected := fixtures.Payment(t, db, "pay-rejected", fixtures.PaymentRow{OrderID: orderID, Status: orderrow.PaymentRejected, Amount: 50, RecordedBy: buyer.ID})
	assert.Equal(t, fixtures.ID("pay-pending"), pending)

	type row struct {
		Status       string
		Method       string
		Amount       int64
		PaidAt       time.Time
		ConfirmedBy  *string
		RejectReason *string
	}
	get := func(id string) row {
		var r row
		require.NoError(t, db.Raw(`SELECT status, method, amount, paid_at, confirmed_by, reject_reason FROM payments WHERE id = ?`, id).Scan(&r).Error)
		return r
	}
	r := get(pending)
	assert.Equal(t, "pending", r.Status)
	assert.Equal(t, int64(100), r.Amount)
	assert.True(t, orderrow.DefaultTime.Equal(r.PaidAt))
	assert.Equal(t, "cash", r.Method)
	assert.Nil(t, r.ConfirmedBy)
	r = get(confirmed)
	assert.Equal(t, "confirmed", r.Status)
	assert.Equal(t, "transfer", r.Method)
	assert.Equal(t, int64(250), r.Amount)
	assert.True(t, paidAt.Equal(r.PaidAt))
	require.NotNil(t, r.ConfirmedBy)
	assert.Equal(t, admin.ID, *r.ConfirmedBy)
	r = get(rejected)
	assert.Equal(t, "rejected", r.Status)
	assert.NotNil(t, r.RejectReason)
}

func TestEvent_InsertsTheEventItsItemsAndARegistration(t *testing.T) {
	db := pgtest.New(t)
	host := fixtures.User(t, db, "host-1", user.RoleOrganizer)
	guest := fixtures.User(t, db, "guest-1", user.RoleUser)

	ev := fixtures.Event(t, db, "ev-1", host.ID)
	closed := fixtures.Event(t, db, "ev-2", host.ID, fixtures.EventRow{Title: "Closed one", Status: "closed"})
	assert.Equal(t, fixtures.ID("ev-1"), ev)
	fixtures.EventManager(t, db, ev, guest.ID)

	type eventRow struct {
		Title             string
		Status            string
		AllowModification bool
		CreatedAt         time.Time
		Managers          int
	}
	get := func(id string) eventRow {
		var r eventRow
		require.NoError(t, db.Raw(`SELECT title, status, allow_modification, created_at,
			(SELECT count(*) FROM event_managers WHERE event_id = events.id) AS managers FROM events WHERE id = ?`, id).Scan(&r).Error)
		return r
	}
	r := get(ev)
	assert.Equal(t, "Event ev-1", r.Title)
	assert.Equal(t, "open", r.Status)
	assert.True(t, r.AllowModification)
	assert.False(t, r.CreatedAt.IsZero())
	assert.Equal(t, 1, r.Managers)
	r = get(closed)
	assert.Equal(t, "Closed one", r.Title)
	assert.Equal(t, "closed", r.Status)

	item := fixtures.EventItem(t, db, "item-1", ev, 500)
	reg := fixtures.Registration(t, db, "reg-1", ev, guest.ID)
	fixtures.RegistrationItem(t, db, reg, item, 2, 500)
	pay := fixtures.RegistrationPayment(t, db, "pay-1", reg, fixtures.PaymentRow{
		OrderID: "ignored", Status: orderrow.PaymentConfirmed, Amount: 1000, RecordedBy: guest.ID,
	})
	assert.Equal(t, fixtures.ID("pay-1"), pay)

	var price int64
	require.NoError(t, db.Raw(`SELECT price FROM event_items WHERE id = ? AND event_id = ?`, item, ev).Scan(&price).Error)
	assert.Equal(t, int64(500), price)
	var code string
	require.NoError(t, db.Raw(`SELECT checkin_code FROM registrations WHERE id = ? AND event_id = ? AND user_id = ?`, reg, ev, guest.ID).Scan(&code).Error)
	assert.GreaterOrEqual(t, len(code), 22)
	var qty int
	var unit, attended int64
	require.NoError(t, db.Raw(`SELECT quantity FROM registration_items WHERE registration_id = ? AND event_item_id = ?`, reg, item).Scan(&qty).Error)
	require.NoError(t, db.Raw(`SELECT unit_price FROM registration_items WHERE registration_id = ?`, reg).Scan(&unit).Error)
	require.NoError(t, db.Raw(`SELECT attended_quantity FROM registration_items WHERE registration_id = ?`, reg).Scan(&attended).Error)
	assert.Equal(t, 2, qty)
	assert.Equal(t, int64(500), unit)
	assert.Zero(t, attended)
	var payRegistration *string
	var payOrder *string
	var payAmount int64
	require.NoError(t, db.Raw(`SELECT registration_id FROM payments WHERE id = ?`, pay).Scan(&payRegistration).Error)
	require.NoError(t, db.Raw(`SELECT order_id FROM payments WHERE id = ?`, pay).Scan(&payOrder).Error)
	require.NoError(t, db.Raw(`SELECT amount FROM payments WHERE id = ?`, pay).Scan(&payAmount).Error)
	require.NotNil(t, payRegistration)
	assert.Equal(t, reg, *payRegistration)
	assert.Nil(t, payOrder)
	assert.Equal(t, int64(1000), payAmount)
}
