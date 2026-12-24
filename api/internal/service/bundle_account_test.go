package service_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/account"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestRule_BD51_OwnerCannotDeleteThemselves(t *testing.T) {
	e := newAccEnv(t)
	box := addBox(t, e.shop)
	me, ctx := e.buyer(t)
	id, err := box.appoint(me.ID)
	require.NoError(t, err)

	// Nothing claimed: the order is empty, and only owning stands in the way.
	owner := account.Blocker{Kind: account.BundleOwner, GroupBuyID: e.gb.ID, Title: e.gb.Title}
	assert.Equal(t, []account.Blocker{owner}, e.blockers(t, ctx))
	requireReason(t, e.accounts.DeleteMe(ctx, me.DisplayName), service.ErrFailedPrecondition, domainerr.ReasonDeletionBlocked)

	// One blocker per group buy, however many bundles.
	_, err = box.appoint(me.ID)
	require.NoError(t, err)
	assert.Equal(t, []account.Blocker{owner}, e.blockers(t, ctx))

	// An ordered or a failed bundle no longer does; an archived group buy
	// never does.
	e.exec(t, `UPDATE bundles SET settled_at = now(), ordered_at = now() WHERE id = ?`, id)
	e.exec(t, `UPDATE bundles SET failed_at = now() WHERE id <> ?`, id)
	assert.Empty(t, e.blockers(t, ctx))
	e.exec(t, `UPDATE bundles SET settled_at = NULL, ordered_at = NULL, failed_at = NULL`)
	e.setStatus(t, "archived")
	assert.Empty(t, e.blockers(t, ctx))
}

func TestRule_BD50_SuspendedOwnerKeepsBundle(t *testing.T) {
	sh := newBoxShop(t)
	u, ctx := sh.buyer(t)
	id := sh.openBy(t, ctx, want(sh.a, 1))
	sh.exec(t, `UPDATE users SET suspended_at = now() WHERE id = ?`, u.ID)
	assert.Equal(t, []bundleState{{ID: id, Number: 1, OwnerID: u.ID, SelfOpened: true}}, sh.bundles(t))
	assert.Equal(t, holds(u.ID, "A×1"), sh.held(t, id))
	_, friend := sh.buyer(t)
	require.NoError(t, sh.member(friend, claim(id, sh.a, 1)), "others still claim from it")
	v := sh.list(t, sh.orgCtx)[0]
	assert.Equal(t, []any{u.ID, int64(375)}, []any{v.Owner.UserID, v.OwnerTotal})
}

func TestRule_BD52_ClearingLeavesBundles(t *testing.T) {
	sh := newBoxShop(t)
	_, ctx := sh.buyer(t)
	sh.openBy(t, ctx, want(sh.a, 1))
	sh.exec(t, `UPDATE orders SET recipient_name = '王小美'`)
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	rows := func() []string {
		var out []string
		require.NoError(t, sh.db.Raw(`SELECT b::text FROM bundles b UNION ALL SELECT i::text FROM order_items i ORDER BY 1`).Scan(&out).Error)
		return out
	}
	before := rows()
	require.Len(t, before, 4, "the bundle, the claim and the two fallen lines")
	sh.clk.Advance(keepFor)
	require.EqualValues(t, 1, sh.clear(t))
	assert.Equal(t, before, rows())
}

// P22: deleting oneself against being appointed a bundle's owner.
func TestBundleDeleteSelfAgainstAppointment(t *testing.T) {
	e := newAccEnv(t)
	box := addBox(t, e.shop)
	pgtest.FailOnDeadlock(t, e.db)
	for round := range 20 {
		if round%4 == 0 {
			box = addBox(t, e.shop, func(in *service.ProductInput) { in.Name = fmt.Sprintf("盒 %d", round) })
		}
		me, ctx := e.buyer(t)
		id := uuid.NewString()
		errs := released(2, func(i int) error {
			if i == 0 {
				// Every other round the appointment gets the head start.
				time.Sleep(time.Duration(round%2) * 30 * time.Millisecond)
				return e.accounts.DeleteMe(ctx, me.DisplayName)
			}
			_, err := e.svc.OpenBundle(e.orgCtx, service.OpenBundleInput{ID: id, ProductID: box.p.ID, UserID: me.ID, Contact: &lineContact})
			return err
		})
		owned := e.count(t, `SELECT count(*) FROM bundles b JOIN users u ON u.id = b.owner_id WHERE b.id = ? AND u.deleted_at IS NOT NULL`, id)
		require.Zero(t, owned, "round %d: a deleted user owns a bundle (%v)", round, errs)
		if errs[0] == nil {
			require.ErrorIs(t, errs[1], service.ErrNotFound, "round %d", round)
		} else {
			require.NoError(t, errs[1], "round %d", round)
			assert.True(t, isAny(errs[0], domainerr.ErrAborted, domainerr.ErrFailedPrecondition), "round %d: %v", round, errs[0])
		}
	}
}

func isAny(err error, targets ...error) bool {
	return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
}
