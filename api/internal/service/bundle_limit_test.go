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

// capShop is a shop whose box comes to 12 × 220,000 = 2,640,000 when one
// person ends up with all of it, with ordinary products of 990,000,000,
// 7,360,000 and 1: with the first two and a whole box, an order is exactly
// at the limit of 1,000,000,000.
func capShop(t *testing.T) (sh *boxShop, atLimit []service.DesiredQuantity, one *groupbuy.ProductSpec) {
	t.Helper()
	sh = addBox(t, newShop(t), func(in *service.ProductInput) {
		in.PriceOriginal = "10560000"
		in.Specs = []service.SpecInput{
			{Name: "A", PriceOriginal: "880000", BundleQuantity: intp(6)},
			{Name: "B", PriceOriginal: "880000", BundleQuantity: intp(6)},
		}
	})
	spec := func(name, original string) *groupbuy.ProductSpec {
		p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: name, PriceOriginal: original})
		require.NoError(t, err)
		return p.Specs[0]
	}
	atLimit = []service.DesiredQuantity{want(spec("big", "3960000000"), 1), want(spec("rest", "29440000"), 1)}
	return sh, atLimit, spec("one", "4")
}

func requireOverCap(t *testing.T, err error) {
	t.Helper()
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Contains(t, err.Error(), "1,000,000,000")
}

func TestRule_BD14_AppointmentWithinOrderCap(t *testing.T) {
	sh, atLimit, one := capShop(t)
	fits, fitsCtx := sh.buyer(t)
	sh.save(t, fitsCtx, sh.order(atLimit...))
	_, err := sh.appoint(fits.ID)
	require.NoError(t, err, "exactly at the limit")

	over, overCtx := sh.buyer(t)
	sh.save(t, overCtx, sh.order(append(atLimit, want(one, 1))...))
	before := sh.snapshot(t)
	_, err = sh.appoint(over.ID)
	requireOverCap(t, err)
	assert.Equal(t, before, sh.snapshot(t))
}

func TestRule_BD14_AdjustWithinOrderCap(t *testing.T) {
	sh, atLimit, one := capShop(t)
	u, _ := sh.buyer(t)
	_, err := sh.appoint(u.ID)
	require.NoError(t, err)
	adjust := func(items ...service.DesiredQuantity) error {
		_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: u.ID, Items: items})
		return err
	}
	require.NoError(t, adjust(atLimit...), "exactly at the limit")
	before := sh.snapshot(t)
	requireOverCap(t, adjust(want(one, 1)))
	assert.Equal(t, before, sh.snapshot(t))
}

func TestRule_BD14_AcceptedProposalWithinOrderCap(t *testing.T) {
	sh, atLimit, _ := capShop(t)
	sh.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, sh.gb.ID)
	u, ctx := sh.buyer(t)
	_, err := sh.appoint(u.ID)
	require.NoError(t, err)
	sh.save(t, ctx, sh.order(atLimit...))
	// One dollar less of the second product leaves room for one proposal of 1.
	sh.exec(t, `UPDATE order_items SET unit_price = unit_price - 1 WHERE unit_price = 7360000`)
	propose := func() *groupbuy.Proposal {
		return sh.mustPropose(t, ctx, func(in *service.ProposeInput) {
			in.Proposal.PriceOriginal, in.Proposal.Quantity = "4", 1
		})
	}
	sh.accept(t, propose())
	p := propose()
	before := sh.snapshot(t)
	_, _, err = sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
	requireOverCap(t, err)
	assert.Equal(t, before, sh.snapshot(t))
}
