package service_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// opened writes n opened bundles of the product, owned by the organizer.
func (e *lcEnv) opened(t *testing.T, productID string, numbers ...int) []string {
	t.Helper()
	var ids []string
	for _, n := range numbers {
		id := uuid.NewString()
		require.NoError(t, e.db.Exec(`INSERT INTO bundles (id, product_id, number, owner_id, self_opened, created_at)
			VALUES (?, ?, ?, ?, false, ?)`, id, productID, n, e.org.ID, e.clk.Now()).Error)
		ids = append(ids, id)
	}
	return ids
}

// Once a product has a bundle, what one bundle holds is frozen; its name,
// prices, limits, opening and count of bundles still change.
func TestRule_BD04_PiecesFrozenOnceOpened(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	p := e.addProduct(t, gbID, bundleBox())
	e.opened(t, p.ID, 1)
	before := e.bundleRow(t, p.ID)

	for name, change := range map[string]func(*service.ProductInput){
		"a piece gone": func(in *service.ProductInput) { in.PriceOriginal, in.Specs = "2000", in.Specs[:1] },
		"a piece more": func(in *service.ProductInput) {
			in.PriceOriginal = "2600"
			in.Specs = append(in.Specs, service.SpecInput{Name: "C", PriceOriginal: "100", BundleQuantity: intp(1)})
		},
		"a count":          func(in *service.ProductInput) { in.PriceOriginal, in.Specs[0].BundleQuantity = "3500", intp(3) },
		"a piece replaced": func(in *service.ProductInput) { in.Specs[1].ID = "" },
	} {
		in := bundleInputs(p)
		change(&in)
		_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, in, nil)
		require.ErrorIs(t, err, domainerr.ErrFailedPrecondition, name)
		assert.Contains(t, err.Error(), "子項目", name)
	}
	assert.Equal(t, before, e.bundleRow(t, p.ID))

	in := bundleInputs(p)
	in.Name, in.PriceOriginal = "新盒玩", "2800"
	in.Specs[0].Name, in.Specs[0].PriceOriginal, in.Specs[0].PerPersonLimit = "甲", "1100", intp(2)
	in.Specs[1].PriceOriginal = "600"
	in.Bundle = &service.BundleInput{Opening: groupbuy.BundleOpeningManagers, MaxBundles: 9}
	_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, in, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"managers/9 甲×2@1100.00", "managers/9 B×1@600.00"}, e.bundleRow(t, p.ID))
}

// The count of bundles cannot go below the bundles that are alive; a failed
// one holds no place.
func TestRule_BD05_MaxNotBelowOpened_LiveBundles(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	p := e.addProduct(t, gbID, bundleBox())
	ids := e.opened(t, p.ID, 1, 2, 3)
	require.NoError(t, e.db.Exec(`UPDATE bundles SET failed_at = now() WHERE id = ?`, ids[2]).Error)

	max := func(n int) error {
		in := bundleInputs(p)
		in.Bundle.MaxBundles = n
		_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, in, nil)
		return err
	}
	err := max(1)
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "2")
	assert.Equal(t, 4, e.product(t, gbID, p.ID).BundleMax)
	require.NoError(t, max(2))
}

// A product with a bundle, failed or not and with or without lines, is not
// deleted, nor its group buy, and the group buy's pricing mode and source
// currency stay.
func TestRule_BD06_OpenedBundleBlocksDeleteAndRepricingMode(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	p := e.addProduct(t, gbID, bundleBox())
	ids := e.opened(t, p.ID, 1)
	require.NoError(t, e.db.Exec(`UPDATE bundles SET failed_at = now() WHERE id = ?`, ids[0]).Error)

	err := e.svc.DeleteProduct(e.orgCtx, p.ID)
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "套組")
	err = e.svc.DeleteGroupBuy(e.orgCtx, gbID)
	require.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "團購開過套組，不能刪除；請改用封存")
	for name, change := range map[string]func(*service.GroupBuySettingsInput){
		"pricing mode":    func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder },
		"source currency": func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "USD" },
	} {
		_, _, err := e.update(gbID, change)
		require.ErrorIs(t, err, domainerr.ErrFailedPrecondition, name)
		assert.Contains(t, err.Error(), "套組", name)
	}
	assert.Equal(t, groupbuy.PricingModePerItem, e.snapshot(t, gbID).PricingMode)
	assert.Equal(t, "JPY", e.snapshot(t, gbID).SourceCurrency)
	// Another setting still changes.
	_, _, err = e.update(gbID, func(in *service.GroupBuySettingsInput) { in.Title = "改名" })
	require.NoError(t, err)

	// Without a bundle all three work again.
	require.NoError(t, e.db.Exec(`DELETE FROM bundles`).Error)
	_, _, err = e.update(gbID, func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "USD" })
	require.NoError(t, err)
	require.NoError(t, e.svc.DeleteProduct(e.orgCtx, p.ID))
	require.NoError(t, e.svc.DeleteGroupBuy(e.orgCtx, gbID))
}
