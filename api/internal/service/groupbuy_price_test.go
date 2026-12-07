package service_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestRule_PR02_PriceConversionIsExactDecimal(t *testing.T) {
	floor := groupbuy.RoundingMethodFloor
	ceil := groupbuy.RoundingMethodCeil
	round := groupbuy.RoundingMethodRound

	cases := []struct {
		name     string
		original string
		rate     string
		method   groupbuy.RoundingMethod
		digit    int
		want     int64
	}{
		// A-2: the numbers floating point gets wrong.
		{"100 x 0.29 floor", "100", "0.29", floor, 0, 29},
		{"100 x 0.07 ceil", "100", "0.07", ceil, 0, 7},
		{"100 x 0.57 floor", "100", "0.57", floor, 0, 57},
		{"50 x 0.14 ceil", "50", "0.14", ceil, 0, 7},
		// A-2: rounding to tens.
		{"1458 x 0.26 ceil tens", "1458", "0.26", ceil, 1, 380},
		{"1458 x 0.26 round tens", "1458", "0.26", round, 1, 380},
		{"1458 x 0.26 floor tens", "1458", "0.26", floor, 1, 370},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := groupbuy.ConvertPrice(decimal.RequireFromString(c.original), decimal.RequireFromString(c.rate), groupbuy.RoundingConfig{Method: c.method, Digit: c.digit})
			assert.Equal(t, c.want, got)
		})
	}
}

// priceSetup creates an organizer and a JPY group buy at rate 0.23, rounded
// up to whole dollars, with three products of 300 yen: one inheriting
// everything, one overriding the rate (0.25), one overriding the rounding
// (down to tens).
func priceSetup(t *testing.T) (*gorm.DB, *service.GroupBuyService, *groupbuy.GroupBuy, func(name string) *groupbuy.Product, *user.User) {
	t.Helper()
	db := pgtest.New(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), time.Now)
	org := fixtures.User(t, db, "organizer", user.RoleOrganizer)
	ctx := fixtures.AuthContext(org)

	created, err := svc.CreateGroupBuy(ctx, snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
	require.NoError(t, err)
	gb := created.GroupBuy
	_, err = svc.AddProduct(ctx, gb.ID, "inherits", dec("300"), nil, nil)
	require.NoError(t, err)
	_, err = svc.AddProduct(ctx, gb.ID, "own rate", dec("300"), ptr(dec("0.25")), nil)
	require.NoError(t, err)
	// Product editing with a rounding override is work item 2-6: set it in
	// SQL, then let a settings save reprice every product.
	ownRounding, err := svc.AddProduct(ctx, gb.ID, "own rounding", dec("300"), nil, nil)
	require.NoError(t, err)
	require.NoError(t, db.Exec(`UPDATE products SET rounding_method = 'floor', rounding_digit = 1 WHERE id = ?`, ownRounding.ID).Error)
	_, _, err = svc.UpdateGroupBuy(ctx, gb.ID, snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
	require.NoError(t, err)

	product := func(name string) *groupbuy.Product {
		t.Helper()
		got, err := svc.GetGroupBuy(ctx, gb.ID)
		require.NoError(t, err)
		for _, p := range got.GroupBuy.Products {
			if p.Name == name {
				return p
			}
		}
		t.Fatalf("no product %q", name)
		return nil
	}
	return db, svc, gb, product, org
}

func TestRule_PR03_ProductOverridesRateAndRounding(t *testing.T) {
	_, _, _, product, _ := priceSetup(t)

	// 300 x 0.23 = 69, rounded up = 69.
	assert.Equal(t, int64(69), product("inherits").PriceFinal)
	// 300 x 0.25 = 75 with the group buy's rounding.
	assert.Equal(t, int64(75), product("own rate").PriceFinal)
	// 300 x 0.23 = 69, rounded down to tens = 60.
	assert.Equal(t, int64(60), product("own rounding").PriceFinal)

	// What a product does not override stays "inherited", not a copy.
	assert.Nil(t, product("inherits").Rounding, "rounding is inherited")
	assert.Nil(t, product("own rate").Rounding, "rounding is inherited")
	assert.Nil(t, product("own rounding").ExchangeRate, "rate is inherited")
}

func TestRule_PR04_RateChangeRecomputesProductsNotOrders(t *testing.T) {
	db, svc, gb, product, org := priceSetup(t)
	ctx := fixtures.AuthContext(org)

	// An order bought "inherits" at 69 before the changes.
	buyer := fixtures.User(t, db, "buyer", user.RoleUser)
	orderID := fixtures.Order(t, db, "order-1", gb.ID, buyer.ID, fixtures.OrderLine{ProductID: product("inherits").ID, Quantity: 2})
	require.NoError(t, db.Exec(`UPDATE order_items SET price = 69 WHERE order_id = ?`, orderID).Error)

	// Rate 0.23 -> 0.3; the products are not sent again.
	_, repriced, err := svc.UpdateGroupBuy(ctx, gb.ID, snackSettings("0.3", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
	require.NoError(t, err)
	var names []string
	for _, p := range repriced {
		names = append(names, p.Name)
	}
	assert.ElementsMatch(t, []string{"inherits", "own rounding"}, names, "the products whose price changed")

	assert.Equal(t, int64(90), product("inherits").PriceFinal, "300 x 0.3 = 90")
	assert.Equal(t, int64(75), product("own rate").PriceFinal, "keeps its own rate")
	assert.Equal(t, int64(90), product("own rounding").PriceFinal, "300 x 0.3 = 90, down to tens = 90")

	// Rounding ceil/ones -> floor/hundreds.
	_, _, err = svc.UpdateGroupBuy(ctx, gb.ID, snackSettings("0.3", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 2}))
	require.NoError(t, err)

	assert.Equal(t, int64(0), product("inherits").PriceFinal, "90 down to hundreds = 0")
	assert.Equal(t, int64(0), product("own rate").PriceFinal, "75 down to hundreds = 0")
	assert.Equal(t, int64(90), product("own rounding").PriceFinal, "keeps its own rounding")

	var unitPrice int64
	require.NoError(t, db.Raw(`SELECT price FROM order_items WHERE order_id = ?`, orderID).Scan(&unitPrice).Error)
	assert.Equal(t, int64(69), unitPrice, "an order item keeps the unit price it was bought at")
}

// snackSettings is the whole settings input of priceSetup's group buy.
func snackSettings(rate string, rounding groupbuy.RoundingConfig) service.GroupBuySettingsInput {
	return service.GroupBuySettingsInput{
		Title: "Snacks", SourceCurrency: "JPY", ExchangeRate: rate, Rounding: &rounding,
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtOrder, PaymentTiming: groupbuy.PaymentTimingAtOrder,
	}
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func ptr[T any](v T) *T { return &v }
