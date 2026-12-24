package service_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// An opening is sent again when its answer was lost. Sent with another
// choice, or after the claims changed, it must not add to the bundle.
func TestRule_BD10_OpeningNeverChangesABundle(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := uuid.NewString()
	sh.save(t, ctx, sh.opening(id, want(sh.a, 1)))
	lines := func() []string {
		var out []string
		require.NoError(t, sh.db.Raw(`SELECT i::text FROM order_items i ORDER BY 1`).Scan(&out).Error)
		return out
	}
	refused := func(name string, pieces ...any) {
		t.Helper()
		before := lines()
		in := sh.opening(id)
		for i := 0; i < len(pieces); i += 2 {
			in.OpenBundles[0].Pieces = append(in.OpenBundles[0].Pieces,
				claim("", pieces[i].(*groupbuy.ProductSpec), pieces[i+1].(int)))
		}
		_, _, err := sh.svc.SaveMyOrder(ctx, in)
		requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
		assert.Equal(t, before, lines(), name)
	}

	// The same pieces, in any order and with zeroes, are a retry.
	before := lines()
	sh.save(t, ctx, sh.opening(id, want(sh.b, 0), want(sh.a, 1)))
	assert.Equal(t, before, lines())

	refused("another piece", sh.b, 1)
	refused("more of it", sh.a, 2)
	refused("and another", sh.a, 1, sh.b, 1)

	// After the member changed their claims, the first opening is stale.
	require.NoError(t, sh.member(ctx, claim(id, sh.b, 1)))
	refused("the first opening again", sh.a, 1)
	before = lines()
	sh.save(t, ctx, sh.opening(id, want(sh.b, 1), want(sh.a, 1)))
	assert.Equal(t, before, lines(), "what they hold now")
	assert.Equal(t, holds(u.ID, "A×1", "B×1"), sh.held(t, id))
	require.Len(t, sh.bundles(t), 1)

	// Somebody else's bundle answers as before.
	_, other := sh.buyer(t)
	_, _, err := sh.svc.SaveMyOrder(other, sh.opening(id, want(sh.a, 1), want(sh.b, 1)))
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
}

// Claims in a bundle the same request opens belong in its pieces: named in
// items too, the request could not be sent again (BD-10).
func TestRule_BD10_ItemsNameNoBundleBeingOpened(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := uuid.NewString()
	before := sh.snapshot(t)
	in := sh.opening(id, want(sh.a, 1))
	in.Items = append(in.Items, claim(strings.ToUpper(id), sh.b, 1))
	_, _, err := sh.svc.SaveMyOrder(ctx, in)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, sh.snapshot(t))
	assert.Empty(t, sh.bundles(t))

	// Sent again for a bundle that stands, items naming it are claims like
	// any other.
	sh.save(t, ctx, sh.opening(id, want(sh.a, 1)))
	again := func(quantity int) {
		t.Helper()
		in := sh.opening(id, want(sh.a, 1))
		in.Items = append(in.Items, claim(id, sh.b, quantity))
		sh.save(t, ctx, in)
	}
	// A save stamps the order; the lines are what must not move.
	lines := func() []string {
		var out []string
		require.NoError(t, sh.db.Raw(`SELECT i::text FROM order_items i ORDER BY 1`).Scan(&out).Error)
		return out
	}
	held := lines()
	again(0)
	assert.Equal(t, held, lines())
	again(1)
	assert.Equal(t, holds(u.ID, "A×1", "B×1"), sh.held(t, id))
	require.Len(t, sh.bundles(t), 1)
}
