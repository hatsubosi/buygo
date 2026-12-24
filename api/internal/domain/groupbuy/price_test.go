package groupbuy_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

func TestConvertPrice(t *testing.T) {

	tests := []struct {
		name     string
		original string
		rate     string
		rounding groupbuy.RoundingConfig
		expected int64
	}{
		// Zero cases
		{"zero original", "0", "0.25", groupbuy.RoundingConfig{}, 0},
		{"zero rate", "100", "0", groupbuy.RoundingConfig{}, 0},

		// Unspecified rounding → floor to ones
		{"unspecified rounding floors to ones", "100", "0.23", groupbuy.RoundingConfig{}, 23},

		// Floor rounding (method=1)
		{"floor ones 100*0.23=23", "100", "0.23", groupbuy.RoundingConfig{Method: 1, Digit: 0}, 23},
		{"floor ones 199*0.23=45.77→45", "199", "0.23", groupbuy.RoundingConfig{Method: 1, Digit: 0}, 45},
		{"floor tens 199*0.23=45.77→40", "199", "0.23", groupbuy.RoundingConfig{Method: 1, Digit: 1}, 40},
		{"floor hundreds 5000*0.23=1150→1100", "5000", "0.23", groupbuy.RoundingConfig{Method: 1, Digit: 2}, 1100},

		// Ceil rounding (method=2)
		{"ceil ones 100*0.23=23→23", "100", "0.23", groupbuy.RoundingConfig{Method: 2, Digit: 0}, 23},
		{"ceil ones 199*0.23=45.77→46", "199", "0.23", groupbuy.RoundingConfig{Method: 2, Digit: 0}, 46},
		{"ceil tens 199*0.23=45.77→50", "199", "0.23", groupbuy.RoundingConfig{Method: 2, Digit: 1}, 50},

		// Round rounding (method=3)
		{"round ones 199*0.23=45.77→46", "199", "0.23", groupbuy.RoundingConfig{Method: 3, Digit: 0}, 46},
		{"round ones 100*0.22=22→22", "100", "0.22", groupbuy.RoundingConfig{Method: 3, Digit: 0}, 22},
		{"round tens 199*0.23=45.77→50", "199", "0.23", groupbuy.RoundingConfig{Method: 3, Digit: 1}, 50},
		{"round tens 120*0.23=27.6→30", "120", "0.23", groupbuy.RoundingConfig{Method: 3, Digit: 1}, 30},
		{"round tens 110*0.23=25.3→30", "110", "0.23", groupbuy.RoundingConfig{Method: 3, Digit: 1}, 30},

		// Large values
		{"large value floor", "100000", "0.25", groupbuy.RoundingConfig{Method: 1, Digit: 0}, 25000},
		{"large value ceil hundreds", "100001", "0.25", groupbuy.RoundingConfig{Method: 2, Digit: 2}, 25100},

		// Rate > 1 (e.g. JPY → TWD where TWD is more expensive)
		{"rate greater than 1", "100", "4.5", groupbuy.RoundingConfig{Method: 1, Digit: 0}, 450},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := groupbuy.ConvertPrice(decimal.RequireFromString(tt.original), decimal.RequireFromString(tt.rate), tt.rounding)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestProductReprice_SpecsUseOwnPriceOrTheProducts(t *testing.T) {
	own := decimal.RequireFromString("2000")
	p := &groupbuy.Product{
		PriceOriginal: decimal.RequireFromString("1000"),
		Specs: []*groupbuy.ProductSpec{
			{Name: "150ml"},
			{Name: "300ml", PriceOriginal: &own},
		},
	}
	rounding := &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}

	p.Reprice(decimal.RequireFromString("0.213"), rounding, nil, groupbuy.ProxyFee{})

	assert.Equal(t, int64(220), p.PriceFinal, "1000 × 0.213 = 213, up to tens")
	assert.Equal(t, int64(220), p.Specs[0].PriceFinal, "no own price: the product's")
	assert.Equal(t, int64(430), p.Specs[1].PriceFinal, "2000 × 0.213 = 426, up to tens")
}

func TestProductReprice_SpecsFollowTheProductsOverride(t *testing.T) {
	own := decimal.RequireFromString("2000")
	rate := decimal.RequireFromString("0.2")
	p := &groupbuy.Product{
		PriceOriginal: decimal.RequireFromString("1000"),
		ExchangeRate:  &rate,
		Rounding:      &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 0},
		Specs:         []*groupbuy.ProductSpec{{Name: "300ml", PriceOriginal: &own}},
	}

	p.Reprice(decimal.RequireFromString("0.3"), &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 2}, nil, groupbuy.ProxyFee{})

	assert.Equal(t, int64(200), p.PriceFinal)
	assert.Equal(t, int64(400), p.Specs[0].PriceFinal, "the product's rate and rounding, not the group buy's")
}
