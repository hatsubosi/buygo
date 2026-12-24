package service_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// bundleBox is a valid bundle product: two of A at 1,000 JPY and one of B at
// 500 make the 2,500 of one bundle.
func bundleBox(change ...func(*service.ProductInput)) service.ProductInput {
	in := service.ProductInput{
		Name: "盒玩", PriceOriginal: "2500",
		Bundle: &service.BundleInput{Opening: groupbuy.BundleOpeningMembers, MaxBundles: 4},
		Specs: []service.SpecInput{
			{Name: "A", PriceOriginal: "1000", BundleQuantity: intp(2)},
			{Name: "B", PriceOriginal: "500", BundleQuantity: intp(1)},
		},
	}
	for _, c := range change {
		c(&in)
	}
	return in
}

// pieces makes a bundle of n pieces of the price, one of each, at n times it.
func pieces(n int, price string, total string) service.ProductInput {
	return bundleBox(func(in *service.ProductInput) {
		in.PriceOriginal = total
		in.Specs = nil
		for i := range n {
			in.Specs = append(in.Specs, service.SpecInput{Name: "p" + strconv.Itoa(i), PriceOriginal: price, BundleQuantity: intp(1)})
		}
	})
}

// bundleInputs sends a bundle product back as it is, the way the client does.
func bundleInputs(p *groupbuy.Product) service.ProductInput {
	in := service.ProductInput{Name: p.Name, PriceOriginal: p.PriceOriginal.String(),
		Bundle: &service.BundleInput{Opening: p.BundleOpening, MaxBundles: p.BundleMax}}
	for _, sp := range p.Specs {
		s := service.SpecInput{ID: sp.ID, Name: sp.Name, BundleQuantity: sp.BundleQuantity, PerPersonLimit: sp.PerPersonLimit}
		if sp.PriceOriginal != nil {
			s.PriceOriginal = sp.PriceOriginal.String()
		}
		in.Specs = append(in.Specs, s)
	}
	return in
}

// bundleRow is a product as the tables store it: "opening/max name×count ...".
func (e *gbEnv) bundleRow(t *testing.T, productID string) []string {
	t.Helper()
	var out []string
	require.NoError(t, e.db.Raw(`SELECT concat(COALESCE(p.bundle_opening, '-'), '/', COALESCE(p.bundle_max::text, '-'), ' ',
			s.name, '×', COALESCE(s.bundle_quantity::text, '-'), '@', COALESCE(s.price_original::text, '-'))
		FROM products p JOIN product_specs s ON s.product_id = p.id WHERE p.id = ? ORDER BY s.sort_order`, productID).Scan(&out).Error)
	return out
}

func (e *gbEnv) productCount(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM products`).Scan(&n).Error)
	return n
}

func TestRule_BD01_DefinitionFields(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)

	got := e.addProduct(t, gbID, bundleBox(func(in *service.ProductInput) { in.Specs[0].PerPersonLimit = intp(3) }))
	assert.Equal(t, []any{groupbuy.BundleOpeningMembers, 4}, []any{got.BundleOpening, got.BundleMax})
	assert.Equal(t, []string{"members/4 A×2@1000.00", "members/4 B×1@500.00"}, e.bundleRow(t, got.ID))
	read := e.product(t, gbID, got.ID)
	assert.Equal(t, intp(2), specByName(t, read, "A").BundleQuantity)
	assert.Equal(t, intp(3), specByName(t, read, "A").PerPersonLimit)

	for name, in := range map[string]service.ProductInput{
		"managers, at most one": bundleBox(func(in *service.ProductInput) {
			in.Bundle = &service.BundleInput{Opening: groupbuy.BundleOpeningManagers, MaxBundles: 1}
		}),
		"100 bundles": bundleBox(func(in *service.ProductInput) { in.Bundle.MaxBundles = 100 }),
		"one piece":   pieces(1, "10", "10"),
		"100 pieces":  pieces(100, "1", "100"),
		"1000 of one": bundleBox(func(in *service.ProductInput) {
			in.PriceOriginal = "1500"
			in.Specs[0].PriceOriginal, in.Specs[0].BundleQuantity = "1", intp(1000)
		}),
	} {
		p, err := e.svc.AddProduct(e.orgCtx, gbID, in)
		require.NoError(t, err, name)
		assert.NotEmpty(t, p.BundleOpening, name)
	}
	whole := e.create(t, func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder })
	e.addProduct(t, whole, bundleBox())

	ordinary := e.addProduct(t, gbID, matcha())
	assert.Equal(t, groupbuy.BundleOpening(""), ordinary.BundleOpening)
	assert.Zero(t, ordinary.BundleMax)
	assert.Nil(t, ordinary.Specs[0].BundleQuantity)

	before := e.productCount(t)
	// Each case is refused for what its message names, not for the sum.
	for name, c := range map[string]struct {
		in   service.ProductInput
		says string
	}{
		"no opening":  {bundleBox(func(in *service.ProductInput) { in.Bundle.Opening = "" }), "bundle.opening"},
		"bad opening": {bundleBox(func(in *service.ProductInput) { in.Bundle.Opening = "all" }), "bundle.opening"},
		"max 0":       {bundleBox(func(in *service.ProductInput) { in.Bundle.MaxBundles = 0 }), "bundle.max_bundles"},
		"max 101":     {bundleBox(func(in *service.ProductInput) { in.Bundle.MaxBundles = 101 }), "bundle.max_bundles"},
		"no pieces":   {bundleBox(func(in *service.ProductInput) { in.Specs = nil }), "子項目"},
		"101 pieces":  {pieces(101, "1", "101"), "子項目"},
		"the unnamed spec": {bundleBox(func(in *service.ProductInput) {
			in.PriceOriginal = "10"
			in.Specs = []service.SpecInput{{PriceOriginal: "10", BundleQuantity: intp(1)}}
		}), "名稱"},
		"a piece without a name":  {bundleBox(func(in *service.ProductInput) { in.Specs[1].Name = " " }), "名稱"},
		"no original price":       {bundleBox(func(in *service.ProductInput) { in.Specs[1].PriceOriginal = "" }), "原始價格"},
		"no count":                {bundleBox(func(in *service.ProductInput) { in.Specs[1].BundleQuantity = nil }), "bundle_quantity"},
		"count 0":                 {bundleBox(func(in *service.ProductInput) { in.Specs[1].BundleQuantity = intp(0) }), "bundle_quantity"},
		"count 1001":              {bundleBox(func(in *service.ProductInput) { in.Specs[1].BundleQuantity = intp(1001) }), "bundle_quantity"},
		"a cap":                   {bundleBox(func(in *service.ProductInput) { in.Specs[1].MaxQuantity = intp(9) }), "數量上限"},
		"a count, ordinary goods": {bundleBox(func(in *service.ProductInput) { in.Bundle = nil }), "bundle_quantity"},
	} {
		_, err := e.svc.AddProduct(e.orgCtx, gbID, c.in)
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
		assert.ErrorContains(t, err, c.says, name)
	}
	assert.Equal(t, before, e.productCount(t))
}

func TestRule_BD02_PiecesAddUpToThePrice(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	p := e.addProduct(t, gbID, bundleBox())
	before := e.productCount(t)

	for name, c := range map[string]struct {
		price string
		says  string
	}{
		"a cent more":             {"2500.01", "子項目的價格合計是 2500，一套的價格是 2500.01，差 0.01"},
		"a cent less":             {"2499.99", "子項目的價格合計是 2500，一套的價格是 2499.99，差 0.01"},
		"the counts left out":     {"1500", "子項目的價格合計是 2500，一套的價格是 1500，差 1000"},
		"each piece counted once": {"1000", "差 1500"},
	} {
		in := bundleBox(func(in *service.ProductInput) { in.PriceOriginal = c.price })
		_, err := e.svc.AddProduct(e.orgCtx, gbID, in)
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
		assert.ErrorContains(t, err, c.says, name)

		// Every update is checked too.
		update := bundleInputs(p)
		update.PriceOriginal = c.price
		_, err = e.svc.UpdateProduct(e.orgCtx, p.ID, update, nil)
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
	update := bundleInputs(p)
	update.Specs[1].PriceOriginal = "501"
	_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, update, nil)
	require.ErrorContains(t, err, "差 1")
	assert.Equal(t, before, e.productCount(t))
	assert.Equal(t, p, e.product(t, gbID, p.ID))

	// Decimal, not floating point: three times 0.1 is 0.3.
	_, err = e.svc.AddProduct(e.orgCtx, gbID, pieces(3, "0.1", "0.3"))
	require.NoError(t, err)
	// The source currency is compared, not what it converts to: at 0.23
	// rounded up three pieces of 1 cost 3 and a product of 3 costs 1.
	_, err = e.svc.AddProduct(e.orgCtx, gbID, pieces(3, "1", "3"))
	require.NoError(t, err)
	// And here both convert to 1, but the originals differ.
	_, err = e.svc.AddProduct(e.orgCtx, gbID, pieces(2, "1", "3"))
	require.ErrorIs(t, err, service.ErrInvalidArgument)
}

func TestRule_BD03_KindIsFixed(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	bundle := e.addProduct(t, gbID, bundleBox())
	ordinary := e.addProduct(t, gbID, matcha())

	without := bundleInputs(bundle)
	without.Bundle = nil
	for i := range without.Specs {
		without.Specs[i].BundleQuantity = nil // otherwise a valid ordinary product
	}
	_, err := e.svc.UpdateProduct(e.orgCtx, bundle.ID, without, nil)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.ErrorContains(t, err, "套組")

	_, err = e.svc.UpdateProduct(e.orgCtx, ordinary.ID, bundleBox(), nil)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.ErrorContains(t, err, "套組")

	assert.Equal(t, bundle, e.product(t, gbID, bundle.ID))
	assert.Equal(t, ordinary, e.product(t, gbID, ordinary.ID))
}

func TestRule_BD03_ProposedIsNeverABundle(t *testing.T) {
	fs := newFeeShop(t, groupbuy.PricingModePerItem, fixedFee(10))
	_, member := fs.buyer(t)
	_, v := fs.acceptYen(t, member, "800", 1, "800", 1)
	productID := v.Order.Items[0].ProductID

	_, err := fs.svc.UpdateProduct(fs.orgCtx, productID, bundleBox(), nil)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.ErrorContains(t, err, "套組")
	var n int64
	require.NoError(t, fs.db.Raw(`SELECT count(*) FROM products WHERE id = ? AND bundle_opening IS NULL AND proposed_by IS NOT NULL`, productID).Scan(&n).Error)
	assert.EqualValues(t, 1, n)
}

// No bundle has been opened yet (nothing can open one), so the maximum, who
// may open and the pieces may all change.
func TestRule_BD05_MaxNotBelowOpened(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	p := e.addProduct(t, gbID, bundleBox())

	in := bundleInputs(p)
	in.Bundle = &service.BundleInput{Opening: groupbuy.BundleOpeningManagers, MaxBundles: 1}
	got, err := e.svc.UpdateProduct(e.orgCtx, p.ID, in, nil)
	require.NoError(t, err)
	assert.Equal(t, []any{groupbuy.BundleOpeningManagers, 1}, []any{got.BundleOpening, got.BundleMax})

	// One piece gone, one new, a count changed.
	in.Bundle.MaxBundles = 100
	in.PriceOriginal = "3300"
	in.Specs[0].BundleQuantity = intp(3)
	in.Specs[1] = service.SpecInput{Name: "C", PriceOriginal: "300", BundleQuantity: intp(1)}
	_, err = e.svc.UpdateProduct(e.orgCtx, p.ID, in, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"managers/100 A×3@1000.00", "managers/100 C×1@300.00"}, e.bundleRow(t, p.ID))
}

// bundlePrice is "total" or "total vip N" of the product as ctx reads it.
func (sh *shop) bundlePrice(t *testing.T, ctx context.Context, productID string) string {
	t.Helper()
	view, err := sh.svc.GetGroupBuy(ctx, sh.gb.ID)
	require.NoError(t, err)
	for _, p := range view.GroupBuy.Products {
		if p.ID == productID {
			total, vip := p.BundlePrice()
			if vip == nil {
				return strconv.FormatInt(total, 10)
			}
			return strconv.FormatInt(total, 10) + " vip " + strconv.FormatInt(*vip, 10)
		}
	}
	t.Fatalf("no product %s", productID)
	return ""
}

func TestRule_BD07_BundlePriceIsTheSumOfPieces(t *testing.T) {
	sh := newShop(t) // rate 0.25, rounded to whole dollars
	// Three of 10 JPY (3 each) and one of 7 (2): 11, while the bundle's own
	// price of 37 JPY converts to 9.
	in := bundleBox(func(in *service.ProductInput) {
		in.PriceOriginal = "37"
		in.Specs[0].PriceOriginal, in.Specs[0].BundleQuantity = "10", intp(3)
		in.Specs[1].PriceOriginal = "7"
	})
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, in)
	require.NoError(t, err)
	assert.EqualValues(t, 9, p.PriceFinal)
	vip, vipCtx := sh.buyer(t)
	_, member := sh.buyer(t)
	for _, ctx := range []context.Context{sh.orgCtx, member, context.Background()} {
		assert.Equal(t, "11", sh.bundlePrice(t, ctx, p.ID))
	}

	sh.vipRate(t, "0.2") // 2 each and 1: 7
	sh.addVip(t, vip.ID)
	assert.Equal(t, "11 vip 7", sh.bundlePrice(t, sh.orgCtx, p.ID))
	assert.Equal(t, "11 vip 7", sh.bundlePrice(t, vipCtx, p.ID))
	assert.Equal(t, "11", sh.bundlePrice(t, member, p.ID), "VP-08")
	assert.Equal(t, "11", sh.bundlePrice(t, context.Background(), p.ID), "VP-08")

	// A product with its own rate has no VIP price (VP-01).
	in.ExchangeRate = "0.5"
	for i, sp := range p.Specs {
		in.Specs[i].ID = sp.ID
	}
	_, err = sh.svc.UpdateProduct(sh.orgCtx, p.ID, in, nil)
	require.NoError(t, err)
	assert.Equal(t, "19", sh.bundlePrice(t, sh.orgCtx, p.ID))
}

func TestRule_BD15_ClaimNamesItsBundle(t *testing.T) {
	sh := newShop(t)
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, bundleBox())
	require.NoError(t, err)
	piece := specByName(t, p, "A")
	member, ctx := sh.buyer(t)

	// A piece is claimed in one opened bundle; none can be named yet.
	for _, q := range []int{1, 0} {
		_, _, err = sh.svc.SaveMyOrder(ctx, sh.order(want(sh.snack, 1), want(piece, q)))
		require.ErrorIs(t, err, service.ErrInvalidArgument, "quantity %d", q)
		assert.ErrorContains(t, err, "套組")
		_, _, err = sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: member.ID,
			Items: []service.DesiredQuantity{want(sh.snack, 1), want(piece, q)}, Contact: &lineContact})
		require.ErrorIs(t, err, service.ErrInvalidArgument, "quantity %d", q)
	}
	assert.Zero(t, sh.orderCount(t))

	v := sh.save(t, ctx, sh.order(want(sh.snack, 1)))
	before := sh.items(t, v.Order.ID)
	_, _, err = sh.svc.SaveMyOrder(ctx, sh.change(want(sh.snack, 2), want(piece, 1)))
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, sh.items(t, v.Order.ID))
}

func TestRule_PR08_BatchRefusesBundles(t *testing.T) {
	e := newLCEnv(t)
	gbID := e.create(t, nil)
	for _, dry := range []bool{true, false} {
		res, err := e.svc.BatchAddProducts(e.orgCtx, gbID, []service.ProductInput{matcha(), bundleBox()}, dry)
		require.NoError(t, err)
		require.Len(t, res.Errors, 1)
		assert.Equal(t, []any{1, -1, "bundle"}, []any{res.Errors[0].ProductIndex, res.Errors[0].SpecIndex, res.Errors[0].Field})
		assert.False(t, res.Written)
		assert.Empty(t, res.Products)
	}
	assert.Zero(t, e.productCount(t))
}

// past lists the past bundles ctx may copy from as "title/name", latest first.
func (e *gbEnv) past(t *testing.T, ctx context.Context, name, exclude string) []string {
	t.Helper()
	rows, total, err := e.svc.ListPastBundles(ctx, name, exclude, 0, 0)
	require.NoError(t, err)
	require.Len(t, rows, total)
	var out []string
	for _, r := range rows {
		out = append(out, r.GroupBuyTitle+"/"+r.Name)
	}
	return out
}

func TestRule_BD08_PastBundlesOnlyFromMine(t *testing.T) {
	e := newLCEnv(t)
	titled := func(title string) func(*service.GroupBuySettingsInput) {
		return func(in *service.GroupBuySettingsInput) { in.Title = title }
	}
	old := e.create(t, titled("old"))
	first := e.addProduct(t, old, bundleBox(func(in *service.ProductInput) { in.Name = " 盒玩　" }))
	e.addProduct(t, old, bundleBox(func(in *service.ProductInput) { in.Name = "徽章" }))
	e.addProduct(t, old, matcha())
	e.setStatus(t, old, groupbuy.GroupBuyStatusArchived)
	e.clk.Advance(time.Hour)
	recent := e.create(t, titled("recent")) // still a draft
	e.addProduct(t, recent, bundleBox())
	fixtures.GroupBuyManager(t, e.db, recent, e.manager.ID)
	e.clk.Advance(time.Hour)
	theirs, err := e.svc.CreateGroupBuy(e.strangerCtx, withSettings(titled("theirs")))
	require.NoError(t, err)
	_, err = e.svc.AddProduct(e.strangerCtx, theirs.GroupBuy.ID, bundleBox())
	require.NoError(t, err)
	// Readable to everyone, and still not anyone else's to copy from.
	e.setStatus(t, theirs.GroupBuy.ID, groupbuy.GroupBuyStatusActive)

	all := []string{"recent/盒玩", "old/ 盒玩　", "old/徽章"}
	assert.Equal(t, all, e.past(t, e.orgCtx, "", ""))
	assert.Equal(t, []string{"recent/盒玩"}, e.past(t, e.mgrCtx, "", ""), "a manager: what they manage")
	assert.Equal(t, []string{"theirs/盒玩"}, e.past(t, e.strangerCtx, "", ""))
	assert.Empty(t, e.past(t, e.adminCtx, "", ""), "a sysadmin runs none of them")
	member := fixtures.AuthContext(fixtures.User(t, e.db, "member", user.RoleUser))
	assert.Empty(t, e.past(t, member, "", ""))

	assert.Equal(t, []string{"recent/盒玩", "old/ 盒玩　"}, e.past(t, e.orgCtx, "　盒玩 ", ""), "names trimmed")
	assert.Empty(t, e.past(t, e.orgCtx, "盒", ""), "the whole name")
	assert.Equal(t, []string{"old/ 盒玩　", "old/徽章"}, e.past(t, e.orgCtx, "", recent))
	// Excluding only narrows: another's ID or a missing one changes nothing.
	assert.Equal(t, all, e.past(t, e.orgCtx, "", theirs.GroupBuy.ID))
	assert.Equal(t, all, e.past(t, e.orgCtx, "", uuid.NewString()))

	rows, total, err := e.svc.ListPastBundles(e.orgCtx, "", recent, 1, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, rows, 1)
	assert.Equal(t, []any{first.ID, "old", "JPY", "2500"},
		[]any{rows[0].ProductID, rows[0].GroupBuyTitle, rows[0].SourceCurrency, rows[0].PriceOriginal.String()})
	assert.True(t, rows[0].CreatedAt.Equal(gbStart), rows[0].CreatedAt)
	var got []string
	for _, pc := range rows[0].Pieces {
		got = append(got, pc.Name+"×"+strconv.Itoa(pc.BundleQuantity)+"@"+pc.PriceOriginal.String())
	}
	assert.Equal(t, []string{"A×2@1000", "B×1@500"}, got)
	rows, _, err = e.svc.ListPastBundles(e.orgCtx, "", recent, 1, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "徽章", rows[0].Name)

	_, _, err = e.svc.ListPastBundles(context.Background(), "", "", 0, 0)
	require.ErrorIs(t, err, service.ErrUnauthorized)
}

// AZ-01 for the writes of a bundle product: another group buy's IDs, missing
// IDs and no login, with nothing changed.
func TestRule_AZ01_ForeignIdsRejected_Bundles(t *testing.T) {
	e := newLCEnv(t)
	a := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, a, e.manager.ID)
	mine := e.addProduct(t, a, bundleBox())
	b, err := e.svc.CreateGroupBuy(e.strangerCtx, fullSettings())
	require.NoError(t, err)
	theirs, err := e.svc.AddProduct(e.strangerCtx, b.GroupBuy.ID, bundleBox())
	require.NoError(t, err)

	calls := func(ctx context.Context, groupBuyID, productID string) map[string]func() error {
		return map[string]func() error{
			"add": func() error { _, err := e.svc.AddProduct(ctx, groupBuyID, bundleBox()); return err },
			"batch": func() error {
				_, err := e.svc.BatchAddProducts(ctx, groupBuyID, []service.ProductInput{bundleBox()}, false)
				return err
			},
			"update": func() error { _, err := e.svc.UpdateProduct(ctx, productID, bundleInputs(theirs), nil); return err },
		}
	}
	refused := func(ctx context.Context, groupBuyID, productID string, want error, why string) {
		t.Helper()
		for name, call := range calls(ctx, groupBuyID, productID) {
			require.ErrorIs(t, call(), want, "%s: %s", why, name)
		}
	}
	before := e.productCount(t)
	refused(e.mgrCtx, b.GroupBuy.ID, theirs.ID, service.ErrNotFound, "another's draft")
	refused(e.mgrCtx, uuid.NewString(), uuid.NewString(), service.ErrNotFound, "missing")
	refused(context.Background(), b.GroupBuy.ID, theirs.ID, service.ErrUnauthorized, "signed out")
	e.setStatus(t, b.GroupBuy.ID, groupbuy.GroupBuyStatusActive)
	refused(e.mgrCtx, b.GroupBuy.ID, theirs.ID, service.ErrPermissionDenied, "another's open one")
	member := fixtures.AuthContext(fixtures.User(t, e.db, "member", user.RoleUser))
	refused(member, b.GroupBuy.ID, theirs.ID, service.ErrPermissionDenied, "a member")

	// Another product's piece is not this product's.
	stolen := bundleInputs(mine)
	stolen.Specs[0].ID = theirs.Specs[0].ID
	_, err = e.svc.UpdateProduct(e.mgrCtx, mine.ID, stolen, nil)
	require.ErrorIs(t, err, service.ErrNotFound)

	assert.Equal(t, before, e.productCount(t))
	assert.Equal(t, []string{"members/4 A×2@1000.00", "members/4 B×1@500.00"}, e.bundleRow(t, theirs.ID))
	assert.Equal(t, mine, e.product(t, a, mine.ID))
}

// The pieces come back in their own order (sort_order), whatever their IDs
// and the order they were written in.
func TestRule_BD08_PiecesInTheirOrder(t *testing.T) {
	e := newLCEnv(t)
	old := e.create(t, nil)
	p := e.addProduct(t, old, pieces(6, "100", "600"))
	// The reverse of the order of the IDs.
	require.NoError(t, e.db.Exec(`UPDATE product_specs s SET sort_order =
		(SELECT count(*) FROM product_specs x WHERE x.product_id = s.product_id AND x.id > s.id) WHERE product_id = ?`, p.ID).Error)
	var want []string
	require.NoError(t, e.db.Raw(`SELECT name FROM product_specs WHERE product_id = ? ORDER BY id DESC`, p.ID).Scan(&want).Error)
	rows, _, err := e.svc.ListPastBundles(e.orgCtx, "", "", 0, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	var got []string
	for _, pc := range rows[0].Pieces {
		got = append(got, pc.Name)
	}
	assert.Equal(t, want, got)
}
