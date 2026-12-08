package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// TestRule_AZ01_GroupBuyIdOfAnotherGroupBuy covers the management RPCs that
// take only a group buy ID: the organizer runs A (as its creator, so the
// creator-only RPCs pass their role check) and calls each with the ID of B,
// which belongs to the stranger. B as a draft is invisible to them, so
// NotFound; B open is visible but not theirs, so PermissionDenied. B never
// changes.
func TestRule_AZ01_GroupBuyIdOfAnotherGroupBuy(t *testing.T) {
	e := newLCEnv(t)
	e.create(t, nil) // A: the organizer's own group buy
	b, err := e.svc.CreateGroupBuy(e.strangerCtx, fullSettings())
	require.NoError(t, err)
	bID := b.GroupBuy.ID
	_, err = e.svc.AddProduct(e.strangerCtx, bID, matcha())
	require.NoError(t, err)

	calls := map[string]func() error{
		"UpdateGroupBuy": func() error {
			_, _, err := e.svc.UpdateGroupBuy(e.orgCtx, bID, withSettings(func(in *service.GroupBuySettingsInput) { in.Title = "搶走" }))
			return err
		},
		"UpdateGroupBuyStatus": func() error {
			_, err := e.svc.UpdateGroupBuyStatus(e.orgCtx, bID, groupbuy.GroupBuyStatusEnded, nil, false)
			return err
		},
		"DeleteGroupBuy": func() error { return e.svc.DeleteGroupBuy(e.orgCtx, bID) },
		"TransferGroupBuy": func() error {
			_, err := e.svc.TransferGroupBuy(e.orgCtx, bID, e.org.ID)
			return err
		},
		"CreateManagerInvite": func() error {
			_, _, err := e.svc.CreateManagerInvite(e.orgCtx, bID, nil)
			return err
		},
		"RemoveManager": func() error { return e.svc.RemoveManager(e.orgCtx, bID, e.stranger.ID) },
		"BatchAddProducts": func() error {
			_, err := e.svc.BatchAddProducts(e.orgCtx, bID, batchOf("搶走"), false)
			return err
		},
	}

	before := func() *service.GroupBuyView {
		v, err := e.svc.GetGroupBuy(e.strangerCtx, bID)
		require.NoError(t, err)
		return v
	}

	for _, phase := range []struct {
		status groupbuy.GroupBuyStatus
		want   error
	}{
		{groupbuy.GroupBuyStatusDraft, service.ErrNotFound},
		{groupbuy.GroupBuyStatusActive, service.ErrPermissionDenied},
	} {
		e.setStatus(t, bID, phase.status)
		snapshot := before()
		for name, call := range calls {
			assert.ErrorIs(t, call(), phase.want, "%s on B while B is %v", name, phase.status)
		}
		after := before()
		assert.Equal(t, snapshot.GroupBuy.Title, after.GroupBuy.Title, "B keeps its title")
		assert.Equal(t, snapshot.GroupBuy.Status, after.GroupBuy.Status, "B keeps its status")
		assert.Equal(t, snapshot.GroupBuy.CreatorID, after.GroupBuy.CreatorID, "B keeps its creator")
		assert.Len(t, after.GroupBuy.Products, 1, "B gains no products")
		assert.Empty(t, after.Invites, "B gets no invite")
	}
}
