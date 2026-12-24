package migrations_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestMain(m *testing.M) {
	pgtest.Main(m)
}

// TestBaselineMigration_AllModelsRoundTrip checks that the schema built by
// the migrations fits every GORM model: each model, with every column set,
// can be inserted and read back unchanged.
func TestBaselineMigration_AllModelsRoundTrip(t *testing.T) {
	db := pgtest.New(t)

	at := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	later := at.Add(time.Hour)

	now := at.Add(-time.Minute)
	user := &model.User{
		ID: testid.ID("u-1"), DisplayName: "Alice", Email: ptr("alice@example.com"), AvatarURL: ptr("https://example.com/a.png"),
		Role: "sysadmin", SuspendedAt: &now, DefaultContactPlatform: ptr("line"), DefaultContactHandle: ptr("@alice"), CreatedAt: at,
		EmailConfirmedAt: &later, NotifyActivity: true, // the database default; the model only reads it
	}
	manager := &model.User{ID: testid.ID("u-2"), DisplayName: "Bob", Email: ptr("bob@example.com"), Role: "organizer", CreatedAt: at}
	groupBuy := &model.GroupBuy{
		ID: testid.ID("gb-1"), Title: "Snacks", Description: "desc", CoverImageKey: "covers/c.png", Status: "open",
		ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY", RoundingMethod: "floor", RoundingDigit: 2, CreatorID: user.ID,
		CreatedAt: at, UpdatedAt: later, Deadline: &later,
		ActualExchangeRate: ptr(decimal.RequireFromString("0.225")), PricingMode: "whole_order", NoticeText: "notice",
		ExpectedArrivalText: "March", PickupTiming: "at_arrival", PaymentTiming: "at_delivery", PaymentTimingChangedAt: &at,
		PaymentCashEnabled: true, PaymentTransferEnabled: true, TransferInstructions: "bank",
		OrganizerContacts:          []model.OrganizerContact{{Label: "小安", Platform: "line", Handle: "an"}, {Label: "客服", Platform: "other", Handle: "help"}},
		OrganizerContactVisibility: "everyone",
		Visibility:                 "signed_in",
		ProposalsOpen:              true,
		ProposalPendingLimit:       7,
		ProxyFeeKind:               "percent",
		ProxyFeePercent:            ptr(decimal.RequireFromString("2.5")),
	}
	pickup := &model.PickupOption{
		ID: testid.ID("po-1"), GroupBuyID: groupBuy.ID, Type: "store", Fee: 60, InfoMode: "external_link",
		ExternalURL: "https://example.com/form", Note: ptr("7-11 only"),
	}
	rate, method, digit := decimal.RequireFromString("0.23"), "ceil", 0
	product := &model.Product{
		ID: testid.ID("p-1"), GroupBuyID: groupBuy.ID, Name: "Pocky", Description: "d", ExternalImageURL: "https://example.com/p.png",
		PriceOriginal: decimal.RequireFromString("300"), ExchangeRate: &rate, PriceFinal: 69, RoundingMethod: &method, RoundingDigit: &digit,
		SortOrder: 1, CreatedAt: at,
	}
	maxQty := 10
	spec := &model.ProductSpec{ID: testid.ID("ps-1"), ProductID: product.ID, Name: "Chocolate", MaxQuantity: &maxQty, SortOrder: 2,
		ProxyFeeFinal: 2, VIPProxyFeeFinal: ptr(int64(1))}
	bundle := &model.Product{
		ID: testid.ID("p-2"), GroupBuyID: groupBuy.ID, Name: "Box", PriceOriginal: decimal.RequireFromString("300"), PriceFinal: 69,
		CreatedAt: at, BundleOpening: ptr("members"), BundleMax: ptr(4),
	}
	piece := &model.ProductSpec{ID: testid.ID("ps-2"), ProductID: bundle.ID, Name: "A", PriceOriginal: ptr(decimal.RequireFromString("150")),
		PriceFinal: 35, BundleQuantity: ptr(2)}
	order := &model.Order{
		ID: testid.ID("o-1"), GroupBuyID: groupBuy.ID, UserID: user.ID, ContactPlatform: "line", ContactHandle: "@alice",
		Note: ptr("n"), PickupType: ptr("store"), ShippingFee: 60, RecipientName: ptr("Alice"), RecipientPhone: ptr("0912345678"),
		Address: ptr("Taipei"), StoreBrand: ptr("7-11"), StoreName: ptr("Main"), PickupExternalURL: ptr("https://example.com/f"),
		PickupExternalDoneAt: &later, NoticeAgreedAt: &at, PickupCode: "roundtrip-pickup-code-01", CreatedAt: at, UpdatedAt: later,
	}
	price := int64(69)
	orderItem := &model.OrderItem{ID: testid.ID("oi-1"), OrderID: order.ID, ProductID: product.ID, SpecID: spec.ID, Quantity: 2, UnitPrice: &price, UnitFee: 2, Status: "arrived_overseas", OrderedAt: at}
	payment := &model.Payment{
		ID: testid.ID("pay-1"), OrderID: &order.ID, Method: "transfer", AccountLast5: ptr("12345"), Amount: 138, PaidAt: later,
		Status: "rejected", RejectReason: ptr("wrong amount"), RecordedBy: user.ID, CreatedAt: at,
	}
	deadline := at
	event := &model.Event{
		ID: testid.ID("e-1"), Title: "Workshop", Description: ptr("d"), CoverImageKey: ptr("events/e.png"), Status: "open",
		StartTime: at, EndTime: later, RegistrationDeadline: &deadline, Location: "Taipei", CreatorID: user.ID,
		AllowModification: true, NoticeText: ptr("n"), PaymentCashEnabled: true, PaymentTransferEnabled: true,
		TransferInstructions: ptr("bank 123"), CreatedAt: at, UpdatedAt: later,
		TimeZone:                   "Asia/Tokyo",
		OrganizerContacts:          []model.OrganizerContact{{Label: "小安", Platform: "discord", Handle: "an"}},
		OrganizerContactVisibility: "participants",
		Visibility:                 "signed_in",
	}
	eventItem := &model.EventItem{ID: testid.ID("ei-1"), EventID: event.ID, Name: "Seat", Price: 500, MinParticipants: ptr(int32(1)), MaxParticipants: ptr(int32(20)), StartTime: &at, EndTime: &later, AllowMultiple: true, SortOrder: 3}
	discount := &model.EventDiscount{ID: testid.ID("d-1"), EventID: event.ID, MinDistinctItems: 2, DiscountAmount: 100}
	registration := &model.Registration{
		ID: testid.ID("r-1"), EventID: event.ID, UserID: &user.ID, ContactPlatform: ptr("line"), ContactHandle: ptr("@c"), Note: ptr("n"),
		DiscountAmount: 100, NoticeAgreedAt: &at, CheckinCode: "abcdefghijklmnopqrstuv", CreatedAt: at, UpdatedAt: later,
	}
	registrationItem := &model.RegistrationItem{RegistrationID: registration.ID, EventItemID: eventItem.ID, Quantity: 2, UnitPrice: 500, AttendedQuantity: 1, AttendedAt: &later, AttendedBy: &user.ID}
	rateTemplate := &model.RateRoundingTemplate{ID: testid.ID("rt-1"), Name: "JPY", SourceCurrency: "JPY", ExchangeRate: decimal.RequireFromString("0.23"), RoundingMethod: "floor", RoundingDigit: 0, CreatedAt: at}
	specTemplate := &model.SpecTemplate{ID: testid.ID("st-1"), Name: "Food", SpecNames: pq.StringArray{"Flavor", "Size"}, CreatedAt: at}

	// Parents before children, so the foreign keys are satisfied.
	for _, row := range []any{user, manager, groupBuy, pickup, product, spec, bundle, piece, order, orderItem, payment, event, eventItem, discount, registration, registrationItem, rateTemplate, specTemplate} {
		require.NoError(t, db.Create(row).Error, "insert %T", row)
	}

	roundTrip(t, db, user, user.ID)
	roundTrip(t, db, groupBuy, groupBuy.ID)
	roundTrip(t, db, pickup, pickup.ID)
	roundTrip(t, db, product, product.ID)
	roundTrip(t, db, spec, spec.ID)
	roundTrip(t, db, bundle, bundle.ID)
	roundTrip(t, db, piece, piece.ID)
	roundTrip(t, db, order, order.ID)
	roundTrip(t, db, orderItem, orderItem.ID)
	roundTrip(t, db, payment, payment.ID)
	roundTrip(t, db, event, event.ID)
	roundTrip(t, db, eventItem, eventItem.ID)
	roundTrip(t, db, discount, discount.ID)
	roundTrip(t, db, registration, registration.ID)
	got := new(model.RegistrationItem)
	require.NoError(t, db.First(got, "registration_id = ? AND event_item_id = ?", registrationItem.RegistrationID, registrationItem.EventItemID).Error)
	assert.Equal(t, registrationItem.Quantity, got.Quantity)
	assert.Equal(t, registrationItem.UnitPrice, got.UnitPrice)
	assert.Equal(t, registrationItem.AttendedQuantity, got.AttendedQuantity)
	assert.Equal(t, *registrationItem.AttendedBy, *got.AttendedBy)
	require.NotNil(t, got.AttendedAt)
	assert.True(t, registrationItem.AttendedAt.Equal(*got.AttendedAt))
	roundTrip(t, db, rateTemplate, rateTemplate.ID)
	roundTrip(t, db, specTemplate, specTemplate.ID)

	// The two many-to-many join tables.
	require.NoError(t, db.Model(groupBuy).Association("Managers").Append(manager))
	require.NoError(t, db.Model(event).Association("Managers").Append(manager))
	var gbManagers, eventManagers []*model.User
	require.NoError(t, db.Model(groupBuy).Association("Managers").Find(&gbManagers))
	require.NoError(t, db.Model(event).Association("Managers").Find(&eventManagers))
	require.Len(t, gbManagers, 1)
	require.Len(t, eventManagers, 1)
	assert.Equal(t, manager.ID, gbManagers[0].ID)
	assert.Equal(t, manager.ID, eventManagers[0].ID)
}

// roundTrip reads the row with the given ID back into a new value of the same
// type and requires it to equal want, comparing times by instant.
func roundTrip[T any](t *testing.T, db *gorm.DB, want *T, id string) {
	t.Helper()
	got := new(T)
	require.NoError(t, db.First(got, "id = ?", id).Error, "read back %T", want)
	assert.Equal(t, normalized(want), normalized(got), "%T round trip", want)
}

// normalized returns a copy of v (a pointer to struct) with every time.Time
// and *time.Time field converted to UTC and every decimal rebuilt with the
// canonical exponent (the column scale pads zeros), so values read from the database
// compare equal to the ones written.
func normalized[T any](v *T) T {
	out := *v
	rv := reflect.ValueOf(&out).Elem()
	for i := range rv.NumField() {
		f := rv.Field(i)
		switch x := f.Interface().(type) {
		case time.Time:
			f.Set(reflect.ValueOf(x.UTC()))
		case *time.Time:
			if x != nil {
				u := x.UTC()
				f.Set(reflect.ValueOf(&u))
			}
		case decimal.Decimal:
			f.Set(reflect.ValueOf(decimal.RequireFromString(x.String())))
		case *decimal.Decimal:
			if x != nil {
				d := decimal.RequireFromString(x.String())
				f.Set(reflect.ValueOf(&d))
			}
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }
