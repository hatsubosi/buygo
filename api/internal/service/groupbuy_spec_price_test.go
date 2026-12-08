package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// specPriceRate sets the group buy to 0.213, rounded up to tens.
func specPriceRate(in *service.GroupBuySettingsInput) {
	in.ExchangeRate = "0.213"
	in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}
}

// lotion is a 1000-yen product whose 300ml spec costs 2000 yen.
func lotion() service.ProductInput {
	return service.ProductInput{Name: "化妝水", PriceOriginal: "1000", Specs: []service.SpecInput{
		{Name: "150ml"},
		{Name: "300ml", PriceOriginal: "2000"},
	}}
}

func TestRule_PR13_SpecOverridesPrice(t *testing.T) {
	e := newGBEnv(t)

	t.Run("a spec converts its own price, the others the product's", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		_, err := e.svc.AddProduct(e.orgCtx, id, lotion())
		require.NoError(t, err)

		p := e.snapshot(t, id).Products[0]
		assert.EqualValues(t, 220, p.PriceFinal, "1000 × 0.213 = 213, up to tens")
		small, big := specByName(t, p, "150ml"), specByName(t, p, "300ml")
		assert.Nil(t, small.PriceOriginal, "no own price is stored as none, not a copy")
		assert.EqualValues(t, 220, small.PriceFinal)
		require.NotNil(t, big.PriceOriginal)
		assert.Equal(t, "2000", big.PriceOriginal.String())
		assert.EqualValues(t, 430, big.PriceFinal, "2000 × 0.213 = 426, up to tens")
	})

	t.Run("a spec follows the product's own rate and rounding", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		in := lotion()
		in.ExchangeRate = "0.2"
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor}
		_, err := e.svc.AddProduct(e.orgCtx, id, in)
		require.NoError(t, err)

		p := e.snapshot(t, id).Products[0]
		assert.EqualValues(t, 200, specByName(t, p, "150ml").PriceFinal)
		assert.EqualValues(t, 400, specByName(t, p, "300ml").PriceFinal)
	})

	t.Run("the default spec cannot have its own price", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		_, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "x", PriceOriginal: "100",
			Specs: []service.SpecInput{{Name: "", PriceOriginal: "200"}}})
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
	})

	t.Run("a spec price is parsed like any price, and the batch names it", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		in := lotion()
		in.Specs[1].PriceOriginal = "1,000"
		res, err := e.svc.BatchAddProducts(e.orgCtx, id, []service.ProductInput{in}, true)
		require.NoError(t, err)
		require.Len(t, res.Errors, 1)
		assert.Equal(t, 1, res.Errors[0].SpecIndex)
		assert.Equal(t, "price_original", res.Errors[0].Field)

		res, err = e.svc.BatchAddProducts(e.orgCtx, id, []service.ProductInput{lotion()}, true)
		require.NoError(t, err)
		require.Empty(t, res.Errors)
		assert.EqualValues(t, 430, specByName(t, res.Products[0], "300ml").PriceFinal, "the dry run shows spec prices")
	})

	t.Run("updating a product sets, changes and clears spec prices", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		added, err := e.svc.AddProduct(e.orgCtx, id, lotion())
		require.NoError(t, err)

		in := lotion()
		in.Specs[0].ID = specByName(t, added, "150ml").ID
		in.Specs[0].PriceOriginal = "500"
		in.Specs[1].ID = specByName(t, added, "300ml").ID
		in.Specs[1].PriceOriginal = ""
		_, err = e.svc.UpdateProduct(e.orgCtx, added.ID, in, nil)
		require.NoError(t, err)

		p := e.snapshot(t, id).Products[0]
		assert.EqualValues(t, 110, specByName(t, p, "150ml").PriceFinal, "500 × 0.213 = 106.5, up to tens")
		assert.Nil(t, specByName(t, p, "300ml").PriceOriginal)
		assert.EqualValues(t, 220, specByName(t, p, "300ml").PriceFinal, "back to the product's")
	})

	t.Run("a rate change reprices the specs too (PR-04)", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		_, err := e.svc.AddProduct(e.orgCtx, id, lotion())
		require.NoError(t, err)

		_, repriced, err := e.update(id, func(in *service.GroupBuySettingsInput) {
			specPriceRate(in)
			in.ExchangeRate = "0.3"
		})
		require.NoError(t, err)
		require.Len(t, repriced, 1)

		p := e.snapshot(t, id).Products[0]
		assert.EqualValues(t, 300, specByName(t, p, "150ml").PriceFinal)
		assert.EqualValues(t, 600, specByName(t, p, "300ml").PriceFinal)
	})

	t.Run("a product counts as repriced when only a spec's price changed", func(t *testing.T) {
		id := e.create(t, specPriceRate)
		in := service.ProductInput{Name: "x", PriceOriginal: "0", Specs: []service.SpecInput{
			{Name: "a"}, {Name: "b", PriceOriginal: "1000"},
		}}
		_, err := e.svc.AddProduct(e.orgCtx, id, in)
		require.NoError(t, err)

		_, repriced, err := e.update(id, func(in *service.GroupBuySettingsInput) {
			specPriceRate(in)
			in.ExchangeRate = "0.3"
		})
		require.NoError(t, err)
		assert.Len(t, repriced, 1, "the product stays 0, its spec b goes 220 → 300")
	})

	t.Run("whole-order group buys may price specs too", func(t *testing.T) {
		id := e.create(t, func(in *service.GroupBuySettingsInput) {
			specPriceRate(in)
			in.PricingMode = groupbuy.PricingModeWholeOrder
		})
		_, err := e.svc.AddProduct(e.orgCtx, id, lotion())
		require.NoError(t, err)
		p := e.snapshot(t, id).Products[0]
		require.NotNil(t, specByName(t, p, "300ml").PriceOriginal)
	})
}
