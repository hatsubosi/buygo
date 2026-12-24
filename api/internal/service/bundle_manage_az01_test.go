package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// Every management RPC of an opened bundle refuses the ids of a group buy the
// caller does not manage, and leaves everything as it was.
func TestRule_AZ01_ForeignIdsRejected_BundleManagement(t *testing.T) {
	sh := newBoxShop(t)
	_, member := sh.buyer(t)
	id := sh.openBy(t, member, want(sh.a, 1))
	other := &boxShop{shop: newShopIn(t, sh.db, "other")}
	addBox(t, other.shop)
	seen := seenBundle(id, uuid.NewString(), 0, nil)

	calls := map[string]func(ctx context.Context, bundleID string) error{
		"AdvanceBundles": func(ctx context.Context, bundleID string) error {
			s := *seen
			s.BundleID = bundleID
			_, err := sh.svc.AdvanceBundles(ctx, service.AdvanceBundlesInput{GroupBuyID: sh.gb.ID, From: unordered, To: ordered,
				Bundles: []service.BundleAdvance{{BundleID: bundleID, Seen: &s}}})
			return err
		},
		"FailBundle": func(ctx context.Context, bundleID string) error {
			_, err := sh.svc.FailBundle(ctx, bundleID, true)
			return err
		},
		"ChangeBundleOwner": func(ctx context.Context, bundleID string) error {
			s := *seen
			s.BundleID = bundleID
			_, err := sh.svc.ChangeBundleOwner(ctx, service.ChangeBundleOwnerInput{BundleID: bundleID, UserID: seen.OwnerUserID, Seen: &s})
			return err
		},
		"PreviewBundleChange an owner": func(ctx context.Context, bundleID string) error {
			_, err := sh.svc.PreviewBundleChange(ctx, service.BundleChangeInput{ChangeBundleID: bundleID, UserID: seen.OwnerUserID})
			return err
		},
	}
	var item string
	require.NoError(t, sh.db.Raw(`SELECT id FROM order_items WHERE bundle_id = ?`, id).Scan(&item).Error)
	for name, call := range map[string]func(ctx context.Context, itemID string) error{
		"MoveBundleItem": func(ctx context.Context, itemID string) error {
			_, err := sh.svc.MoveBundleItem(ctx, service.MoveBundleItemInput{ItemID: itemID, Quantity: 1, ToUserID: seen.OwnerUserID,
				ExpectedFromUserID: seen.OwnerUserID, ExpectedOwnerUserID: seen.OwnerUserID, ExpectedLineQuantity: 1})
			return err
		},
		"PreviewBundleChange a move": func(ctx context.Context, itemID string) error {
			_, err := sh.svc.PreviewBundleChange(ctx, service.BundleChangeInput{MoveItemID: itemID, Quantity: 1, UserID: seen.OwnerUserID})
			return err
		},
	} {
		calls[name] = func(ctx context.Context, bundleID string) error {
			if bundleID != id {
				return call(ctx, bundleID) // an unknown line
			}
			return call(ctx, item)
		}
	}
	// Past the deadline, too: nothing is settled for a refused request.
	sh.passDeadline(t)
	before := sh.snapshotAll(t)
	for name, call := range calls {
		require.ErrorIs(t, call(context.Background(), id), service.ErrUnauthorized, name)
		require.ErrorIs(t, call(sh.orgCtx, uuid.NewString()), service.ErrNotFound, name)
		require.ErrorIs(t, call(other.orgCtx, id), service.ErrPermissionDenied, name)
		require.ErrorIs(t, call(member, id), service.ErrPermissionDenied, name)
		sh.setStatus(t, "draft")
		require.ErrorIs(t, call(other.orgCtx, id), domainerr.ErrNotFound, name)
		sh.setStatus(t, "open")
		assert.Equal(t, before, sh.snapshotAll(t), name)
	}

	appoint := func(ctx context.Context, productID string) error {
		_, err := sh.svc.PreviewBundleChange(ctx, service.BundleChangeInput{OpenProductID: productID, UserID: seen.OwnerUserID})
		return err
	}
	require.ErrorIs(t, appoint(context.Background(), sh.p.ID), service.ErrUnauthorized)
	require.ErrorIs(t, appoint(sh.orgCtx, uuid.NewString()), service.ErrNotFound)
	require.ErrorIs(t, appoint(other.orgCtx, sh.p.ID), service.ErrPermissionDenied)
	require.ErrorIs(t, appoint(member, sh.p.ID), service.ErrPermissionDenied)
	sh.setStatus(t, "draft")
	require.ErrorIs(t, appoint(other.orgCtx, sh.p.ID), domainerr.ErrNotFound)
	sh.setStatus(t, "open")
	assert.Equal(t, before, sh.snapshotAll(t))

	// A group buy of the caller's with another's bundle in it.
	_, err := sh.svc.AdvanceBundles(other.orgCtx, service.AdvanceBundlesInput{GroupBuyID: other.gb.ID, From: unordered, To: ordered,
		Bundles: []service.BundleAdvance{{BundleID: id, Seen: seen}}})
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, before, sh.snapshotAll(t))
}
