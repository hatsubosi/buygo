package service_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func batchOf(names ...string) []service.ProductInput {
	var out []service.ProductInput
	for _, n := range names {
		out = append(out, service.ProductInput{Name: n, PriceOriginal: "300"})
	}
	return out
}

// errAt finds the error of an item with the given spec index and field.
func errAt(errs []service.BatchItemError, product, spec int, field string) *service.BatchItemError {
	for i := range errs {
		if errs[i].ProductIndex == product && errs[i].SpecIndex == spec && errs[i].Field == field {
			return &errs[i]
		}
	}
	return nil
}

func TestRule_PR08_BatchAddIsAllOrNothingWithDryRun(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	wholeOrder := e.create(t, func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder })
	count := func(gbID string) int { return len(e.snapshot(t, gbID).Products) }

	t.Run("one bad item among good ones: nothing is written, with or without dry run", func(t *testing.T) {
		items := batchOf("a", "b", "c")
		items[1].PriceOriginal = "1.234567"
		for _, dry := range []bool{false, true} {
			res, err := e.svc.BatchAddProducts(e.orgCtx, id, items, dry)
			require.NoError(t, err)
			assert.False(t, res.Written)
			assert.Empty(t, res.Products)
			require.Len(t, res.Errors, 1)
			assert.Equal(t, service.BatchItemError{ProductIndex: 1, SpecIndex: -1, Field: "price_original", Message: res.Errors[0].Message}, res.Errors[0])
			assert.NotEmpty(t, res.Errors[0].Message)
			assert.Zero(t, count(id))
		}
	})

	t.Run("a price left out is said to be required, one that is no number keeps its own sentence", func(t *testing.T) {
		items := batchOf("a", "b", "c")
		items[0].PriceOriginal = ""
		items[2].PriceOriginal = "¥300"
		res, err := e.svc.BatchAddProducts(e.orgCtx, id, items, true)
		require.NoError(t, err)
		assert.False(t, res.Written)
		require.Len(t, res.Errors, 2)
		assert.Equal(t, service.BatchItemError{ProductIndex: 0, SpecIndex: -1, Field: "price_original", Message: "price_original 必填"}, res.Errors[0])
		assert.Equal(t, service.BatchItemError{ProductIndex: 2, SpecIndex: -1, Field: "price_original", Message: "price_original 必須是數字，最多 10 位整數、2 位小數"}, res.Errors[1])
		assert.Zero(t, count(id))
	})

	t.Run("dry run writes nothing but returns the computed prices", func(t *testing.T) {
		items := batchOf("a", "b")
		items[1].ExchangeRate = "0.5"
		res, err := e.svc.BatchAddProducts(e.orgCtx, id, items, true)
		require.NoError(t, err)
		assert.False(t, res.Written)
		assert.Empty(t, res.Errors)
		require.Len(t, res.Products, 2)
		assert.EqualValues(t, 69, res.Products[0].PriceFinal, "300 × the group buy's 0.23, rounded up")
		assert.EqualValues(t, 150, res.Products[1].PriceFinal, "300 × its own 0.5")
		assert.Zero(t, count(id))
	})

	t.Run("errors in several items are all reported, with spec indexes", func(t *testing.T) {
		items := []service.ProductInput{
			{Name: "", PriceOriginal: "abc", SourceURL: "http://insecure.example.jp/x"},
			{Name: "ok", PriceOriginal: "10"},
			{Name: "spec", PriceOriginal: "10", Specs: []service.SpecInput{
				{Name: "紅", MaxQuantity: intp(-1)},
				{Name: "紅", PerPersonLimit: intp(0), SourceURL: "ftp://x.example.jp"},
				{Name: ""},
				{Name: "藍", ID: "not-a-uuid"},
			}},
			{Name: "key", PriceOriginal: "10", ImageKey: "bad-key"},
		}
		res, err := e.svc.BatchAddProducts(e.orgCtx, id, items, false)
		require.NoError(t, err)
		assert.False(t, res.Written)
		for _, want := range []struct {
			product, spec int
			field         string
		}{
			{0, -1, "name"}, {0, -1, "price_original"}, {0, -1, "source_url"},
			{2, 0, "max_quantity"}, {2, 1, "name"}, {2, 1, "per_person_limit"}, {2, 1, "source_url"},
			{2, 2, "name"}, {2, 3, "id"}, {3, -1, "image_key"},
		} {
			assert.NotNil(t, errAt(res.Errors, want.product, want.spec, want.field), "%+v", want)
		}
		assert.Nil(t, errAt(res.Errors, 1, -1, "name"), "the good item has no error")
		for _, er := range res.Errors {
			assert.NotEqual(t, 1, er.ProductIndex)
		}
		assert.Zero(t, count(id))
	})

	t.Run("PR-11: a rate or rounding of its own in a whole-order group buy", func(t *testing.T) {
		items := batchOf("a", "b", "c")
		items[0].ExchangeRate = "0.2"
		items[2].Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor}
		res, err := e.svc.BatchAddProducts(e.orgCtx, wholeOrder, items, false)
		require.NoError(t, err)
		assert.NotNil(t, errAt(res.Errors, 0, -1, "exchange_rate"))
		assert.NotNil(t, errAt(res.Errors, 2, -1, "rounding"))
		assert.Len(t, res.Errors, 2)
		assert.Zero(t, count(wholeOrder))
	})

	t.Run("a clean run writes every item in order, after the existing products", func(t *testing.T) {
		first := e.addProduct(t, id, matcha())
		items := batchOf("b1", "b2", "b3")
		items[1].Specs = []service.SpecInput{{Name: "紅", MaxQuantity: intp(3)}, {Name: "藍"}}
		res, err := e.svc.BatchAddProducts(e.orgCtx, id, items, false)
		require.NoError(t, err)
		assert.True(t, res.Written)
		assert.Empty(t, res.Errors)
		require.Len(t, res.Products, 3)

		stored := e.snapshot(t, id).Products
		require.Len(t, stored, 4)
		assert.Equal(t, first.ID, stored[0].ID)
		for i, p := range res.Products {
			assert.Equal(t, stored[i+1], p, "returned as stored")
			assert.Equal(t, first.SortOrder+1+i, p.SortOrder, "consecutive sort orders")
			assert.Equal(t, items[i].Name, p.Name)
		}
		assert.Equal(t, []string{"紅", "藍"}, specNames(res.Products[1]))
		require.Len(t, res.Products[0].Specs, 1, "no specs: the default spec")
		assert.True(t, res.Products[0].Specs[0].IsDefault)
	})

	t.Run("request size: empty and over the cap are refused", func(t *testing.T) {
		before := count(id)
		_, err := e.svc.BatchAddProducts(e.orgCtx, id, nil, false)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.svc.BatchAddProducts(e.orgCtx, id, batchOf(strings.Split(strings.Repeat("x,", service.MaxBatchProducts+1), ",")[:service.MaxBatchProducts+1]...), false)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		res, err := e.svc.BatchAddProducts(e.orgCtx, id, batchOf(strings.Split(strings.Repeat("x,", service.MaxBatchProducts), ",")[:service.MaxBatchProducts]...), true)
		require.NoError(t, err)
		assert.Len(t, res.Products, service.MaxBatchProducts)
		assert.Equal(t, before, count(id))
	})
}

func TestBatchAddProducts_Access(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	items := batchOf("a")

	_, err := e.svc.BatchAddProducts(e.strangerCtx, id, items, false)
	assert.ErrorIs(t, err, service.ErrNotFound, "a draft is invisible to others")
	_, err = e.svc.BatchAddProducts(e.orgCtx, "00000000-0000-4000-8000-000000000000", items, false)
	assert.ErrorIs(t, err, service.ErrNotFound)

	e.put(t, id, lcState{"open", groupbuy.GroupBuyStatusActive, nil})
	_, err = e.svc.BatchAddProducts(e.strangerCtx, id, items, false)
	assert.ErrorIs(t, err, service.ErrPermissionDenied)

	fixtures.GroupBuyManager(t, e.db, id, e.manager.ID)
	res, err := e.svc.BatchAddProducts(e.mgrCtx, id, items, false)
	require.NoError(t, err)
	assert.True(t, res.Written)
	res, err = e.svc.BatchAddProducts(e.adminCtx, id, items, true)
	require.NoError(t, err)
	assert.False(t, res.Written)

	e.put(t, id, lcState{"archived", groupbuy.GroupBuyStatusArchived, nil})
	_, err = e.svc.BatchAddProducts(e.orgCtx, id, items, true)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition, "even a dry run is refused")
	assert.Len(t, e.snapshot(t, id).Products, 1)

	_, err = e.svc.BatchAddProducts(t.Context(), id, items, false)
	assert.ErrorIs(t, err, service.ErrUnauthorized)
}
