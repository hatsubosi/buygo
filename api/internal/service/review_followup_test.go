package service_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// Once listed, others order the product too; whether the proposer's own line
// is gone does not depend on theirs.
func TestRule_PX17_OthersLinesDoNotKeepItUncancelled(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	_, other := sh.buyer(t)
	sh.save(t, ctx, sh.order(want(sh.snack, 1)))
	got, v := sh.accept(t, sh.mustPropose(t, ctx))
	var specID string
	for _, it := range v.Order.Items {
		if it.ProductID == got.ProductID {
			specID = it.SpecID
		}
	}
	_, err := sh.svc.ConvertProposedProduct(sh.orgCtx, got.ProductID)
	require.NoError(t, err)
	sh.save(t, other, sh.order(service.DesiredQuantity{SpecID: specID, Quantity: 1}))
	sh.save(t, ctx, sh.change(service.DesiredQuantity{SpecID: specID, Quantity: 0}))

	cancelled, converted := sh.flags(t, ctx)
	assert.True(t, cancelled)
	assert.True(t, converted)
}

// The price limit covers the VIP price of what is accepted, whoever
// proposed it; the order's own total would not notice.
func TestRule_OR21_AcceptRefusedForAVIPPriceAboveTheLimit(t *testing.T) {
	sh := proxyOpen(t)
	_, _, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, "5")
	require.NoError(t, err)
	_, ctx := sh.buyer(t)
	p := sh.mustPropose(t, ctx)
	priced := func(original string) service.AcceptProposalInput {
		return accepting(p, func(in *service.AcceptProposalInput) { in.PriceOriginal, in.Quantity = original, 1 })
	}
	before := sh.reviewData(t)
	// 200,000,001 × 5 is 5 above the limit; × 0.25 is far below it.
	_, _, err = sh.svc.AcceptProposal(sh.orgCtx, priced("200000001"))
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, sh.reviewData(t))

	_, v, err := sh.svc.AcceptProposal(sh.orgCtx, priced("200000000"))
	require.NoError(t, err)
	assert.EqualValues(t, 50_000_000, v.Amounts.Goods)
}

// Two proposals of one member accepted at once: both read the group buy
// before either product exists, so the one that gets the order second has to
// read it again, or its order holds a line of a product it does not know.
func TestRule_PX13_TwoAcceptsOfOneMemberAtOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	sh.save(t, ctx, sh.order(want(sh.snack, 1)))
	proposals := []*groupbuy.Proposal{sh.mustPropose(t, ctx), sh.mustPropose(t, ctx)}

	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	exec(t, tx, `SELECT 1 FROM orders FOR UPDATE`)
	var errs [2]error
	var wg sync.WaitGroup
	for i, p := range proposals {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
		}()
	}
	sh.waitBlockedBy(t, 2)
	require.NoError(t, tx.Commit().Error)
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.Equal(t, 3, sh.scalar(t, `SELECT count(*) FROM order_items`))
}

// Converting rewrites the lines of the product, so it takes their orders
// before writing (A-22).
func TestRule_PX32_ConvertWaitsForTheOrdersHoldingIt(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	fs, _, orderID, productID := newExample2(t, percentFee("3"))
	require.NoError(t, fs.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM orders WHERE id = ? FOR UPDATE`, orderID) },
		func() error { _, err := fs.svc.ConvertProposedProduct(fs.orgCtx, productID); return err },
		func(tx *gorm.DB) {}))
}
