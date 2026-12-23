package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// proposed adds a product to the shop and marks it as proposed by userID. No
// RPC makes one yet, so the row is marked in SQL; a proposed product has sort
// order 0 until it is listed.
func (sh *shop) proposed(t *testing.T, name, userID string) *groupbuy.Product {
	t.Helper()
	p, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: name, PriceOriginal: "200"})
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`UPDATE products SET proposed_by = ?, sort_order = 0 WHERE id = ?`, userID, p.ID).Error)
	return p
}

// productNames are the names in order.
func productNames(ps []*groupbuy.Product) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// read is GetGroupBuy split as the response splits it: the listed products
// and the proposed ones the caller may see.
func (sh *shop) read(t *testing.T, ctx context.Context) (listed, proposed []string) {
	t.Helper()
	v, err := sh.svc.GetGroupBuy(ctx, sh.gb.ID)
	require.NoError(t, err)
	return productNames(v.GroupBuy.ListedProducts()),
		productNames(v.GroupBuy.ProposedProducts(v.ViewerID, v.CanManage))
}

func TestRule_PX18_ProposedProductsOnlyForProposerAndManagers(t *testing.T) {
	sh := newShop(t)
	a, aCtx := sh.buyer(t)
	b, bCtx := sh.buyer(t)
	_, otherCtx := sh.buyer(t)
	manager := fixtures.User(t, sh.db, "manager", user.RoleUser)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, manager.ID)
	admin := fixtures.User(t, sh.db, "admin", user.RoleSysAdmin)
	sh.proposed(t, "a's", a.ID)
	sh.proposed(t, "b's", b.ID)
	require.NoError(t, sh.db.Exec(`UPDATE products SET created_at = ? WHERE name = 'a''s'`, orderT0.Add(time.Hour)).Error)
	require.NoError(t, sh.db.Exec(`UPDATE products SET created_at = ? WHERE name = 'b''s'`, orderT0.Add(2*time.Hour)).Error)

	listedNames := []string{"snack", "shirt"}
	for name, c := range map[string]struct {
		ctx  context.Context
		want []string
	}{
		"guest":        {context.Background(), []string{}},
		"other member": {otherCtx, []string{}},
		"a":            {aCtx, []string{"a's"}},
		"b":            {bCtx, []string{"b's"}},
		"creator":      {sh.orgCtx, []string{"a's", "b's"}},
		"manager":      {fixtures.AuthContext(manager), []string{"a's", "b's"}},
		"sysadmin":     {fixtures.AuthContext(admin), []string{"a's", "b's"}},
	} {
		listed, proposed := sh.read(t, c.ctx)
		assert.Equal(t, listedNames, listed, "%s: nobody has a proposed product among the listed", name)
		assert.Equal(t, c.want, proposed, name)
	}

	// The loaded group buy keeps every product: the amounts need the prices.
	v, err := sh.svc.GetGroupBuy(aCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Len(t, v.GroupBuy.Products, 4)

	// A manager's edit leaves it proposed.
	v, err = sh.svc.GetGroupBuy(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	mine := v.GroupBuy.ProposedProducts(v.ViewerID, true)[0]
	assert.Equal(t, a.ID, mine.ProposedBy)
	require.NotNil(t, mine.Proposer)
	assert.Equal(t, a.ID, mine.Proposer.ID)
	stored, err := sh.svc.UpdateProduct(sh.orgCtx, mine.ID, service.ProductInput{Name: "a's", PriceOriginal: "240"}, nil)
	require.NoError(t, err)
	assert.Equal(t, a.ID, stored.ProposedBy)

	// Who proposed it is for the people who run the group buy.
	v, err = sh.svc.GetGroupBuy(aCtx, sh.gb.ID)
	require.NoError(t, err)
	for _, p := range v.GroupBuy.Products {
		assert.Nil(t, p.Proposer, p.Name)
	}
}

func TestRule_PX19_CountsLeaveOutProposed(t *testing.T) {
	sh := newShop(t)
	a, _ := sh.buyer(t)
	sh.proposed(t, "a's", a.ID)
	home := service.NewHomeService(sh.svc, nil)
	f, err := home.GetHomeFeatured(context.Background())
	require.NoError(t, err)
	require.NotNil(t, f)
	assert.Equal(t, 2, f.ItemCount)
}

func TestRule_PX23_SortOrderHasNoGap(t *testing.T) {
	sh := newShop(t)
	a, _ := sh.buyer(t)
	late := sh.proposed(t, "late", a.ID)
	early := sh.proposed(t, "early", a.ID)
	// Proposed products count for nothing, whatever their sort order; among
	// themselves the older comes first.
	require.NoError(t, sh.db.Exec(`UPDATE products SET sort_order = 50 WHERE id = ?`, late.ID).Error)
	next, err := sh.svc.AddProduct(sh.orgCtx, sh.gb.ID, service.ProductInput{Name: "next", PriceOriginal: "1"})
	require.NoError(t, err)
	assert.Equal(t, 2, next.SortOrder)
	res, err := sh.svc.BatchAddProducts(sh.orgCtx, sh.gb.ID, []service.ProductInput{
		{Name: "batch 1", PriceOriginal: "1"}, {Name: "batch 2", PriceOriginal: "1"}}, false)
	require.NoError(t, err)
	require.Len(t, res.Products, 2)
	assert.Equal(t, []int{3, 4}, []int{res.Products[0].SortOrder, res.Products[1].SortOrder})

	// Listed first, even before a proposed product with a lower sort order.
	require.NoError(t, sh.db.Exec(`UPDATE products SET sort_order = 0, created_at = ? WHERE id = ?`, orderT0.Add(2*time.Hour), late.ID).Error)
	require.NoError(t, sh.db.Exec(`UPDATE products SET created_at = ? WHERE id = ?`, orderT0.Add(time.Hour), early.ID).Error)
	want := []string{"snack", "shirt", "next", "batch 1", "batch 2", "early", "late"}
	v, err := sh.svc.GetGroupBuy(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, want, productNames(v.GroupBuy.Products))

	summary, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	var rows []string
	for _, r := range summary.Rows {
		if len(rows) == 0 || rows[len(rows)-1] != r.ProductName {
			rows = append(rows, r.ProductName)
		}
	}
	assert.Equal(t, want, rows)
}
