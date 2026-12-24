package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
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
