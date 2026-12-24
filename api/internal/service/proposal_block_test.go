package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestRule_PX34_PendingProposalsBlock(t *testing.T) {
	e := newGBEnv(t)
	member := fixtures.User(t, e.db, "member", user.RoleUser)
	// A group buy with no orders, open, then closed, with one proposal.
	with := func(status string) string {
		id := e.create(t, nil)
		_, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
		require.NoError(t, err)
		e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
		e.setStatus(t, id, groupbuy.GroupBuyStatusEnded)
		var by any
		if status != "pending" {
			by = e.org.ID
		}
		require.NoError(t, e.db.Exec(`INSERT INTO proposals (id, group_buy_id, user_id, name, price_original, source_currency, quantity,
				status, decided_by, decided_at, created_at, updated_at)
			VALUES (?, ?, ?, 'n', 1, 'JPY', 1, ?, ?, CASE WHEN ? <> 'pending' THEN now() END, now(), now())`,
			fixtures.ID("proposal-"+id), id, member.ID, status, by, status).Error)
		return id
	}
	changes := map[string]func(*service.GroupBuySettingsInput){
		"currency":     func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "KRW" },
		"pricing mode": func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder },
	}

	id := with("pending")
	before := e.snapshot(t, id)
	for name, change := range changes {
		_, _, err := e.update(id, change)
		require.ErrorIs(t, err, service.ErrFailedPrecondition, name)
		assert.Contains(t, err.Error(), "待審核的提出", name)
	}
	_, err := e.svc.UpdateGroupBuyStatus(e.orgCtx, id, groupbuy.GroupBuyStatusDraft, nil, false)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "待審核的提出")
	err = e.svc.DeleteGroupBuy(e.orgCtx, id)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "待審核的提出")
	assert.Equal(t, before, e.snapshot(t, id), "nothing changed")
	_, _, err = e.update(id, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.24" })
	require.NoError(t, err, "the rate can still change")
	e.setStatus(t, id, groupbuy.GroupBuyStatusArchived) // archiving is the way out

	// What has been decided holds nothing back.
	for _, status := range []string{"accepted", "rejected"} {
		id := with(status)
		for name, change := range changes {
			_, _, err := e.update(id, change)
			require.NoError(t, err, "%s, %s", status, name)
		}
		e.setStatus(t, id, groupbuy.GroupBuyStatusDraft)
		require.NoError(t, e.svc.DeleteGroupBuy(e.orgCtx, id), status)
	}
}

// The lock a proposal takes on its group buy is what the refusals above rest
// on: without it a proposal made while the currency changes, or while the
// group buy goes back to draft, is stored under what no longer holds.
func TestRule_PX34_ProposingWaitsForTheGroupBuy(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newGBEnv(t)
	member := fixtures.AuthContext(fixtures.User(t, e.db, "member", user.RoleUser))
	changes := map[string]func(id string) error{
		"currency": func(id string) error {
			_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "KRW" })
			return err
		},
		"back to draft": func(id string) error {
			_, err := e.svc.UpdateGroupBuyStatus(e.orgCtx, id, groupbuy.GroupBuyStatusDraft, nil, false)
			return err
		},
	}
	for name, change := range changes {
		for range 30 {
			id := e.create(t, nil)
			_, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
			require.NoError(t, err)
			require.NoError(t, e.db.Exec(`UPDATE group_buys SET proposals_open = true WHERE id = ?`, id).Error)
			e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
			contact := lineContact
			// Either may be refused; which comes first is not fixed.
			together(
				func() error {
					_, err := e.svc.ProposeProduct(member, service.ProposeInput{GroupBuyID: id, Proposal: thing(), Contact: &contact, NoticeAgreed: true})
					return err
				},
				func() error { return change(id) })
			var stale int
			require.NoError(t, e.db.Raw(`SELECT count(*) FROM proposals p JOIN group_buys g ON g.id = p.group_buy_id
				WHERE g.id = ? AND p.status = 'pending' AND (g.status = 'draft' OR g.source_currency <> p.source_currency)`, id).Scan(&stale).Error)
			require.Zero(t, stale, "%s: a proposal slipped in", name)
		}
	}
}
