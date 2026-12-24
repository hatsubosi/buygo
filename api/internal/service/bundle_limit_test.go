package service_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// The price of one bundle, the pieces at their counts, stays within the
// largest amount like a product's own price (BD-07): on adding, updating and
// every change of a rate. Here every price alone fits
// (a piece is 20,000, the box 990,100,000) and only the sum of the rounded
// pieces, 1,980,000,000, does not.
func TestRule_BD07_BundlePriceWithinTheLargestAmount(t *testing.T) {
	sh := newShop(t)
	thousands := groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 4}
	settings := func(rate string) service.GroupBuySettingsInput {
		return shopSettings(withRate(rate, thousands))
	}
	huge := pieces(99, "10001", "990099000")
	for i := range huge.Specs {
		huge.Specs[i].BundleQuantity = intp(1000)
	}
	update := func(rate string) error {
		_, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, settings(rate))
		return err
	}
	tooMuch := func(err error) {
		t.Helper()
		require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
		assert.Contains(t, err.Error(), "1,000,000,000")
	}
	require.NoError(t, update("1"))
	_, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, huge)
	tooMuch(err)
	// At half the rate the box is 990,000,000.
	require.NoError(t, update("0.5"))
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, huge)
	require.NoError(t, err)
	total, _ := p.BundlePrice()
	assert.EqualValues(t, 990_000_000, total)
	tooMuch(update("1"))
	_, _, err = sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, "1")
	tooMuch(err)
	own := bundleInputs(p)
	own.ExchangeRate = "1"
	_, err = sh.svc.UpdateProduct(sh.orgCtx, p.ID, own, nil)
	tooMuch(err)
}

// What is refused about a bundle product's pieces calls them 子項目, never
// 規格, the word of an ordinary product's variants.
func TestBundleRefusalsSayPiece(t *testing.T) {
	sh := newShop(t)
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, bundleBox())
	require.NoError(t, err)
	says := func(err error) {
		t.Helper()
		require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
		assert.Contains(t, err.Error(), "子項目")
		assert.NotContains(t, err.Error(), "規格")
	}
	for _, change := range []func(*service.ProductInput){
		func(in *service.ProductInput) { in.Specs[1].Name = "A" },
		func(in *service.ProductInput) { in.Specs[1].Name = strings.Repeat("長", 201) },
	} {
		_, err = sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, bundleBox(change))
		says(err)
	}
	twice := bundleInputs(p)
	twice.Specs[1].ID = twice.Specs[0].ID
	_, err = sh.svc.UpdateProduct(sh.orgCtx, p.ID, twice, nil)
	says(err)

	// An ordinary product still has 規格.
	ordinary := matcha()
	ordinary.Specs = []service.SpecInput{{Name: "A"}, {Name: "A"}}
	_, err = sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, ordinary)
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Contains(t, err.Error(), "規格名稱「A」重複")
}
