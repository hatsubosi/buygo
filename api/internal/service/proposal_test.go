package service_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// proxyOpen is the shop taking proposals.
func proxyOpen(t *testing.T) *shop {
	t.Helper()
	sh := newShop(t)
	sh.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, sh.gb.ID)
	return sh
}

func (sh *shop) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	require.NoError(t, sh.db.Exec(sql, args...).Error)
}

func thing() service.ProposalInput {
	return service.ProposalInput{URL: "https://shop.example/item", Name: "限定玩偶", SpecName: "紅", PriceOriginal: "1200.50", Quantity: 2, Note: "有貨再買"}
}

// propose is the input of a proposal that carries a contact.
func (sh *shop) proposal(change ...func(*service.ProposeInput)) service.ProposeInput {
	contact := lineContact
	in := service.ProposeInput{GroupBuyID: sh.gb.ID, Proposal: thing(), Contact: &contact}
	for _, c := range change {
		c(&in)
	}
	return in
}

func (sh *shop) mustPropose(t *testing.T, ctx context.Context, change ...func(*service.ProposeInput)) *groupbuy.Proposal {
	t.Helper()
	p, err := sh.svc.ProposeProduct(ctx, sh.proposal(change...))
	require.NoError(t, err)
	return p
}

// proposalData is everything the two tables hold.
func (sh *shop) proposalData(t *testing.T) string {
	t.Helper()
	return rowsJSON(t, sh.db, without+`proposals r`, "{}") +
		rowsJSON(t, sh.db, `SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.group_buy_id, r.user_id), '[]')::text FROM proposers r`)
}

func requireNoReason(t *testing.T, err error, sentinel error) {
	t.Helper()
	require.ErrorIs(t, err, sentinel)
	reason, has := domainerr.ReasonOf(err)
	assert.False(t, has, reason)
}

func TestRule_PX02_ProposeOnlyWhileOpenAndSwitchedOn(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	refused := func(name string, ctx context.Context, sentinel error, reason string) {
		t.Helper()
		before := sh.proposalData(t)
		_, err := sh.svc.ProposeProduct(ctx, sh.proposal())
		if reason == "" {
			requireNoReason(t, err, sentinel)
		} else {
			requireReason(t, err, sentinel, reason)
		}
		assert.Equal(t, before, sh.proposalData(t), name)
	}
	refused("signed out", context.Background(), service.ErrUnauthorized, "")
	sh.mustPropose(t, ctx)
	sh.mustPropose(t, sh.orgCtx) // the organizer may propose too

	sh.exec(t, `UPDATE group_buys SET proposals_open = false`)
	refused("switched off", ctx, service.ErrFailedPrecondition, "")
	sh.exec(t, `UPDATE group_buys SET proposals_open = true, deadline = ?`, sh.clk.Now())
	refused("past the deadline", ctx, service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	sh.exec(t, `UPDATE group_buys SET deadline = NULL`)
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	refused("closed", ctx, service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "draft")
	refused("draft, member", ctx, service.ErrNotFound, "")
	refused("draft, organizer", sh.orgCtx, service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "archived")
	refused("archived, member", ctx, service.ErrNotFound, "")
	refused("archived, organizer", sh.orgCtx, service.ErrFailedPrecondition, domainerr.ReasonNotOpen)

	in := sh.proposal(func(in *service.ProposeInput) { in.GroupBuyID = fixtures.ID("no-group-buy") })
	_, err := sh.svc.ProposeProduct(ctx, in)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestRule_PX03_ProposalFields(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	long := func(n int) string { return strings.Repeat("長", n) }
	url := func(n int) string { return "https://a.example/" + strings.Repeat("a", n-len("https://a.example/")) }
	for name, change := range map[string]func(*service.ProposalInput){
		"no url":          func(p *service.ProposalInput) { p.URL = "" },
		"http":            func(p *service.ProposalInput) { p.URL = "http://shop.example" },
		"url too long":    func(p *service.ProposalInput) { p.URL = url(2001) },
		"no name":         func(p *service.ProposalInput) { p.Name = "  " },
		"name too long":   func(p *service.ProposalInput) { p.Name = long(101) },
		"spec too long":   func(p *service.ProposalInput) { p.SpecName = long(51) },
		"note too long":   func(p *service.ProposalInput) { p.Note = long(501) },
		"no price":        func(p *service.ProposalInput) { p.PriceOriginal = "" },
		"negative price":  func(p *service.ProposalInput) { p.PriceOriginal = "-1" },
		"three decimals":  func(p *service.ProposalInput) { p.PriceOriginal = "1.234" },
		"no quantity":     func(p *service.ProposalInput) { p.Quantity = 0 },
		"quantity beyond": func(p *service.ProposalInput) { p.Quantity = 100001 },
	} {
		in := sh.proposal()
		change(&in.Proposal)
		_, err := sh.svc.ProposeProduct(ctx, in)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
	}
	assert.Zero(t, sh.scalar(t, `SELECT count(*) FROM proposals`)+sh.scalar(t, `SELECT count(*) FROM proposers`))

	p := sh.mustPropose(t, ctx, func(in *service.ProposeInput) {
		in.Proposal = service.ProposalInput{URL: url(2000), Name: " " + long(100) + " ", SpecName: long(50), Note: long(500), PriceOriginal: "0", Quantity: 100000}
	})
	assert.Equal(t, url(2000), p.URL)
	assert.Equal(t, long(100), p.Name)
	assert.Equal(t, long(50), p.SpecName)
	assert.Equal(t, long(500), p.Note)
	assert.Equal(t, "0", p.PriceOriginal.String())
	assert.Equal(t, 100000, p.Quantity)
	assert.Equal(t, "JPY", p.SourceCurrency, "the group buy's, not the member's")
	assert.Equal(t, groupbuy.ProposalPending, p.Status)
	assert.Equal(t, 1, p.Version)
	assert.Nil(t, p.Proposer)

	short := sh.mustPropose(t, ctx, func(in *service.ProposeInput) {
		in.Proposal = service.ProposalInput{URL: "https://a.example", Name: "n", PriceOriginal: "1200.50", Quantity: 1}
	})
	assert.Equal(t, "", short.SpecName)
	assert.Equal(t, "1200.5", short.PriceOriginal.String())
}

// proposer is the member's proposers row.
func (sh *shop) proposerContact(t *testing.T, userID string) (platform, handle string, agreed *time.Time) {
	t.Helper()
	var row struct {
		ContactPlatform, ContactHandle string
		NoticeAgreedAt                 *time.Time
	}
	require.NoError(t, sh.db.Raw(`SELECT contact_platform, contact_handle, notice_agreed_at FROM proposers WHERE user_id = ?`, userID).Scan(&row).Error)
	return row.ContactPlatform, row.ContactHandle, row.NoticeAgreedAt
}

func TestRule_PX04_ContactAndNotice(t *testing.T) {
	bare := func(in *service.ProposeInput) { in.Contact = nil }
	discord := func(in *service.ProposeInput) {
		in.Contact = &service.ContactInput{Platform: "discord", Handle: " new "}
	}
	t.Run("contact", func(t *testing.T) {
		sh := proxyOpen(t)
		u, ctx := sh.buyer(t)
		_, err := sh.svc.ProposeProduct(ctx, sh.proposal(bare))
		require.ErrorIs(t, err, service.ErrInvalidArgument, "nothing to reach them by")
		for _, c := range []service.ContactInput{{Platform: "fax", Handle: "x"}, {Platform: "line", Handle: " "}} {
			_, err = sh.svc.ProposeProduct(ctx, sh.proposal(func(in *service.ProposeInput) { in.Contact = &c }))
			require.ErrorIs(t, err, service.ErrInvalidArgument, c.Platform)
		}
		assert.Zero(t, sh.scalar(t, `SELECT count(*) FROM proposers`))

		// The order's contact, when none is carried.
		sh.save(t, ctx, sh.order(want(sh.snack, 1)))
		order := rowsJSON(t, sh.db, without+`orders r`, "{}")
		sh.mustPropose(t, ctx, bare)
		platform, handle, _ := sh.proposerContact(t, u.ID)
		assert.Equal(t, []string{"line", "@buyer"}, []string{platform, handle})
		// A carried one replaces it, and the earlier proposal's beats the order's.
		sh.mustPropose(t, ctx, discord)
		sh.mustPropose(t, ctx, bare)
		platform, handle, _ = sh.proposerContact(t, u.ID)
		assert.Equal(t, []string{"discord", "new"}, []string{platform, handle})
		assert.Equal(t, order, rowsJSON(t, sh.db, without+`orders r`, "{}"), "proposing changes no order")
		assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM orders`))
	})

	t.Run("notice", func(t *testing.T) {
		sh := proxyOpen(t)
		sh.exec(t, `UPDATE group_buys SET notice_text = '注意'`)
		u, ctx := sh.buyer(t)
		_, err := sh.svc.ProposeProduct(ctx, sh.proposal())
		requireReason(t, err, service.ErrInvalidArgument, domainerr.ReasonNoticeRequired)
		assert.Zero(t, sh.scalar(t, `SELECT count(*) FROM proposals`)+sh.scalar(t, `SELECT count(*) FROM proposers`))
		sh.mustPropose(t, ctx, func(in *service.ProposeInput) { in.NoticeAgreed = true })
		_, _, agreed := sh.proposerContact(t, u.ID)
		require.NotNil(t, agreed)
		assert.True(t, agreed.Equal(sh.clk.Now()))
		sh.clk.Advance(time.Minute)
		sh.mustPropose(t, ctx) // once is enough
		_, _, again := sh.proposerContact(t, u.ID)
		assert.True(t, again.Equal(*agreed), "the first time stays")

		// Agreed with the order.
		m, mctx := sh.buyer(t)
		in := sh.order(want(sh.snack, 1))
		in.NoticeAgreed = true
		sh.save(t, mctx, in)
		at := sh.clk.Now()
		sh.clk.Advance(time.Minute)
		sh.mustPropose(t, mctx, bare)
		_, _, agreed = sh.proposerContact(t, m.ID)
		require.NotNil(t, agreed)
		assert.True(t, agreed.Equal(at), "when they agreed, not when they proposed")

		// Proposed before there was a notice, agreed later with the order.
		sh.exec(t, `UPDATE group_buys SET notice_text = ''`)
		l, lctx := sh.buyer(t)
		sh.mustPropose(t, lctx)
		sh.exec(t, `UPDATE group_buys SET notice_text = '注意'`)
		late := sh.order(want(sh.snack, 1))
		late.NoticeAgreed = true
		sh.save(t, lctx, late)
		at = sh.clk.Now()
		sh.clk.Advance(time.Minute)
		sh.mustPropose(t, lctx, bare)
		_, _, agreed = sh.proposerContact(t, l.ID)
		require.NotNil(t, agreed)
		assert.True(t, agreed.Equal(at), "the order's time, onto the row already there")

		// An order a manager made has no agreement.
		n, nctx := sh.buyer(t)
		sh.mustAdjust(t, n, &lineContact, want(sh.snack, 1))
		_, err = sh.svc.ProposeProduct(nctx, sh.proposal(bare))
		requireReason(t, err, service.ErrInvalidArgument, domainerr.ReasonNoticeRequired)
	})
}

func TestRule_PX05_PendingLimit(t *testing.T) {
	sh := proxyOpen(t)
	sh.exec(t, `UPDATE group_buys SET proposal_pending_limit = 2`)
	u, ctx := sh.buyer(t)
	_, other := sh.buyer(t)
	sh.proposerRow(t, u.ID)
	sh.proposalRow(t, u.ID, "rejected", "")
	sh.proposalRow(t, u.ID, "accepted", "")
	sh.mustPropose(t, ctx)
	sh.mustPropose(t, ctx)
	_, err := sh.svc.ProposeProduct(ctx, sh.proposal())
	require.ErrorIs(t, err, service.ErrResourceExhausted)
	sh.mustPropose(t, other)
	// A lower limit leaves what is there and stops the next.
	sh.exec(t, `UPDATE group_buys SET proposal_pending_limit = 1`)
	_, err = sh.svc.ProposeProduct(ctx, sh.proposal())
	require.ErrorIs(t, err, service.ErrResourceExhausted)
	assert.Equal(t, 2, sh.scalar(t, `SELECT count(*) FROM proposals WHERE user_id = ? AND status = 'pending'`, u.ID))
}

func TestRule_PX05_ConcurrentProposalsStayWithinLimit(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := proxyOpen(t)
	const limit, senders = 3, 12
	sh.exec(t, `UPDATE group_buys SET proposal_pending_limit = ?`, limit)
	race := func(t *testing.T, ctx context.Context, userID string) {
		t.Helper()
		var wg sync.WaitGroup
		errs := make([]error, senders)
		start := make(chan struct{})
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = sh.svc.ProposeProduct(ctx, sh.proposal())
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				assert.ErrorIs(t, err, service.ErrResourceExhausted)
			}
		}
		assert.Equal(t, limit, sh.scalar(t, `SELECT count(*) FROM proposals WHERE user_id = ?`, userID))
	}
	u, ctx := sh.buyer(t)
	race(t, ctx, u.ID) // the very first ones
	// And with the row there already, where only its lock makes them queue.
	for range 4 {
		sh.exec(t, `DELETE FROM proposals`)
		race(t, ctx, u.ID)
	}

	tx := sh.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec(`SELECT 1 FROM proposers WHERE user_id = ? FOR UPDATE`, u.ID).Error)
	sh.exec(t, `DELETE FROM proposals`)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := sh.svc.ProposeProduct(short, sh.proposal())
	require.Error(t, err, "it waits for the member's row")
}

func TestRule_PX06_HundredPerPersonPerGroupBuy(t *testing.T) {
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	_, other := sh.buyer(t)
	sh.proposerRow(t, u.ID)
	for i := range 99 {
		sh.proposalRow(t, u.ID, []string{"rejected", "accepted"}[i%2], "")
	}
	last := sh.mustPropose(t, ctx)
	_, err := sh.svc.ProposeProduct(ctx, sh.proposal())
	require.ErrorIs(t, err, service.ErrResourceExhausted)
	assert.Contains(t, err.Error(), "100")
	sh.mustPropose(t, other)
	require.NoError(t, sh.svc.WithdrawMyProposal(ctx, last.ID))
	sh.mustPropose(t, ctx) // a withdrawn one does not count
}

func edited() service.ProposalInput {
	return service.ProposalInput{URL: "https://shop.example/other", Name: "改過", PriceOriginal: "9", Quantity: 5}
}

func TestRule_PX07_EditAndWithdrawWhilePending(t *testing.T) {
	sh := proxyOpen(t)
	u, ctx := sh.buyer(t)
	p := sh.mustPropose(t, ctx)
	sh.exec(t, `UPDATE group_buys SET proposals_open = false`) // both still work
	sh.clk.Advance(time.Minute)

	bad := edited()
	bad.Quantity = 0
	_, err := sh.svc.UpdateMyProposal(ctx, p.ID, bad)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	got, err := sh.svc.UpdateMyProposal(ctx, p.ID, edited())
	require.NoError(t, err)
	assert.Equal(t, []string{"https://shop.example/other", "改過", "", "9", "", "JPY"},
		[]string{got.URL, got.Name, got.SpecName, got.PriceOriginal.String(), got.Note, got.SourceCurrency})
	assert.Equal(t, 5, got.Quantity)
	assert.Equal(t, 2, got.Version)
	assert.True(t, got.CreatedAt.Equal(p.CreatedAt))
	assert.True(t, got.UpdatedAt.Equal(sh.clk.Now()))

	require.NoError(t, sh.svc.WithdrawMyProposal(ctx, p.ID))
	assert.Zero(t, sh.scalar(t, `SELECT count(*) FROM proposals`), "the row is gone")
	assert.Equal(t, 1, sh.scalar(t, `SELECT count(*) FROM proposers`), "the contact stays")
	require.ErrorIs(t, sh.svc.WithdrawMyProposal(ctx, p.ID), service.ErrNotFound)

	for _, status := range []string{"accepted", "rejected"} {
		id := sh.proposalRow(t, u.ID, status, "")
		before := sh.proposalData(t)
		_, err := sh.svc.UpdateMyProposal(ctx, id, edited())
		requireNoReason(t, err, service.ErrFailedPrecondition)
		requireNoReason(t, sh.svc.WithdrawMyProposal(ctx, id), service.ErrFailedPrecondition)
		assert.Equal(t, before, sh.proposalData(t), status)
	}
}

func TestRule_PX07_WithdrawAfterCloseButNoEdit(t *testing.T) {
	for name, end := range map[string]func(sh *shop, t *testing.T){
		"closed": func(sh *shop, t *testing.T) { sh.to(t, groupbuy.GroupBuyStatusEnded) },
		"past the deadline": func(sh *shop, t *testing.T) {
			sh.exec(t, `UPDATE group_buys SET deadline = ?`, sh.clk.Now())
		},
	} {
		t.Run(name, func(t *testing.T) {
			sh := proxyOpen(t)
			_, ctx := sh.buyer(t)
			p := sh.mustPropose(t, ctx)
			end(sh, t)
			before := sh.proposalData(t)
			_, err := sh.svc.UpdateMyProposal(ctx, p.ID, edited())
			requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
			assert.Equal(t, before, sh.proposalData(t))
			require.NoError(t, sh.svc.WithdrawMyProposal(ctx, p.ID))
			assert.Zero(t, sh.scalar(t, `SELECT count(*) FROM proposals`))
		})
	}
}

func TestRule_PX07_WithdrawNotWhenArchived(t *testing.T) {
	sh := proxyOpen(t)
	_, ctx := sh.buyer(t)
	p := sh.mustPropose(t, ctx)
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	before := sh.proposalData(t)
	requireNoReason(t, sh.svc.WithdrawMyProposal(ctx, p.ID), service.ErrFailedPrecondition)
	_, err := sh.svc.UpdateMyProposal(ctx, p.ID, edited())
	requireReason(t, err, service.ErrFailedPrecondition, domainerr.ReasonNotOpen)
	assert.Equal(t, before, sh.proposalData(t))
}

func TestRule_PX22_ProposalAccess(t *testing.T) {
	sh := proxyOpen(t)
	a, aCtx := sh.buyer(t)
	_, bCtx := sh.buyer(t)
	manager := fixtures.User(t, sh.db, "manager", user.RoleUser)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, manager.ID)
	admin := fixtures.User(t, sh.db, "admin", user.RoleSysAdmin)
	runners := map[string]context.Context{"creator": sh.orgCtx, "manager": fixtures.AuthContext(manager), "sysadmin": fixtures.AuthContext(admin)}

	_, err := sh.svc.ListProposals(bCtx, sh.gb.ID, 0, 0, 0)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "with nothing proposed")
	p := sh.mustPropose(t, aCtx)
	sh.clk.Advance(time.Minute)
	mine := sh.mustPropose(t, bCtx)
	before := sh.proposalData(t)

	writes := map[string]func(ctx context.Context, id string) error{
		"update": func(ctx context.Context, id string) error {
			_, err := sh.svc.UpdateMyProposal(ctx, id, edited())
			return err
		},
		"withdraw": func(ctx context.Context, id string) error { return sh.svc.WithdrawMyProposal(ctx, id) },
	}
	for name, write := range writes {
		missing := write(bCtx, fixtures.ID("no-proposal"))
		require.ErrorIs(t, missing, service.ErrNotFound, name)
		assert.Equal(t, missing, write(bCtx, p.ID), "%s: another's answers like a missing one", name)
		for who, ctx := range runners {
			require.ErrorIs(t, write(ctx, p.ID), service.ErrPermissionDenied, "%s by the %s", name, who)
		}
		require.ErrorIs(t, write(context.Background(), p.ID), service.ErrUnauthorized, name)
	}
	assert.Equal(t, before, sh.proposalData(t))

	reviews := map[string]func(ctx context.Context, id string) error{
		"accept": func(ctx context.Context, id string) error {
			_, _, err := sh.svc.AcceptProposal(ctx, service.AcceptProposalInput{ProposalID: id, ExpectedVersion: 1, Name: "n", PriceOriginal: "1", Quantity: 1})
			return err
		},
		"reject": func(ctx context.Context, id string) error {
			_, err := sh.svc.RejectProposal(ctx, id, 1, "")
			return err
		},
	}
	for name, review := range reviews {
		missing := review(bCtx, fixtures.ID("no-proposal"))
		require.ErrorIs(t, missing, service.ErrNotFound, name)
		assert.Equal(t, missing, review(bCtx, p.ID), "%s: another's answers like a missing one", name)
		require.ErrorIs(t, review(aCtx, p.ID), service.ErrPermissionDenied, "%s one's own", name)
		require.ErrorIs(t, review(context.Background(), p.ID), service.ErrUnauthorized, name)
		require.ErrorIs(t, review(sh.orgCtx, fixtures.ID("no-proposal")), service.ErrNotFound, name)
	}
	assert.Equal(t, before, sh.proposalData(t))

	own, err := sh.svc.ListMyProposals(bCtx, sh.gb.ID, 0, 0)
	require.NoError(t, err)
	require.Len(t, own.Proposals, 1)
	assert.Equal(t, mine.ID, own.Proposals[0].ID)
	assert.Nil(t, own.Proposals[0].Proposer)
	_, err = sh.svc.ListProposals(bCtx, sh.gb.ID, 0, 0, 0)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	_, err = sh.svc.ListProposals(context.Background(), sh.gb.ID, 0, 0, 0)
	require.ErrorIs(t, err, service.ErrUnauthorized)
	_, err = sh.svc.ListMyProposals(context.Background(), sh.gb.ID, 0, 0)
	require.ErrorIs(t, err, service.ErrUnauthorized)
	_, err = sh.svc.ListProposals(sh.orgCtx, fixtures.ID("no-group-buy"), 0, 0, 0)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = sh.svc.ListMyProposals(aCtx, fixtures.ID("no-group-buy"), 0, 0)
	require.ErrorIs(t, err, service.ErrNotFound)

	for who, ctx := range runners {
		all, err := sh.svc.ListProposals(ctx, sh.gb.ID, 0, 0, 0)
		require.NoError(t, err, who)
		require.Len(t, all.Proposals, 2, who)
		require.NotNil(t, all.Proposals[0].Proposer, who)
		assert.Equal(t, a.ID, all.Proposals[0].Proposer.ID, who)
	}

	// A draft is hidden from members.
	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo, "draft")
	_, err = sh.svc.ListMyProposals(aCtx, sh.gb.ID, 0, 0)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = sh.svc.ListProposals(aCtx, sh.gb.ID, 0, 0, 0)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestListMyProposals(t *testing.T) {
	sh := proxyOpen(t)
	sh.exec(t, `UPDATE group_buys SET notice_text = '注意'`)
	_, ctx := sh.buyer(t)
	list := func() *service.MyProposals {
		t.Helper()
		got, err := sh.svc.ListMyProposals(ctx, sh.gb.ID, 0, 0)
		require.NoError(t, err)
		return got
	}
	empty := list()
	assert.Empty(t, empty.Proposals)
	assert.False(t, empty.HasContact)
	assert.False(t, empty.NoticeAgreed)
	var newest []string
	for i := range 3 {
		sh.clk.Advance(time.Minute)
		p := sh.mustPropose(t, ctx, func(in *service.ProposeInput) {
			in.Proposal.Name = fmt.Sprint("n", i)
			in.NoticeAgreed = true
		})
		newest = append([]string{p.Name}, newest...)
	}
	got := list()
	var names []string
	for _, p := range got.Proposals {
		names = append(names, p.Name)
	}
	assert.Equal(t, newest, names, "newest first")
	assert.True(t, got.HasContact)
	assert.True(t, got.NoticeAgreed)

	// Archived, without an order, they no longer see the group buy (GB-06).
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	_, err := sh.svc.ListMyProposals(ctx, sh.gb.ID, 0, 0)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, orderCtx := sh.buyer(t)
	sh.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo+`, notice_text = ''`, "open")
	sh.save(t, orderCtx, sh.order(want(sh.snack, 1)))
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	ordered, err := sh.svc.ListMyProposals(orderCtx, sh.gb.ID, 0, 0)
	require.NoError(t, err)
	assert.True(t, ordered.HasContact, "the order's")
}

func TestListProposals(t *testing.T) {
	sh := proxyOpen(t)
	u, _ := sh.buyer(t)
	sh.proposerRow(t, u.ID)
	add := func(name, status string) {
		sh.clk.Advance(time.Minute)
		id := sh.proposalRow(t, u.ID, status, "")
		sh.exec(t, `UPDATE proposals SET name = ? WHERE id = ?`, name, id)
	}
	add("rejected-old", "rejected")
	add("waiting-old", "pending")
	add("accepted-new", "accepted")
	add("waiting-new", "pending")
	get := func(status groupbuy.ProposalStatus, limit, offset int) ([]string, int, int) {
		t.Helper()
		got, err := sh.svc.ListProposals(sh.orgCtx, sh.gb.ID, status, limit, offset)
		require.NoError(t, err)
		names := []string{}
		for _, p := range got.Proposals {
			names = append(names, p.Name)
		}
		return names, got.Total, got.Pending
	}
	names, total, pending := get(0, 0, 0)
	assert.Equal(t, []string{"waiting-old", "waiting-new", "accepted-new", "rejected-old"}, names)
	assert.Equal(t, []int{4, 2}, []int{total, pending})
	names, total, pending = get(groupbuy.ProposalRejected, 0, 0)
	assert.Equal(t, []string{"rejected-old"}, names)
	assert.Equal(t, []int{1, 2}, []int{total, pending})
	names, total, _ = get(0, 2, 1)
	assert.Equal(t, []string{"waiting-new", "accepted-new"}, names)
	assert.Equal(t, 4, total)
	_, err := sh.svc.ListProposals(sh.orgCtx, sh.gb.ID, 9, 0, 0)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
}

// Somebody who has deleted themselves leaves nothing behind (AU-19), and
// what is listed of them carries no name.
func TestRule_PX38_NothingIsWrittenAfterDeletion(t *testing.T) {
	e := newAccEnv(t)
	e.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, e.gb.ID)
	me, ctx := e.buyer(t)
	require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))
	_, err := e.svc.ProposeProduct(ctx, e.proposal())
	require.ErrorIs(t, err, service.ErrUnauthorized)
	assert.Zero(t, e.scalar(t, `SELECT count(*) FROM proposals`)+e.scalar(t, `SELECT count(*) FROM proposers`))
}
