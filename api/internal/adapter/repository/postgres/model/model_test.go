package model

import (
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserModel_Conversion(t *testing.T) {
	now := time.Now()
	domainUser := &user.User{
		ID:                     "u1",
		DisplayName:            "Alice",
		Email:                  "alice@example.com",
		AvatarURL:              "http://pic",
		Role:                   user.RoleOrganizer,
		SuspendedAt:            &now,
		DefaultContactPlatform: "line",
		DefaultContactHandle:   "@alice",
		CreatedAt:              now,
	}

	modelUser := FromDomainUser(domainUser)
	assert.Equal(t, domainUser.ID, modelUser.ID)
	assert.Equal(t, "organizer", modelUser.Role)

	convertedBack := modelUser.ToDomain()
	assert.Equal(t, domainUser, convertedBack)
}

func TestUserModel_EmptyOptionalFieldsAreNull(t *testing.T) {
	m := FromDomainUser(&user.User{ID: "u1", DisplayName: "A", Role: user.RoleUser})
	assert.Nil(t, m.Email)
	assert.Nil(t, m.AvatarURL)
	assert.Nil(t, m.DefaultContactPlatform)
	assert.Nil(t, m.DefaultContactHandle)
	assert.Equal(t, "", m.ToDomain().Email)
}

func TestOrderModel_EmptyTextAndPickupAreNull(t *testing.T) {
	o := &groupbuy.Order{ID: "o1", Items: []*groupbuy.OrderItem{{ID: "i1", ProductID: "p1"}}}
	m := FromDomainOrder(o)
	assert.Nil(t, m.PickupType)
	assert.Nil(t, m.Note)
	assert.Nil(t, m.Address)
	assert.Nil(t, m.Items[0].UnitPrice)

	back := m.ToDomain()
	assert.Equal(t, groupbuy.PickupTypeUnspecified, back.PickupType)
	assert.Equal(t, "", back.Note)
	assert.Equal(t, "", back.Address)
}

func TestGroupBuyModel_Conversion(t *testing.T) {
	now := time.Now()
	deadline := now.Add(24 * time.Hour)
	gb := &groupbuy.GroupBuy{
		ID:             "gb1",
		Title:          "Title",
		Description:    "Desc",
		CoverImageKey:  "cover/c1/x.jpg",
		Status:         groupbuy.GroupBuyStatusActive,
		ExchangeRate:   decimal.RequireFromString("31.5"),
		SourceCurrency: "USD",
		CreatedAt:      now,
		Deadline:       &deadline,
		CreatorID:      "c1",
		ManagerIDs:     []string{"m1", "m2"},
	}

	m := FromDomainGroupBuy(gb)
	assert.Equal(t, gb.ID, m.ID)
	assert.Equal(t, "open", m.Status)
	assert.Equal(t, "cover/c1/x.jpg", m.CoverImageKey)

	converted := m.ToDomain()
	assert.Equal(t, gb.ID, converted.ID)
	assert.Equal(t, gb.Status, converted.Status)
	assert.Equal(t, gb.ExchangeRate, converted.ExchangeRate)
	assert.Equal(t, gb.SourceCurrency, converted.SourceCurrency)
	assert.Equal(t, gb.CreatorID, converted.CreatorID)
	assert.True(t, gb.Deadline.Equal(*converted.Deadline))
	// Managers are rows of group_buy_managers, written by the repository.
}

// Work item 2-1: the old numeric statuses and rounding methods map to the
// text columns and back; unspecified is stored as draft and floor.
func TestGroupBuyModel_StatusAndRoundingText(t *testing.T) {
	statuses := []struct {
		in   groupbuy.GroupBuyStatus
		text string
		back groupbuy.GroupBuyStatus
	}{
		{groupbuy.GroupBuyStatusUnspecified, "draft", groupbuy.GroupBuyStatusDraft},
		{groupbuy.GroupBuyStatusDraft, "draft", groupbuy.GroupBuyStatusDraft},
		{groupbuy.GroupBuyStatusActive, "open", groupbuy.GroupBuyStatusActive},
		{groupbuy.GroupBuyStatusEnded, "closed", groupbuy.GroupBuyStatusEnded},
		{groupbuy.GroupBuyStatusArchived, "archived", groupbuy.GroupBuyStatusArchived},
	}
	for _, c := range statuses {
		m := FromDomainGroupBuy(&groupbuy.GroupBuy{Status: c.in})
		assert.Equal(t, c.text, m.Status, "status %d", c.in)
		assert.Equal(t, c.back, m.ToDomain().Status, "status %q", c.text)
	}

	methods := []struct {
		in   groupbuy.RoundingMethod
		text string
		back groupbuy.RoundingMethod
	}{
		{groupbuy.RoundingMethodUnspecified, "floor", groupbuy.RoundingMethodFloor},
		{groupbuy.RoundingMethodFloor, "floor", groupbuy.RoundingMethodFloor},
		{groupbuy.RoundingMethodCeil, "ceil", groupbuy.RoundingMethodCeil},
		{groupbuy.RoundingMethodRound, "round", groupbuy.RoundingMethodRound},
	}
	for _, c := range methods {
		m := FromDomainGroupBuy(&groupbuy.GroupBuy{Rounding: &groupbuy.RoundingConfig{Method: c.in, Digit: 2}})
		assert.Equal(t, c.text, m.RoundingMethod, "method %d", c.in)
		assert.Equal(t, 2, m.RoundingDigit)
		assert.Equal(t, c.back, m.ToDomain().Rounding.Method, "method %q", c.text)
	}
	assert.Equal(t, "floor", FromDomainGroupBuy(&groupbuy.GroupBuy{}).RoundingMethod, "no rounding at all")
}

func TestProductModel_Conversion(t *testing.T) {
	p := &groupbuy.Product{
		ID:            "p1",
		GroupBuyID:    "gb1",
		Name:          "Product 1",
		PriceOriginal: decimal.RequireFromString("1000"),
		PriceFinal:    31500,
		Specs: []*groupbuy.ProductSpec{
			{ID: "spec1", Name: "Spec 1"},
		},
	}

	m := FromDomainProduct(p)
	assert.Equal(t, p.ID, m.ID)

	converted := m.ToDomain()
	assert.Equal(t, p.ID, converted.ID)
	assert.Len(t, converted.Specs, 1)
	assert.Equal(t, "spec1", converted.Specs[0].ID)
}

// Work item 2-1: a product's exchange rate and rounding are NULL when they
// follow the group buy's, and the spec named "" is the default spec.
func TestProductModel_InheritedRateAndRoundingAreNull(t *testing.T) {
	m := FromDomainProduct(&groupbuy.Product{
		ID:    "p1",
		Specs: []*groupbuy.ProductSpec{{ID: "s0", Name: ""}, {ID: "s1", Name: "Red"}},
	})
	assert.Nil(t, m.ExchangeRate)
	assert.Nil(t, m.RoundingMethod)
	assert.Nil(t, m.RoundingDigit)
	assert.True(t, m.Specs[0].IsDefault)
	assert.False(t, m.Specs[1].IsDefault)
	assert.Equal(t, 1, m.Specs[1].SortOrder)

	back := m.ToDomain()
	assert.Zero(t, back.ExchangeRate)
	assert.Nil(t, back.Rounding)

	m = FromDomainProduct(&groupbuy.Product{
		ExchangeRate: decPtr("0.25"),
		Rounding:     &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1},
	})
	require.NotNil(t, m.ExchangeRate)
	assert.True(t, decimal.RequireFromString("0.25").Equal(*m.ExchangeRate))
	require.NotNil(t, m.RoundingMethod)
	assert.Equal(t, "ceil", *m.RoundingMethod)
	assert.Equal(t, 1, *m.RoundingDigit)
	back = m.ToDomain()
	require.NotNil(t, back.ExchangeRate)
	assert.True(t, decimal.RequireFromString("0.25").Equal(*back.ExchangeRate))
	assert.Equal(t, &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}, back.Rounding)
}

func TestRateRoundingTemplateModel_Conversion(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tpl := &groupbuy.RateRoundingTemplate{
		ID:             "t1",
		Name:           "JPY Template",
		SourceCurrency: "JPY",
		ExchangeRate:   decimal.RequireFromString("0.22"),
		Rounding:       groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound, Digit: 3},
		CreatedAt:      at,
	}

	m := FromDomainRateRoundingTemplate(tpl)
	assert.Equal(t, "round", m.RoundingMethod)
	assert.Equal(t, 3, m.RoundingDigit)
	assert.Equal(t, "rate_rounding_templates", m.TableName())

	assert.Equal(t, tpl, m.ToDomain())
}

func TestSpecTemplateModel_Conversion(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tpl := &groupbuy.SpecTemplate{ID: "t2", Name: "Shoes", SpecNames: []string{"39", "40"}, CreatedAt: at}

	m := FromDomainSpecTemplate(tpl)
	assert.Equal(t, []string{"39", "40"}, []string(m.SpecNames))
	assert.Equal(t, "spec_templates", m.TableName())

	assert.Equal(t, tpl, m.ToDomain())
}

func TestOrderModel_Conversion(t *testing.T) {
	now := time.Now()
	done := now.Add(-1 * time.Hour)
	price := int64(2500)
	order := &groupbuy.Order{
		ID:                   "o1",
		GroupBuyID:           "gb1",
		UserID:               "u1",
		ContactPlatform:      "line",
		ContactHandle:        "@john",
		Note:                 "Please hurry",
		PickupType:           groupbuy.PickupTypeStore,
		ShippingFee:          100,
		RecipientName:        "John",
		RecipientPhone:       "0912345678",
		StoreBrand:           "7-11",
		StoreName:            "Main",
		PickupExternalURL:    "https://example.com/form",
		PickupExternalDoneAt: &done,
		NoticeAgreedAt:       &done,
		Items: []*groupbuy.OrderItem{
			{ID: "oi1", OrderID: "o1", ProductID: "p1", SpecID: "s1", Quantity: 2, UnitPrice: &price, Status: groupbuy.OrderItemStatusOrdered, OrderedAt: now},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}

	m := FromDomainOrder(order)
	assert.Equal(t, order.ID, m.ID)
	assert.Equal(t, order.GroupBuyID, m.GroupBuyID)
	assert.Equal(t, order.UserID, m.UserID)
	require.NotNil(t, m.PickupType)
	assert.Equal(t, "store", *m.PickupType)
	assert.Equal(t, "line", m.ContactPlatform)
	require.NotNil(t, m.StoreBrand)
	assert.Equal(t, "7-11", *m.StoreBrand)
	assert.NotNil(t, m.NoticeAgreedAt)
	require.Len(t, m.Items, 1)
	assert.Equal(t, 2, m.Items[0].Quantity)
	assert.Equal(t, "ordered", m.Items[0].Status)

	assert.Equal(t, order, m.ToDomain())
}

func TestEventModel_Conversion(t *testing.T) {
	now := time.Now()
	start := now.Add(1 * time.Hour)
	end := now.Add(24 * time.Hour)
	deadline := now.Add(12 * time.Hour)
	itemStart := now.Add(2 * time.Hour)
	itemEnd := now.Add(3 * time.Hour)

	ev := &event.Event{
		ID:                   "e1",
		Title:                "Test Event",
		Description:          "A test event",
		CoverImage:           "http://cover",
		Status:               event.EventStatusActive,
		StartTime:            start,
		EndTime:              end,
		RegistrationDeadline: deadline,
		Location:             "Taipei",
		CreatorID:            "c1",
		ManagerIDs:           []string{"m1"},
		PaymentMethods:       []string{"cash", "transfer"},
		Items: []*event.EventItem{
			{ID: "ei1", EventID: "e1", Name: "Item 1", Price: 100, MinParticipants: 1, MaxParticipants: 10, StartTime: &itemStart, EndTime: &itemEnd, AllowMultiple: true},
		},
		Discounts: []*event.DiscountRule{
			{MinQuantity: 3, MinDistinctItems: 2, DiscountAmount: 50},
		},
		AllowException: true,
	}

	m := FromDomainEvent(ev)
	assert.Equal(t, ev.ID, m.ID)
	assert.Equal(t, ev.Title, m.Title)
	assert.Equal(t, int(ev.Status), m.Status)
	assert.Equal(t, ev.Location, m.Location)
	assert.Equal(t, ev.AllowException, m.AllowException)
	assert.Len(t, m.Managers, 1)
	assert.Len(t, m.Items, 1)
	assert.Len(t, m.Discounts, 1)
	assert.Equal(t, []string{"cash", "transfer"}, []string(m.PaymentMethods))

	converted := m.ToDomain()
	assert.Equal(t, ev.ID, converted.ID)
	assert.Equal(t, ev.Title, converted.Title)
	assert.Equal(t, ev.Status, converted.Status)
	assert.Equal(t, ev.Location, converted.Location)
	assert.Equal(t, ev.AllowException, converted.AllowException)
	assert.Len(t, converted.Items, 1)
	assert.Len(t, converted.Discounts, 1)
}

func TestDiscountRuleModel_Conversion(t *testing.T) {
	dr := &event.DiscountRule{
		MinQuantity:      5,
		MinDistinctItems: 3,
		DiscountAmount:   200,
	}

	m := FromDomainDiscountRule(dr)
	assert.NotEmpty(t, m.ID) // UUID generated
	assert.Equal(t, dr.MinQuantity, m.MinQuantity)
	assert.Equal(t, dr.MinDistinctItems, m.MinDistinctItems)
	assert.Equal(t, dr.DiscountAmount, m.DiscountAmount)

	converted := m.ToDomain()
	assert.Equal(t, dr.MinQuantity, converted.MinQuantity)
	assert.Equal(t, dr.DiscountAmount, converted.DiscountAmount)
}

func TestEventItemModel_Conversion(t *testing.T) {
	start := time.Now()
	end := start.Add(2 * time.Hour)
	item := &event.EventItem{
		ID:              "ei1",
		EventID:         "e1",
		Name:            "Workshop",
		Price:           500,
		MinParticipants: 5,
		MaxParticipants: 20,
		StartTime:       &start,
		EndTime:         &end,
		AllowMultiple:   true,
	}

	m := FromDomainEventItem(item)
	assert.Equal(t, item.ID, m.ID)
	assert.Equal(t, item.EventID, m.EventID)
	assert.Equal(t, item.Name, m.Name)
	assert.Equal(t, item.Price, m.Price)
	assert.Equal(t, item.AllowMultiple, m.AllowMultiple)

	converted := m.ToDomain()
	assert.Equal(t, item.ID, converted.ID)
	assert.Equal(t, item.Name, converted.Name)
	assert.Equal(t, item.Price, converted.Price)
	assert.Equal(t, item.AllowMultiple, converted.AllowMultiple)
	assert.NotNil(t, converted.StartTime)
	assert.NotNil(t, converted.EndTime)
}

func TestRegistrationModel_Conversion(t *testing.T) {
	reg := &event.Registration{
		ID:              "r1",
		EventID:         "e1",
		UserID:          "u1",
		Status:          event.RegistrationStatusConfirmed,
		PaymentStatus:   event.PaymentStatusPaid,
		ContactInfo:     "John Doe",
		Notes:           "Vegetarian",
		TotalAmount:     1000,
		DiscountApplied: 100,
		SelectedItems: []*event.RegistrationItem{
			{EventItemID: "ei1", Quantity: 2},
		},
	}

	m := FromDomainRegistration(reg)
	assert.Equal(t, reg.ID, m.ID)
	assert.Equal(t, int(reg.Status), m.Status)
	assert.Equal(t, int(reg.PaymentStatus), m.PaymentStatus)
	assert.Len(t, m.SelectedItems, 1)
	assert.NotEmpty(t, m.SelectedItems[0].ID) // UUID generated

	converted := m.ToDomain()
	assert.Equal(t, reg.ID, converted.ID)
	assert.Equal(t, reg.Status, converted.Status)
	assert.Equal(t, reg.PaymentStatus, converted.PaymentStatus)
	assert.Equal(t, reg.ContactInfo, converted.ContactInfo)
	assert.Equal(t, reg.TotalAmount, converted.TotalAmount)
	assert.Equal(t, reg.DiscountApplied, converted.DiscountApplied)
	assert.Len(t, converted.SelectedItems, 1)
	assert.Equal(t, "ei1", converted.SelectedItems[0].EventItemID)
}

func TestRegistrationModel_WithUser(t *testing.T) {
	now := time.Now()
	reg := &Registration{
		ID:      "r1",
		EventID: "e1",
		UserID:  "u1",
		Status:  int(event.RegistrationStatusPending),
		User:    &User{ID: "u1", DisplayName: "Alice", CreatedAt: now},
	}
	converted := reg.ToDomain()
	assert.NotNil(t, converted.User)
	assert.Equal(t, "Alice", converted.User.DisplayName)
}

func TestUserModel_ToDomainValid_Nil(t *testing.T) {
	var u *User
	assert.Nil(t, u.ToDomainValid())
}

func TestPaymentModel_RoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	confirmed := at.Add(time.Hour)
	transfer := &payment.Record{
		ID: "p1", OrderID: "o1", Method: payment.MethodTransfer, AccountLast5: "01234", Amount: 500,
		PaidAt: at, Status: payment.RecordConfirmed, ConfirmedAt: &confirmed, ConfirmedBy: "m1",
		RecordedBy: "u1", CreatedAt: at,
	}
	m := FromDomainPayment(transfer)
	require.NotNil(t, m.OrderID)
	assert.Nil(t, m.RegistrationID, "empty stored as NULL")
	assert.Nil(t, m.RejectReason)
	assert.Equal(t, transfer, m.ToDomain())

	cash := &payment.Record{
		ID: "p2", RegistrationID: "r1", Method: payment.MethodCash, Amount: -30, PaidAt: at,
		Status: payment.RecordRejected, RejectReason: "no such transfer", RecordedBy: "m1", CreatedAt: at,
	}
	m = FromDomainPayment(cash)
	assert.Nil(t, m.OrderID)
	assert.Nil(t, m.AccountLast5)
	assert.Nil(t, m.ConfirmedBy)
	assert.Equal(t, cash, m.ToDomain())
}
