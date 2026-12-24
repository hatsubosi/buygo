package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

// accepting is what a reviewer sends when they change nothing.
func accepting(p *groupbuy.Proposal, change ...func(*service.AcceptProposalInput)) service.AcceptProposalInput {
	in := service.AcceptProposalInput{ProposalID: p.ID, ExpectedVersion: p.Version, Name: p.Name,
		PriceOriginal: p.PriceOriginal.String(), Quantity: p.Quantity}
	for _, c := range change {
		c(&in)
	}
	return in
}

func (sh *shop) accept(t *testing.T, p *groupbuy.Proposal, change ...func(*service.AcceptProposalInput)) (*groupbuy.Proposal, *service.OrderView) {
	t.Helper()
	got, v, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p, change...))
	require.NoError(t, err)
	require.NotNil(t, v)
	return got, v
}

// reviewData is everything a review may write.
func (sh *shop) reviewData(t *testing.T) string {
	t.Helper()
	out := ""
	for _, table := range []string{"products", "product_specs", "orders", "order_items", "proposals", "notifications"} {
		out += table + " " + rowsJSON(t, sh.db, without+table+` r`, "{}") + "\n"
	}
	return out
}

// waitBlocked waits until something waits for a lock.
func (sh *shop) waitBlocked(t *testing.T) {
	t.Helper()
	sh.waitBlockedBy(t, 1)
}

// waitBlockedBy waits until n lock requests wait.
func (sh *shop) waitBlockedBy(t *testing.T, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		return sh.db.Raw(`SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
			WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting).Error == nil && waiting >= n
	}, 10*time.Second, 5*time.Millisecond, "something waits for a lock")
}

// behind runs call while tx holds what hold locked, then lets finish run in
// tx and commits it.
func (sh *shop) behind(t *testing.T, hold func(tx *gorm.DB), call func() error, finish func(tx *gorm.DB)) error {
	t.Helper()
	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	hold(tx)
	done := make(chan error, 1)
	go func() { done <- call() }()
	sh.waitBlocked(t)
	finish(tx)
	require.NoError(t, tx.Commit().Error)
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("still blocked")
		return nil
	}
}

func exec(t *testing.T, db *gorm.DB, sql string, args ...any) {
	t.Helper()
	require.NoError(t, db.Exec(sql, args...).Error)
}

// both runs a and b at once.
func both(a, b func() error) (aErr, bErr error) {
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() { <-start; done <- b() }()
	close(start)
	aErr = a()
	return aErr, <-done
}

func (sh *shop) proposedLines(t *testing.T, userID string) int {
	t.Helper()
	return sh.scalar(t, `SELECT count(*) FROM order_items i JOIN orders o ON o.id = i.order_id JOIN products p ON p.id = i.product_id
		WHERE o.user_id = ? AND p.proposed_by IS NOT NULL`, userID)
}

func (sh *shop) proposedProducts(t *testing.T) int {
	t.Helper()
	return sh.scalar(t, `SELECT count(*) FROM products WHERE proposed_by IS NOT NULL`)
}

// waiting is a pending proposal written directly, with a row to reach its
// proposer by, so that any number of them can be made.
func (sh *shop) waiting(t *testing.T, userID string) *groupbuy.Proposal {
	t.Helper()
	if sh.scalar(t, `SELECT count(*) FROM proposers WHERE user_id = ?`, userID) == 0 {
		sh.proposerRow(t, userID)
	}
	id := sh.proposalRow(t, userID, "pending", "")
	var row struct {
		Name          string
		PriceOriginal string
		Quantity      int
		Version       int
	}
	require.NoError(t, sh.db.Raw(`SELECT name, price_original, quantity, version FROM proposals WHERE id = ?`, id).Scan(&row).Error)
	price, err := decimal.NewFromString(row.PriceOriginal)
	require.NoError(t, err)
	return &groupbuy.Proposal{ID: id, UserID: userID, Name: row.Name, PriceOriginal: price, Quantity: row.Quantity, Version: row.Version}
}

func TestRule_PX08_ReviewAfterCloseNotWhenArchived(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	var waiting []*groupbuy.Proposal
	for range 10 {
		waiting = append(waiting, sh.mustPropose(t, ctx))
	}
	next := func() *groupbuy.Proposal {
		p := waiting[0]
		waiting = waiting[1:]
		return p
	}
	allowed := func(name string) {
		t.Helper()
		sh.accept(t, next())
		_, err := sh.svc.RejectProposal(sh.orgCtx, next().ID, 1, "")
		require.NoError(t, err, name)
	}
	refused := func(name string) {
		t.Helper()
		a, r := waiting[0], waiting[1]
		before := sh.reviewData(t)
		_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(a))
		requireNoReason(t, err, service.ErrFailedPrecondition)
		_, err = sh.svc.RejectProposal(sh.orgCtx, r.ID, 1, "")
		requireNoReason(t, err, service.ErrFailedPrecondition)
		assert.Equal(t, before, sh.reviewData(t), name)
	}
	allowed("open")
	sh.exec(t, `UPDATE group_buys SET proposals_open = false`)
	allowed("switched off")
	sh.exec(t, `UPDATE group_buys SET deadline = ?`, sh.clk.Now())
	allowed("past the deadline")
	sh.exec(t, `UPDATE group_buys SET deadline = NULL`)
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	allowed("closed")
	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "draft")
	refused("draft")
	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "archived")
	refused("archived")
}

func TestRule_PX08_DecidedIsFinal(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	accepted, rejected := sh.mustPropose(t, ctx), sh.mustPropose(t, ctx)
	got, _ := sh.accept(t, accepted)
	assert.Equal(t, groupbuy.ProposalAccepted, got.Status)
	require.NotNil(t, got.DecidedAt)
	assert.True(t, got.DecidedAt.Equal(sh.clk.Now()))
	_, err := sh.svc.RejectProposal(sh.orgCtx, rejected.ID, 1, "")
	require.NoError(t, err)
	assert.Equal(t, 2, sh.scalar(t, `SELECT count(*) FROM proposals WHERE decided_by = ?`, sh.org.ID))

	before := sh.reviewData(t)
	for _, p := range []*groupbuy.Proposal{accepted, rejected} {
		_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
		requireNoReason(t, err, service.ErrFailedPrecondition)
		_, err = sh.svc.RejectProposal(sh.orgCtx, p.ID, 1, "")
		requireNoReason(t, err, service.ErrFailedPrecondition)
	}
	assert.Equal(t, before, sh.reviewData(t))
}

func TestRule_PX09_AcceptChecksVersion(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	seen := sh.mustPropose(t, ctx)
	now, err := sh.svc.UpdateMyProposal(ctx, seen.ID, edited())
	require.NoError(t, err)
	before := sh.reviewData(t)
	_, _, err = sh.svc.AcceptProposal(sh.orgCtx, accepting(seen))
	requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	_, err = sh.svc.RejectProposal(sh.orgCtx, seen.ID, seen.Version, "")
	requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	assert.Equal(t, before, sh.reviewData(t))
	sh.accept(t, now)

	// The edit commits while the accept waits for the proposal.
	second := sh.mustPropose(t, ctx)
	err = sh.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM proposals WHERE id = ? FOR UPDATE`, second.ID) },
		func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(second)); return err },
		func(tx *gorm.DB) {
			exec(t, tx, `UPDATE proposals SET version = 2, price_original = 9999 WHERE id = ?`, second.ID)
		})
	requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	assert.Equal(t, 1, sh.proposedProducts(t))
}

func TestRule_PX09_AcceptWhileProposerEdits(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	won := map[bool]int{}
	for range 50 {
		p := sh.waiting(t, u.ID)
		before := sh.proposedProducts(t)
		accErr, editErr := both(
			func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
			func() error { _, err := sh.svc.UpdateMyProposal(ctx, p.ID, edited()); return err })
		won[accErr == nil]++
		if accErr == nil {
			require.ErrorIs(t, editErr, service.ErrFailedPrecondition)
			assert.Equal(t, before+1, sh.proposedProducts(t))
			assert.Equal(t, 1, sh.scalar(t, `SELECT version FROM proposals WHERE id = ?`, p.ID))
		} else {
			require.NoError(t, editErr)
			requireReason(t, accErr, service.ErrAborted, domainerr.ReasonConflict)
			assert.Equal(t, before, sh.proposedProducts(t))
			assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM proposals WHERE id = ? AND status = 'pending'`, p.ID))
		}
		require.False(t, t.Failed())
	}
	t.Log("accept won", won)
}

func TestRule_PX07_AcceptWhileProposerWithdraws(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	for range 50 {
		p := sh.waiting(t, u.ID)
		before := sh.proposedLines(t, u.ID)
		accErr, wdErr := both(
			func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
			func() error { return sh.svc.WithdrawMyProposal(ctx, p.ID) })
		if accErr == nil {
			require.ErrorIs(t, wdErr, service.ErrFailedPrecondition)
			assert.Equal(t, before+1, sh.proposedLines(t, u.ID))
			assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM proposals WHERE id = ? AND status = 'accepted'`, p.ID))
		} else {
			require.NoError(t, wdErr)
			require.ErrorIs(t, accErr, service.ErrNotFound)
			assert.Equal(t, before, sh.proposedLines(t, u.ID))
			assert.Zero(t, sh.scalar(t, `SELECT count(*) FROM proposals WHERE id = ?`, p.ID))
		}
		require.False(t, t.Failed())
	}
	assert.Equal(t, sh.proposedProducts(t), sh.proposedLines(t, u.ID), "no product without its line")

	// The withdrawal commits while the accept waits for the proposal.
	p := sh.waiting(t, u.ID)
	products := sh.proposedProducts(t)
	err := sh.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM proposals WHERE id = ? FOR UPDATE`, p.ID) },
		func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
		func(tx *gorm.DB) { exec(t, tx, `DELETE FROM proposals WHERE id = ?`, p.ID) })
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, products, sh.proposedProducts(t))
}

func TestRule_PX10_ConcurrentAcceptOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	u, _ := sh.buyer(t)
	manager := fixtures.User(t, sh.db, "manager", "user")
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, manager.ID)
	for i := range 50 {
		p := sh.waiting(t, u.ID)
		accept := func(ctx context.Context) func() error {
			return func() error { _, _, err := sh.svc.AcceptProposal(ctx, accepting(p)); return err }
		}
		a, b := both(accept(sh.orgCtx), accept(fixtures.AuthContext(manager)))
		if a == nil {
			a, b = b, a
		}
		require.NoError(t, b, "round %d", i)
		requireNoReason(t, a, service.ErrFailedPrecondition)
		n := i + 1
		require.Equal(t, []int{n, n, n, n}, []int{sh.proposedProducts(t),
			sh.scalar(t, `SELECT count(*) FROM product_specs s JOIN products p ON p.id = s.product_id WHERE p.proposed_by IS NOT NULL`),
			sh.proposedLines(t, u.ID),
			sh.scalar(t, `SELECT count(*) FROM proposals WHERE status = 'accepted'`)}, "round %d", i)
	}
}

func TestRule_PX11_ManagerMayChangeNamePriceQuantityImage(t *testing.T) {
	sh := proxyOpen(t)
	bucket := s3test.New(t)
	sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now, service.WithImageStore(bucket.Store))
	key := image.NewKey(image.PurposeProduct, sh.org.ID, uuid.NewString())
	bucket.Put(t, key)
	_, ctx := sh.buyer(t)
	p := sh.mustPropose(t, ctx)
	before := sh.reviewData(t)
	for name, change := range map[string]func(*service.AcceptProposalInput){
		"no name":         func(in *service.AcceptProposalInput) { in.Name = " " },
		"name too long":   func(in *service.AcceptProposalInput) { in.Name = strings.Repeat("長", 101) },
		"no price":        func(in *service.AcceptProposalInput) { in.PriceOriginal = "" },
		"negative price":  func(in *service.AcceptProposalInput) { in.PriceOriginal = "-1" },
		"no quantity":     func(in *service.AcceptProposalInput) { in.Quantity = 0 },
		"quantity beyond": func(in *service.AcceptProposalInput) { in.Quantity = 100001 },
		"not their image": func(in *service.AcceptProposalInput) {
			in.ImageKey = image.NewKey(image.PurposeProduct, uuid.NewString(), uuid.NewString())
		},
		"no such picture": func(in *service.AcceptProposalInput) {
			in.ImageKey = image.NewKey(image.PurposeProduct, sh.org.ID, uuid.NewString())
		},
		"price over limit": func(in *service.AcceptProposalInput) { in.PriceOriginal = "99999999999" },
	} {
		_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p, change))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
	assert.Equal(t, before, sh.reviewData(t))

	got, v := sh.accept(t, p, func(in *service.AcceptProposalInput) {
		in.Name, in.PriceOriginal, in.Quantity, in.ImageKey = " 正式名稱 ", "400", 7, key
	})
	assert.Equal(t, []string{"限定玩偶", "1200.5"}, []string{got.Name, got.PriceOriginal.String()}, "the proposal keeps what was typed")
	assert.Equal(t, 2, got.Quantity)
	require.Len(t, v.Order.Items, 1)
	item := v.Order.Items[0]
	assert.Equal(t, 7, item.Quantity)
	require.NotNil(t, item.UnitPrice)
	assert.EqualValues(t, 100, *item.UnitPrice)
	name, _ := v.ItemNames(item)
	assert.Equal(t, "正式名稱", name)
	assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM products WHERE id = ? AND image_key = ?`, item.ProductID, key))
}

func TestRule_PX12_AcceptCreatesProductSpecAndLine(t *testing.T) {
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	with := sh.mustPropose(t, ctx)
	without := sh.mustPropose(t, ctx, func(in *service.ProposeInput) { in.Proposal.SpecName = "" })
	type product struct {
		ProposedBy, SourceURL, SpecName, Description string
		SortOrder                                    int
		IsDefault, Bare                              bool
	}
	read := func(id string) []product {
		var rows []product
		require.NoError(t, sh.db.Raw(`SELECT p.proposed_by, p.source_url, s.name AS spec_name, p.description, p.sort_order, s.is_default,
			p.exchange_rate IS NULL AND p.rounding_method IS NULL AND s.max_quantity IS NULL AND s.per_person_limit IS NULL
				AND s.price_original IS NULL AND p.image_key = '' AS bare
			FROM products p JOIN product_specs s ON s.product_id = p.id WHERE p.id = ?`, id).Scan(&rows).Error)
		return rows
	}
	first, v := sh.accept(t, with)
	require.NotEmpty(t, first.ProductID)
	assert.Equal(t, []product{{ProposedBy: u.ID, SourceURL: "https://shop.example/item", SpecName: "紅", Bare: true}}, read(first.ProductID))
	require.Len(t, v.Order.Items, 1)
	assert.Equal(t, groupbuy.OrderItemStatusUnordered, v.Order.Items[0].Status)
	assert.True(t, v.Order.Items[0].OrderedAt.Equal(sh.clk.Now()))
	assert.Equal(t, first.ProductID, v.Order.Items[0].ProductID)

	second, v := sh.accept(t, without)
	assert.NotEqual(t, first.ProductID, second.ProductID, "each accept makes its own, however alike")
	assert.Equal(t, []product{{ProposedBy: u.ID, SourceURL: "https://shop.example/item", IsDefault: true, Bare: true}}, read(second.ProductID))
	assert.Len(t, v.Order.Items, 2)
	assert.Equal(t, 1, sh.orderCount(t))
}

func TestRule_PX13_AcceptCreatesOrderWhenMissing(t *testing.T) {
	sh := proxyOpen(t)
	sh.exec(t, `UPDATE group_buys SET notice_text = '注意'`)
	u, ctx := sh.buyer(t)
	p := sh.mustPropose(t, ctx, func(in *service.ProposeInput) { in.NoticeAgreed = true })
	agreed := sh.clk.Now()
	sh.clk.Advance(time.Hour)
	_, v := sh.accept(t, p)
	o := v.Order
	assert.Equal(t, []string{u.ID, "line", "@buyer", ""}, []string{o.UserID, o.ContactPlatform, o.ContactHandle, o.Note})
	require.NotNil(t, o.NoticeAgreedAt)
	assert.True(t, o.NoticeAgreedAt.Equal(agreed))
	assert.Equal(t, groupbuy.PickupTypeUnspecified, o.PickupType)
	assert.Zero(t, o.ShippingFee)
	assert.NotEmpty(t, o.PickupCode)
	assert.True(t, o.CreatedAt.Equal(sh.clk.Now()))

	// An order there already keeps its own contact and pickup.
	m, mctx := sh.buyer(t)
	q := sh.mustPropose(t, mctx, func(in *service.ProposeInput) { in.NoticeAgreed = true })
	in := sh.order(want(sh.snack, 1))
	in.Contact = service.ContactInput{Platform: "discord", Handle: "own", Note: "晚上取"}
	in.NoticeAgreed = true
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, RecipientName: "王", RecipientPhone: "0912345678", Address: "某路"}
	had := sh.save(t, mctx, in).Order
	_, v = sh.accept(t, q)
	o = v.Order
	assert.Equal(t, []string{had.ID, m.ID, "discord", "own", "晚上取"}, []string{o.ID, o.UserID, o.ContactPlatform, o.ContactHandle, o.Note})
	assert.Equal(t, groupbuy.PickupTypeHome, o.PickupType)
	assert.EqualValues(t, 80, o.ShippingFee)
	assert.Len(t, o.Items, 2)
}

func TestRule_PX13_OrderCancelledMeanwhileConflicts(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	p := sh.mustPropose(t, ctx)
	o := sh.save(t, ctx, sh.order(want(sh.snack, 1))).Order
	// The order is cancelled between the insert that found it and the lock.
	err := sh.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM orders WHERE id = ? FOR UPDATE`, o.ID) },
		func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
		func(tx *gorm.DB) { exec(t, tx, `DELETE FROM orders WHERE id = ?`, o.ID) })
	requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	assert.Zero(t, sh.proposedProducts(t))
	assert.Zero(t, sh.orderCount(t))
	assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM proposals WHERE status = 'pending'`))
	_, v := sh.accept(t, p) // pressing again makes a new order
	assert.NotEqual(t, o.ID, v.Order.ID)
	assert.Equal(t, u.ID, v.Order.UserID)
}

func TestRule_PX13_AcceptWhileOrderCancelled(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	for range 50 {
		sh.exec(t, `DELETE FROM orders`)
		p := sh.waiting(t, u.ID)
		o := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order
		accErr, cancelErr := both(
			func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
			func() error { return sh.svc.CancelOrder(ctx, o.ID) })
		accepted := sh.scalar(t, `SELECT count(*) FROM proposals WHERE id = ? AND status = 'accepted'`, p.ID)
		if cancelErr != nil {
			// The line came in on a spec the cancellation had not locked.
			requireReason(t, cancelErr, service.ErrAborted, domainerr.ReasonConflict)
			require.NoError(t, accErr)
			assert.Equal(t, 1, accepted)
			assert.Equal(t, 1, sh.orderCount(t))
		} else if accErr != nil {
			requireReason(t, accErr, service.ErrAborted, domainerr.ReasonConflict)
			assert.Zero(t, accepted)
			assert.Zero(t, sh.orderCount(t))
		} else {
			// Either the cancellation took the line with it, or the
			// accept made a new order.
			assert.Equal(t, 1, accepted)
			assert.LessOrEqual(t, sh.proposedLines(t, u.ID), 1)
		}
		require.False(t, t.Failed())
	}
}

func TestRule_PX08_AcceptWhileArchiving(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	u, _ := sh.buyer(t)
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	p := sh.waiting(t, u.ID)
	err := sh.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM group_buys WHERE id = ? FOR UPDATE`, sh.gb.ID) },
		func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
		func(tx *gorm.DB) {
			exec(t, tx, `UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", sh.gb.ID)
		})
	requireNoReason(t, err, service.ErrFailedPrecondition)
	assert.Zero(t, sh.proposedProducts(t))
	assert.Zero(t, sh.orderCount(t))

	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "closed")
	for range 30 {
		q := sh.waiting(t, u.ID)
		before := sh.proposedProducts(t)
		accErr, archiveErr := both(
			func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(q)); return err },
			func() error {
				_, err := sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, groupbuy.GroupBuyStatusArchived, nil, false)
				return err
			})
		require.NoError(t, archiveErr)
		if accErr == nil {
			assert.Equal(t, before+1, sh.proposedProducts(t))
		} else {
			require.ErrorIs(t, accErr, service.ErrFailedPrecondition)
			assert.Equal(t, before, sh.proposedProducts(t))
		}
		require.False(t, t.Failed())
		sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "closed")
	}
}

func TestRule_PX14_SuspendedProposer(t *testing.T) {
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	m, mctx := sh.buyer(t)
	a, b := sh.mustPropose(t, ctx), sh.mustPropose(t, ctx)
	c, d := sh.mustPropose(t, mctx), sh.mustPropose(t, mctx)
	sh.save(t, mctx, sh.order(want(sh.snack, 1)))
	sh.exec(t, `UPDATE users SET suspended_at = now() WHERE id IN (?, ?)`, u.ID, m.ID)
	before := sh.reviewData(t)
	_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(a))
	requireNoReason(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, before, sh.reviewData(t))
	_, v := sh.accept(t, c) // the one with an order
	assert.Len(t, v.Order.Items, 2)
	for _, p := range []*groupbuy.Proposal{b, d} {
		_, err = sh.svc.RejectProposal(sh.orgCtx, p.ID, 1, "")
		require.NoError(t, err)
	}
}

// users is the service role changes and suspensions go through.
func (sh *shop) users() *service.UserService {
	users := postgres.NewUserRepository(sh.db)
	tokens := postgres.NewAccessTokenRepository(sh.db)
	return service.NewUserService(users, postgres.NewIdentityRepository(sh.db), tokens, postgres.NewManagementRepository(sh.db),
		postgres.NewUserAdminRepository(sh.db),
		service.NewSessionService(users, postgres.NewSessionRepository(sh.db), tokens, sh.clk.Now), sh.clk.Now)
}

func rolePick(i int) user.Role {
	if i%2 == 0 {
		return user.RoleOrganizer
	}
	return user.RoleUser
}

// userWithID is a user whose ID the test picks, to set the order of locks.
func (sh *shop) userWithID(t *testing.T, id, role string) context.Context {
	t.Helper()
	sh.exec(t, `INSERT INTO users (id, display_name, email, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, "u-"+id[:4], id+"@example.test", role, sh.clk.Now())
	return fixtures.AuthContext(&user.User{ID: id, Role: user.Role(role)})
}

func TestRule_PX14_AcceptWhileRoleOrSuspensionChanges(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	const low, high = "00000000-0000-4000-8000-000000000001", "ffffffff-ffff-4fff-bfff-ffffffffffff"
	const otherAdmin = "88888888-8888-4888-8888-888888888888"
	for name, ids := range map[string][2]string{"proposer first": {low, high}, "reviewer first": {high, low}} {
		t.Run(name, func(t *testing.T) {
			sh := proxyOpen(t)
			proposer, reviewer := ids[0], ids[1]
			sh.userWithID(t, proposer, "user")
			reviewerCtx := sh.userWithID(t, reviewer, "sysadmin")
			otherCtx := sh.userWithID(t, otherAdmin, "sysadmin")
			fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, reviewer)
			users := sh.users()
			accept := func(p *groupbuy.Proposal) func() error {
				return func() error { _, _, err := sh.svc.AcceptProposal(reviewerCtx, accepting(p)); return err }
			}

			// What a role change does: the two user rows, in ID order. An
			// accept that held one of them while asking for the other
			// would deadlock with it.
			first, second := min(proposer, reviewer), max(proposer, reviewer)
			p := sh.waiting(t, proposer)
			err := sh.behind(t,
				func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM users WHERE id = ? FOR UPDATE`, first) },
				accept(p),
				func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM users WHERE id = ? FOR UPDATE`, second) })
			require.NoError(t, err)

			changes := []func(round int) error{
				func(i int) error { // the reviewer suspends or restores the proposer
					_, err := users.SetUserSuspended(reviewerCtx, proposer, i%2 == 0)
					return err
				},
				func(i int) error { // the reviewer changes the proposer's role
					_, err := users.UpdateUserRole(reviewerCtx, proposer, rolePick(i))
					return err
				},
				func(i int) error { // another admin does it to the reviewer
					_, err := users.SetUserSuspended(otherCtx, reviewer, i%2 == 0)
					return err
				},
				func(i int) error {
					_, err := users.UpdateUserRole(otherCtx, reviewer, rolePick(i))
					return err
				},
			}
			for n, change := range changes {
				for i := range 100 {
					// The one acting must be an unsuspended sysadmin.
					sh.exec(t, `UPDATE users SET role = 'sysadmin', suspended_at = NULL WHERE id = ?`, reviewer)
					q := sh.waiting(t, proposer)
					if i%2 == 1 {
						sh.exec(t, `DELETE FROM orders`)
						sh.exec(t, `UPDATE users SET suspended_at = NULL WHERE id = ?`, proposer)
					}
					accErr, changeErr := both(accept(q), func() error { return change(i) })
					if accErr != nil {
						require.ErrorIs(t, accErr, service.ErrFailedPrecondition, "change %d round %d", n, i)
					}
					require.NoError(t, changeErr, "change %d round %d", n, i)
				}
			}
		})
	}

	t.Run("suspended while the accept waits", func(t *testing.T) {
		sh := proxyOpen(t)
		u, ctx := sh.buyer(t)
		p := sh.mustPropose(t, ctx)
		err := sh.behind(t,
			func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM users WHERE id = ? FOR UPDATE`, u.ID) },
			func() error { _, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p)); return err },
			func(tx *gorm.DB) { exec(t, tx, `UPDATE users SET suspended_at = now() WHERE id = ?`, u.ID) })
		requireNoReason(t, err, service.ErrFailedPrecondition)
		assert.Zero(t, sh.orderCount(t))
		assert.Zero(t, sh.proposedProducts(t))
	})
}

func TestRule_PX15_RejectKeepsReason(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	p, q := sh.mustPropose(t, ctx), sh.mustPropose(t, ctx)
	before := sh.reviewData(t)
	_, err := sh.svc.RejectProposal(sh.orgCtx, p.ID, 1, strings.Repeat("長", 201))
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, sh.reviewData(t))

	long := strings.Repeat("長", 200)
	got, err := sh.svc.RejectProposal(sh.orgCtx, p.ID, 1, long)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.ProposalRejected, got.Status)
	assert.Equal(t, long, got.RejectReason)
	require.NotNil(t, got.Proposer)
	_, err = sh.svc.RejectProposal(sh.orgCtx, q.ID, 1, "")
	require.NoError(t, err)
	mine, err := sh.svc.ListMyProposals(ctx, sh.gb.ID, 0, 0)
	require.NoError(t, err)
	reasons := map[string]string{}
	for _, m := range mine.Proposals {
		reasons[m.ID] = m.RejectReason
		assert.NotNil(t, m.DecidedAt)
		assert.False(t, m.Cancelled || m.Converted)
	}
	assert.Equal(t, map[string]string{p.ID: long, q.ID: ""}, reasons)
	assert.Zero(t, sh.proposedProducts(t))
	assert.Zero(t, sh.orderCount(t))
}

// listed is the flags of the member's one proposal, by both lists.
func (sh *shop) flags(t *testing.T, member context.Context) (cancelled, converted bool) {
	t.Helper()
	mine, err := sh.svc.ListMyProposals(member, sh.gb.ID, 0, 0)
	require.NoError(t, err)
	require.Len(t, mine.Proposals, 1)
	all, err := sh.svc.ListProposals(sh.orgCtx, sh.gb.ID, 0, 0, 0)
	require.NoError(t, err)
	require.Len(t, all.Proposals, 1)
	assert.Equal(t, []bool{mine.Proposals[0].Cancelled, mine.Proposals[0].Converted},
		[]bool{all.Proposals[0].Cancelled, all.Proposals[0].Converted})
	assert.Equal(t, groupbuy.ProposalAccepted, mine.Proposals[0].Status)
	return mine.Proposals[0].Cancelled, mine.Proposals[0].Converted
}

func TestRule_PX17_AcceptedLineGoneIsCancelled(t *testing.T) {
	for name, gone := range map[string]func(t *testing.T, sh *shop, ctx context.Context, productID, specID string){
		"reduced to nothing": func(t *testing.T, sh *shop, ctx context.Context, _, specID string) {
			sh.save(t, ctx, sh.change(service.DesiredQuantity{SpecID: specID, Quantity: 0}))
		},
		"order cancelled": func(t *testing.T, sh *shop, ctx context.Context, _, _ string) {
			var id string
			require.NoError(t, sh.db.Raw(`SELECT id FROM orders`).Scan(&id).Error)
			require.NoError(t, sh.svc.CancelOrder(ctx, id))
		},
		"product deleted": func(t *testing.T, sh *shop, ctx context.Context, productID, specID string) {
			sh.save(t, ctx, sh.change(service.DesiredQuantity{SpecID: specID, Quantity: 0}))
			require.NoError(t, sh.svc.DeleteProduct(sh.orgCtx, productID))
		},
	} {
		t.Run(name, func(t *testing.T) {
			sh := proxyOpen(t)
			_, ctx := sh.buyer(t)
			p := sh.mustPropose(t, ctx)
			sh.save(t, ctx, sh.order(want(sh.snack, 1)))
			got, v := sh.accept(t, p)
			assert.False(t, got.Cancelled || got.Converted)
			var specID string
			for _, it := range v.Order.Items {
				if it.ProductID == got.ProductID {
					specID = it.SpecID
				}
			}
			// A failed line is still a line.
			sh.setItemStatus(t, v.Order.ID, specID, "failed")
			cancelled, _ := sh.flags(t, ctx)
			assert.False(t, cancelled)
			sh.setItemStatus(t, v.Order.ID, specID, "unordered")
			gone(t, sh, ctx, got.ProductID, specID)
			cancelled, converted := sh.flags(t, ctx)
			assert.True(t, cancelled)
			assert.False(t, converted)
			assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM proposals`), "still counted (PX-06)")
		})
	}
}

func TestRule_PX32_ConvertDropsFeeKeepsLine(t *testing.T) {
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	a, b := sh.mustPropose(t, ctx), sh.mustPropose(t, ctx)
	first, _ := sh.accept(t, a)
	second, v := sh.accept(t, b)
	sh.exec(t, `UPDATE order_items SET status = 'ordered' WHERE product_id = ?`, first.ProductID)
	lines := rowsJSON(t, sh.db, without+`order_items r`, "{}")
	payable := v.Amounts.Summary.Payable

	sh.to(t, groupbuy.GroupBuyStatusEnded)
	got, err := sh.svc.ConvertProposedProduct(sh.orgCtx, first.ProductID)
	require.NoError(t, err)
	assert.Equal(t, "", got.ProposedBy)
	assert.Nil(t, got.Proposer)
	assert.Equal(t, 2, got.SortOrder, "after snack and shirt")
	assert.Equal(t, lines, rowsJSON(t, sh.db, without+`order_items r`, "{}"), "price, quantity and status stay")
	view, err := sh.svc.GetGroupBuy(context.Background(), sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"snack", "shirt", "限定玩偶"}, productNames(view.GroupBuy.ListedProducts()))
	mine, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, payable, mine.Amounts.Summary.Payable)
	assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM products WHERE proposed_by = ?`, u.ID), "only that one")

	before := sh.reviewData(t)
	_, err = sh.svc.ConvertProposedProduct(sh.orgCtx, first.ProductID)
	requireNoReason(t, err, service.ErrFailedPrecondition)
	_, err = sh.svc.ConvertProposedProduct(sh.orgCtx, sh.snack.ProductID)
	requireNoReason(t, err, service.ErrFailedPrecondition)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	_, err = sh.svc.ConvertProposedProduct(sh.orgCtx, second.ProductID)
	requireNoReason(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, before, sh.reviewData(t))

	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "draft")
	got, err = sh.svc.ConvertProposedProduct(sh.orgCtx, second.ProductID)
	require.NoError(t, err)
	assert.Equal(t, 3, got.SortOrder)
}

// An order save locks specs and reads proposed_by without locking the
// product, so converting waits for every save under way in the group buy.
func TestRule_PX32_ConvertWaitsForOrderSaves(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	got, _ := sh.accept(t, sh.mustPropose(t, ctx))
	err := sh.behind(t,
		func(tx *gorm.DB) { exec(t, tx, `SELECT 1 FROM group_buys WHERE id = ? FOR SHARE`, sh.gb.ID) },
		func() error { _, err := sh.svc.ConvertProposedProduct(sh.orgCtx, got.ProductID); return err },
		func(tx *gorm.DB) {})
	require.NoError(t, err)
}

func TestRule_PX33_ConvertedIsOrdinary(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	_, other := sh.buyer(t)
	p := sh.mustPropose(t, ctx)
	got, v := sh.accept(t, p)
	line := v.Order.Items[0]
	_, err := sh.svc.ConvertProposedProduct(sh.orgCtx, got.ProductID)
	require.NoError(t, err)

	theirs := sh.save(t, other, sh.order(service.DesiredQuantity{SpecID: line.SpecID, Quantity: 1}))
	assert.Len(t, theirs.Order.Items, 1)
	// Their order was made by the accept, with no pickup chosen yet.
	mine := sh.save(t, ctx, sh.order(service.DesiredQuantity{SpecID: line.SpecID, Quantity: 5}))
	assert.Equal(t, 5, sh.quantityOf(t, mine.Order.ID, line.SpecID))
	sh.exec(t, `DELETE FROM orders WHERE id = ?`, theirs.Order.ID)
	cancelled, converted := sh.flags(t, ctx)
	assert.False(t, cancelled)
	assert.True(t, converted)
}

// Accepting raises what is owed and records no amount_due: the accept letter
// says it (NT-17's exception, PX-35).
func TestRule_NT17_AcceptedProposalNoAmountDue(t *testing.T) {
	sh := proxyOpen(t)
	sh.mailing()
	u, ctx := sh.buyer(t)
	_, v := sh.accept(t, sh.mustPropose(t, ctx))
	require.Positive(t, v.Amounts.Summary.Payable)
	assert.Empty(t, told(t, sh.db, notify.KindAmountDue))
	assert.Equal(t, []string{u.ID}, told(t, sh.db, notify.KindProposalAccepted))
}

func TestRule_PX12_AcceptedLineCostsWhatOrderingDoes(t *testing.T) {
	for name, mode := range map[string]groupbuy.PricingMode{"per item": groupbuy.PricingModePerItem, "whole order": groupbuy.PricingModeWholeOrder} {
		for _, vip := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, VIP %v", name, vip), func(t *testing.T) {
				sh := newShop(t, withPricing(mode))
				sh.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, sh.gb.ID)
				_, _, err := sh.svc.SetGroupBuyVipRate(sh.orgCtx, sh.gb.ID, "0.2")
				require.NoError(t, err)
				listed := sh.addProduct(t, "1234.5", "x")[0]
				a, aCtx := sh.buyer(t)
				b, bCtx := sh.buyer(t)
				if vip {
					require.NoError(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, a.ID))
					require.NoError(t, sh.svc.AddGroupBuyVip(sh.orgCtx, sh.gb.ID, b.ID))
				}
				self := func(items ...service.DesiredQuantity) service.SaveMyOrderInput {
					in := sh.order(items...)
					in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeSelf}
					return in
				}
				ordered := sh.save(t, aCtx, self(want(sh.s, 1), want(listed, 3)))
				sh.save(t, bCtx, self(want(sh.s, 1)))
				p := sh.mustPropose(t, bCtx, func(in *service.ProposeInput) {
					in.Proposal.PriceOriginal, in.Proposal.Quantity = "1234.5", 3
				})
				_, accepted := sh.accept(t, p)

				line := func(v *service.OrderView, productIsListed bool) []any {
					for _, it := range v.Order.Items {
						if it.SpecID != sh.s.ID {
							return []any{it.UnitPrice, it.Quantity, it.Status}
						}
					}
					return nil
				}
				assert.Equal(t, line(ordered, true), line(accepted, false))
				assert.Equal(t, vip, accepted.Order.VIP)
				assert.Equal(t, ordered.Amounts, accepted.Amounts)
				stored, err := sh.svc.GetMyGroupBuyOrder(bCtx, sh.gb.ID)
				require.NoError(t, err)
				assert.Equal(t, ordered.Amounts, stored.Amounts)
			})
		}
	}
}

func TestRule_OR21_AcceptRefusedAboveTheLimit(t *testing.T) {
	for name, mode := range map[string]groupbuy.PricingMode{"per item": groupbuy.PricingModePerItem, "whole order": groupbuy.PricingModeWholeOrder} {
		t.Run(name, func(t *testing.T) {
			sh := newShop(t, withPricing(mode))
			sh.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, sh.gb.ID)
			_, ctx := sh.buyer(t)
			// 40000 yen is 10,000 dollars; 100,000 of them is the limit.
			p := sh.mustPropose(t, ctx, func(in *service.ProposeInput) {
				in.Proposal.PriceOriginal, in.Proposal.Quantity = "40000", 100000
			})
			in := sh.order(want(sh.s, 1))
			sh.save(t, ctx, in)
			before := sh.reviewData(t)
			_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
			require.ErrorIs(t, err, service.ErrInvalidArgument, "with the 25 dollars there already")
			assert.Equal(t, before, sh.reviewData(t))
			sh.exec(t, `DELETE FROM orders`)
			_, v := sh.accept(t, p)
			assert.EqualValues(t, 1_000_000_000, v.Amounts.Goods)
		})
	}
}
