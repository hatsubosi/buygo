package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// overseasTN is the target of a parcel sent from overseas for the group buy.
func (sh *shop) overseasTN() groupbuy.TrackingTarget {
	return groupbuy.TrackingTarget{GroupBuyID: sh.gb.ID}
}

func domesticTN(orderID string) groupbuy.TrackingTarget {
	return groupbuy.TrackingTarget{OrderID: orderID}
}

// addTN adds a number as the organizer, one second after the previous call
// so that "oldest first" has a visible order.
func (sh *shop) addTN(t *testing.T, target groupbuy.TrackingTarget, number, note string) []*groupbuy.TrackingNumber {
	t.Helper()
	sh.clk.Advance(time.Second)
	got, err := sh.svc.AddTrackingNumber(sh.orgCtx, target, number, note)
	require.NoError(t, err)
	return got
}

func trackingNumbers(list []*groupbuy.TrackingNumber) []string {
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.Number
	}
	return out
}

// trackingRows reads every tracking_numbers row of the group buy as JSON,
// by ID, to compare whole tables before and after a refusal.
func (sh *shop) trackingRows(t *testing.T) string {
	t.Helper()
	var s string
	require.NoError(t, sh.db.Raw(`SELECT coalesce(string_agg(to_jsonb(t)::text, ',' ORDER BY id), '')
		FROM tracking_numbers t WHERE group_buy_id = ? OR order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)`, sh.gb.ID, sh.gb.ID).Scan(&s).Error)
	return s
}

func (sh *shop) trackingCount(t *testing.T, target groupbuy.TrackingTarget) int {
	t.Helper()
	var n int
	if target.OrderID != "" {
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM tracking_numbers WHERE order_id = ?`, target.OrderID).Scan(&n).Error)
	} else {
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM tracking_numbers WHERE group_buy_id = ?`, target.GroupBuyID).Scan(&n).Error)
	}
	return n
}

// jsonText renders a service view or a list as text, to look for a string
// anywhere in it.
func jsonText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// raceTrackingAdds has n adds go at once on one shared start channel (A-12)
// and returns their errors.
func (sh *shop) raceTrackingAdds(target groupbuy.TrackingTarget, n int) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = sh.svc.AddTrackingNumber(sh.orgCtx, target, "RACE-"+string(rune('A'+i)), "")
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// TN-01: the two kinds, oldest first, and no item, order or summary changes
// when a number is added, edited or deleted.
func TestRule_TN01_TwoKindsChangeNoStatus(t *testing.T) {
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 2), want(sh.m, 1))
	_, o2 := sh.buyerOrder(t, want(sh.s, 1))
	sh.advance(t, stUnordered, stDomestic, line(sh.s, 3))
	sh.advance(t, stUnordered, stOrdered, line(sh.m, 1))

	state := func() string {
		var s string
		require.NoError(t, sh.db.Raw(`SELECT concat_ws('|',
			(SELECT string_agg(to_jsonb(oi)::text, ',' ORDER BY oi.id) FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE o.group_buy_id = ?),
			(SELECT string_agg(to_jsonb(o)::text, ',' ORDER BY o.id) FROM orders o WHERE o.group_buy_id = ?),
			(SELECT string_agg(to_jsonb(g)::text, ',') FROM group_buys g WHERE g.id = ?))`,
			sh.gb.ID, sh.gb.ID, sh.gb.ID).Scan(&s).Error)
		sum, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
		require.NoError(t, err)
		s += "|" + jsonText(t, sum.Rows) + jsonText(t, []int{sum.BuyerCount, sum.PendingPaymentCount})
		for _, id := range []string{o1, o2} {
			v, err := sh.svc.GetOrder(sh.orgCtx, id)
			require.NoError(t, err)
			s += "|" + jsonText(t, v.Amounts) + jsonText(t, v.Order.Items)
		}
		return s
	}
	before := state()

	assert.Equal(t, []string{"OS-1"}, trackingNumbers(sh.addTN(t, sh.overseasTN(), "OS-1", "空運")))
	os2 := sh.addTN(t, sh.overseasTN(), "OS-2", "")
	assert.Equal(t, []string{"OS-1", "OS-2"}, trackingNumbers(os2), "oldest first")
	assert.Equal(t, "空運", os2[0].Note)
	assert.Equal(t, []string{"TW-1"}, trackingNumbers(sh.addTN(t, domesticTN(o1), "TW-1", "")))
	d1 := sh.addTN(t, domesticTN(o1), "TW-2", "黑貓")
	assert.Equal(t, []string{"TW-1", "TW-2"}, trackingNumbers(d1))
	assert.Equal(t, []string{"TW-3"}, trackingNumbers(sh.addTN(t, domesticTN(o2), "TW-3", "")), "the other order has its own list")
	assert.Equal(t, before, state(), "adding changes no status, amount or summary")

	upd, err := sh.svc.UpdateTrackingNumber(sh.orgCtx, d1[0].ID, "TW-1b", "新竹")
	require.NoError(t, err)
	assert.Equal(t, []string{"TW-1b", "TW-2"}, trackingNumbers(upd))
	assert.Equal(t, "新竹", upd[0].Note)
	upd, err = sh.svc.UpdateTrackingNumber(sh.orgCtx, os2[1].ID, "OS-2b", "x")
	require.NoError(t, err)
	assert.Equal(t, []string{"OS-1", "OS-2b"}, trackingNumbers(upd))
	assert.Equal(t, before, state(), "editing changes nothing")

	del, err := sh.svc.DeleteTrackingNumber(sh.orgCtx, d1[1].ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"TW-1b"}, trackingNumbers(del))
	del, err = sh.svc.DeleteTrackingNumber(sh.orgCtx, os2[0].ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"OS-2b"}, trackingNumbers(del))
	assert.Equal(t, before, state(), "deleting changes nothing")

	v, err := sh.svc.GetOrder(sh.orgCtx, o1)
	require.NoError(t, err)
	assert.Equal(t, []string{"TW-1b"}, trackingNumbers(v.Order.TrackingNumbers))

	t.Run("advancing and delivering need no number", func(t *testing.T) {
		sh := newShop(t)
		_, o := sh.buyerOrder(t, want(sh.s, 1))
		sh.advance(t, stUnordered, stDomestic, line(sh.s, 1))
		v := sh.deliver(t, o)
		assert.Equal(t, stDelivered, v.Order.Items[0].Status)
		assert.Empty(t, v.Order.TrackingNumbers)
		var n int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM tracking_numbers`).Scan(&n).Error)
		assert.Zero(t, n)
	})
}

// TN-02: trimmed, 1 to 40 characters, a note up to 30, nothing else checked.
func TestRule_TN02_NumberAndNoteLimits(t *testing.T) {
	cn40, cn41 := strings.Repeat("號", 40), strings.Repeat("號", 41)
	emoji40, emoji41 := strings.Repeat("😀", 40), strings.Repeat("😀", 41)
	cases := []struct {
		name         string
		number, note string
		wantNumber   string
		wantNote     string
		ok           bool
	}{
		{"trimmed", "  AB 123\t", "  黑貓 \n", "AB 123", "黑貓", true},
		{"blank note is stored empty", "N1", "   ", "N1", "", true},
		{"no format check", "!!??--  ##", "", "!!??--  ##", "", true},
		{"40 ASCII", strings.Repeat("a", 40), "", strings.Repeat("a", 40), "", true},
		{"41 ASCII", strings.Repeat("a", 41), "", "", "", false},
		{"40 after trimming", "  " + strings.Repeat("a", 40) + "  ", "", strings.Repeat("a", 40), "", true},
		{"40 Chinese", cn40, "", cn40, "", true},
		{"41 Chinese", cn41, "", "", "", false},
		{"40 emoji", emoji40, "", emoji40, "", true},
		{"41 emoji", emoji41, "", "", "", false},
		{"empty number", "", "", "", "", false},
		{"blank number", " \t\n ", "", "", "", false},
		{"note 30", "N", strings.Repeat("b", 30), "N", strings.Repeat("b", 30), true},
		{"note 31", "N", strings.Repeat("b", 31), "", "", false},
		{"note 30 Chinese", "N", strings.Repeat("註", 30), "N", strings.Repeat("註", 30), true},
		{"note 31 Chinese", "N", strings.Repeat("註", 31), "", "", false},
		{"note 30 emoji", "N", strings.Repeat("😀", 30), "N", strings.Repeat("😀", 30), true},
		{"note 31 emoji", "N", strings.Repeat("😀", 31), "", "", false},
	}
	sh := newShop(t)
	_, order := sh.buyerOrder(t, want(sh.s, 1))
	for _, target := range []struct {
		name string
		t    groupbuy.TrackingTarget
	}{{"overseas", sh.overseasTN()}, {"domestic", domesticTN(order)}} {
		for _, c := range cases {
			t.Run("add "+target.name+" "+c.name, func(t *testing.T) {
				before := sh.trackingRows(t)
				got, err := sh.svc.AddTrackingNumber(sh.orgCtx, target.t, c.number, c.note)
				if !c.ok {
					assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
					assert.Equal(t, before, sh.trackingRows(t), "nothing written")
					return
				}
				require.NoError(t, err)
				require.Len(t, got, 1)
				assert.Equal(t, c.wantNumber, got[0].Number)
				assert.Equal(t, c.wantNote, got[0].Note)
				var stored struct{ Number, Note string }
				require.NoError(t, sh.db.Raw(`SELECT number, note FROM tracking_numbers WHERE id = ?`, got[0].ID).Scan(&stored).Error)
				assert.Equal(t, c.wantNumber, stored.Number)
				assert.Equal(t, c.wantNote, stored.Note)
				_, err = sh.svc.DeleteTrackingNumber(sh.orgCtx, got[0].ID)
				require.NoError(t, err)
			})
			t.Run("update "+target.name+" "+c.name, func(t *testing.T) {
				base := sh.addTN(t, target.t, "BASE", "舊")[0]
				before := sh.trackingRows(t)
				got, err := sh.svc.UpdateTrackingNumber(sh.orgCtx, base.ID, c.number, c.note)
				if !c.ok {
					assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
					assert.Equal(t, before, sh.trackingRows(t), "nothing written")
				} else {
					require.NoError(t, err)
					require.Len(t, got, 1)
					assert.Equal(t, c.wantNumber, got[0].Number)
					assert.Equal(t, c.wantNote, got[0].Note)
				}
				_, err = sh.svc.DeleteTrackingNumber(sh.orgCtx, base.ID)
				require.NoError(t, err)
			})
		}
		t.Run("the same number twice is accepted, "+target.name, func(t *testing.T) {
			sh.addTN(t, target.t, "SAME", "")
			got := sh.addTN(t, target.t, "SAME", "")
			require.Len(t, got, 2)
			assert.Equal(t, []string{"SAME", "SAME"}, trackingNumbers(got))
			assert.NotEqual(t, got[0].ID, got[1].ID)
			for _, n := range got {
				_, err := sh.svc.DeleteTrackingNumber(sh.orgCtx, n.ID)
				require.NoError(t, err)
			}
		})
	}
	assert.Equal(t, "", sh.trackingRows(t), "every case cleaned up after itself")
}

// TN-03: 20 overseas per group buy, 5 domestic per order, also when the adds
// come together.
func TestRule_TN03_CapsHoldUnderConcurrency(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	_, o1 := sh.buyerOrder(t, want(sh.s, 1))
	_, o2 := sh.buyerOrder(t, want(sh.s, 1))

	fill := func(target groupbuy.TrackingTarget, n int) {
		t.Helper()
		for i := range n {
			sh.addTN(t, target, "N-"+string(rune('a'+i)), "")
		}
	}

	t.Run("one at a time", func(t *testing.T) {
		fill(sh.overseasTN(), 20)
		_, err := sh.svc.AddTrackingNumber(sh.orgCtx, sh.overseasTN(), "one too many", "")
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		assert.Equal(t, 20, sh.trackingCount(t, sh.overseasTN()))

		fill(domesticTN(o1), 5)
		_, err = sh.svc.AddTrackingNumber(sh.orgCtx, domesticTN(o1), "one too many", "")
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
		assert.Equal(t, 5, sh.trackingCount(t, domesticTN(o1)))

		// The caps are separate: the other order, and overseas vs. domestic.
		sh.addTN(t, domesticTN(o2), "other order", "")
		// An edit at the cap is no addition; a deletion makes room again.
		list, err := sh.svc.AddTrackingNumber(sh.orgCtx, domesticTN(o2), "x", "")
		require.NoError(t, err)
		_, err = sh.svc.UpdateTrackingNumber(sh.orgCtx, list[0].ID, "edited", "")
		require.NoError(t, err)
		over, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
		require.NoError(t, err)
		_, err = sh.svc.UpdateTrackingNumber(sh.orgCtx, over.OverseasTrackingNumbers[0].ID, "edited", "")
		require.NoError(t, err, "editing at the cap works")
		_, err = sh.svc.DeleteTrackingNumber(sh.orgCtx, over.OverseasTrackingNumbers[0].ID)
		require.NoError(t, err)
		_, err = sh.svc.AddTrackingNumber(sh.orgCtx, sh.overseasTN(), "room again", "")
		require.NoError(t, err)
		assert.Equal(t, 20, sh.trackingCount(t, sh.overseasTN()))
	})

	t.Run("together, overseas", func(t *testing.T) {
		sh := newShop(t)
		fillOS := func() {
			for i := range 19 {
				sh.addTN(t, sh.overseasTN(), "N-"+string(rune('a'+i)), "")
			}
		}
		fillOS()
		errs := sh.raceTrackingAdds(sh.overseasTN(), 12)
		ok := 0
		for _, err := range errs {
			if err == nil {
				ok++
			} else {
				assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
			}
		}
		assert.Equal(t, 1, ok, "exactly one of the twelve fits")
		assert.Equal(t, 20, sh.trackingCount(t, sh.overseasTN()))
	})

	t.Run("together, domestic", func(t *testing.T) {
		sh := newShop(t)
		_, o := sh.buyerOrder(t, want(sh.s, 1))
		for i := range 4 {
			sh.addTN(t, domesticTN(o), "N-"+string(rune('a'+i)), "")
		}
		errs := sh.raceTrackingAdds(domesticTN(o), 12)
		ok := 0
		for _, err := range errs {
			if err == nil {
				ok++
			} else {
				assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
			}
		}
		assert.Equal(t, 1, ok, "exactly one of the twelve fits")
		assert.Equal(t, 5, sh.trackingCount(t, domesticTN(o)))
	})
}

// roleContexts returns callers who run the group buy: the creator, a
// manager, a sysadmin and the creator through an access token.
func (sh *shop) managerContexts(t *testing.T) map[string]context.Context {
	t.Helper()
	mgr := fixtures.User(t, sh.db, sh.gb.Title+"-manager", user.RoleUser)
	fixtures.GroupBuyManager(t, sh.db, sh.gb.ID, mgr.ID)
	root := fixtures.User(t, sh.db, sh.gb.Title+"-root", user.RoleSysAdmin)
	return map[string]context.Context{
		"creator":  sh.orgCtx,
		"manager":  fixtures.AuthContext(mgr),
		"sysadmin": fixtures.AuthContext(root),
		"token":    auth.NewContext(context.Background(), auth.Identity{UserID: sh.org.ID, Role: sh.org.Role, ViaToken: true}),
	}
}

func TestRule_TN04_OnlyManagersWrite(t *testing.T) {
	sh := newShop(t)
	buyer, buyerCtx := sh.buyer(t)
	_ = buyer
	order := sh.save(t, buyerCtx, sh.order(want(sh.s, 1))).Order.ID
	other := newShopIn(t, sh.db, "other")

	for who, ctx := range sh.managerContexts(t) {
		for _, target := range []groupbuy.TrackingTarget{sh.overseasTN(), domesticTN(order)} {
			list, err := sh.svc.AddTrackingNumber(ctx, target, "T-"+who, "")
			require.NoError(t, err, who)
			require.NotEmpty(t, list, who)
			id := list[len(list)-1].ID
			list, err = sh.svc.UpdateTrackingNumber(ctx, id, "U-"+who, "n")
			require.NoError(t, err, who)
			assert.Contains(t, trackingNumbers(list), "U-"+who)
			list, err = sh.svc.DeleteTrackingNumber(ctx, id)
			require.NoError(t, err, who)
			assert.NotContains(t, trackingNumbers(list), "U-"+who)
		}
	}

	// The group buy is open: people who see it but do not run it are refused.
	keepOS := sh.addTN(t, sh.overseasTN(), "keep-os", "")[0]
	keepDom := sh.addTN(t, domesticTN(order), "keep-dom", "")[0]
	before := sh.trackingRows(t)
	refused := map[string]struct {
		ctx  context.Context
		want error
	}{
		"the order's own buyer":     {buyerCtx, domainerr.ErrPermissionDenied},
		"another group buy's owner": {other.orgCtx, domainerr.ErrPermissionDenied},
		"logged out":                {context.Background(), domainerr.ErrUnauthorized},
	}
	for who, r := range refused {
		for kind, target := range map[string]groupbuy.TrackingTarget{"overseas": sh.overseasTN(), "domestic": domesticTN(order)} {
			_, err := sh.svc.AddTrackingNumber(r.ctx, target, "x", "")
			assert.ErrorIs(t, err, r.want, who+" add "+kind)
		}
		// A tracking number's own ID: NotFound for anyone who cannot run it,
		// whether or not the group buy is public (A-13 rule 5).
		wantID := r.want
		if wantID == domainerr.ErrPermissionDenied {
			wantID = domainerr.ErrNotFound
		}
		_, err := sh.svc.UpdateTrackingNumber(r.ctx, keepOS.ID, "x", "")
		assert.ErrorIs(t, err, wantID, who+" update overseas")
		_, err = sh.svc.UpdateTrackingNumber(r.ctx, keepDom.ID, "x", "")
		assert.ErrorIs(t, err, wantID, who+" update domestic")
		_, err = sh.svc.DeleteTrackingNumber(r.ctx, keepOS.ID)
		assert.ErrorIs(t, err, wantID, who+" delete overseas")
		_, err = sh.svc.DeleteTrackingNumber(r.ctx, keepDom.ID)
		assert.ErrorIs(t, err, wantID, who+" delete domestic")
	}
	assert.Equal(t, before, sh.trackingRows(t), "nothing changed")
}

func TestRule_AZ01_ForeignIdsRejected_TrackingNumbers(t *testing.T) {
	sh := newShop(t)
	other := newShopIn(t, sh.db, "other")
	_, theirCtx := other.buyer(t)
	theirs := other.save(t, theirCtx, other.order(want(other.s, 1))).Order
	theirOS := other.addTN(t, other.overseasTN(), "their-os", "")[0]
	theirDom := other.addTN(t, domesticTN(theirs.ID), "their-dom", "")[0]
	_, mineCtx := sh.buyer(t)
	mine := sh.save(t, mineCtx, sh.order(want(sh.s, 1))).Order
	mineOS := sh.addTN(t, sh.overseasTN(), "mine-os", "")[0]
	mineDom := sh.addTN(t, domesticTN(mine.ID), "mine-dom", "")[0]
	before := func() string { return sh.trackingRows(t) + "#" + other.trackingRows(t) }
	snapshot := before()

	type call struct {
		name string
		run  func(ctx context.Context) error
		byID bool // a tracking number's own ID: NotFound for anyone who does not run it
	}
	calls := []call{
		{"add overseas to B", func(ctx context.Context) error {
			_, err := sh.svc.AddTrackingNumber(ctx, other.overseasTN(), "x", "")
			return err
		}, false},
		{"add domestic to B's order", func(ctx context.Context) error {
			_, err := sh.svc.AddTrackingNumber(ctx, domesticTN(theirs.ID), "x", "")
			return err
		}, false},
		{"update B's overseas by its id", func(ctx context.Context) error {
			_, err := sh.svc.UpdateTrackingNumber(ctx, theirOS.ID, "x", "")
			return err
		}, true},
		{"update B's domestic by its id", func(ctx context.Context) error {
			_, err := sh.svc.UpdateTrackingNumber(ctx, theirDom.ID, "x", "")
			return err
		}, true},
		{"delete B's overseas by its id", func(ctx context.Context) error {
			_, err := sh.svc.DeleteTrackingNumber(ctx, theirOS.ID)
			return err
		}, true},
		{"delete B's domestic by its id", func(ctx context.Context) error {
			_, err := sh.svc.DeleteTrackingNumber(ctx, theirDom.ID)
			return err
		}, true},
	}
	// B is open: A's organizer and B's own buyer see it but do not run it.
	for _, c := range calls {
		want := domainerr.ErrPermissionDenied
		if c.byID {
			want = domainerr.ErrNotFound
		}
		assert.ErrorIs(t, c.run(sh.orgCtx), want, c.name)
		assert.ErrorIs(t, c.run(theirCtx), want, c.name+" by the buyer")
		assert.ErrorIs(t, c.run(context.Background()), domainerr.ErrUnauthorized, c.name+" without login")
	}
	// B as a draft: NotFound.
	other.setStatus(t, "draft")
	for _, c := range calls {
		assert.ErrorIs(t, c.run(sh.orgCtx), domainerr.ErrNotFound, c.name)
	}
	assert.Equal(t, snapshot, before(), "B is untouched")

	// The tracking number alone decides the owner: B's organizer, who runs
	// only B, cannot touch A's numbers through B's ids or its own.
	other.setStatus(t, "open")
	for name, run := range map[string]func() error{
		"update A's overseas": func() error {
			_, err := sh.svc.UpdateTrackingNumber(other.orgCtx, mineOS.ID, "x", "")
			return err
		},
		"update A's domestic": func() error {
			_, err := sh.svc.UpdateTrackingNumber(other.orgCtx, mineDom.ID, "x", "")
			return err
		},
		"delete A's overseas": func() error {
			_, err := sh.svc.DeleteTrackingNumber(other.orgCtx, mineOS.ID)
			return err
		},
		"delete A's domestic": func() error {
			_, err := sh.svc.DeleteTrackingNumber(other.orgCtx, mineDom.ID)
			return err
		},
	} {
		assert.ErrorIs(t, run(), domainerr.ErrNotFound, name)
	}
	assert.Equal(t, snapshot, before(), "nothing changed")

	// IDs that do not exist.
	_, err := sh.svc.AddTrackingNumber(sh.orgCtx, groupbuy.TrackingTarget{GroupBuyID: fixtures.ID("no-gb")}, "x", "")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.AddTrackingNumber(sh.orgCtx, domesticTN(fixtures.ID("no-order")), "x", "")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.UpdateTrackingNumber(sh.orgCtx, fixtures.ID("no-tn"), "x", "")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, err = sh.svc.DeleteTrackingNumber(sh.orgCtx, fixtures.ID("no-tn"))
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	// No target, or both: nothing to write to.
	_, err = sh.svc.AddTrackingNumber(sh.orgCtx, groupbuy.TrackingTarget{}, "x", "")
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	_, err = sh.svc.AddTrackingNumber(sh.orgCtx, groupbuy.TrackingTarget{GroupBuyID: sh.gb.ID, OrderID: mine.ID}, "x", "")
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument)
	assert.Equal(t, snapshot, before(), "nothing changed")
}

// TN-05: a member's order carries its domestic numbers and nobody else's;
// the overseas ones are in GetSpecSummary only, for the people who run the
// group buy.
func TestRule_TN05_WhoSeesWhich(t *testing.T) {
	sh := newShop(t)
	u1, ctx1 := sh.buyer(t)
	u2, ctx2 := sh.buyer(t)
	_ = u1
	_ = u2
	v1 := sh.save(t, ctx1, sh.order(want(sh.s, 1)))
	v2 := sh.save(t, ctx2, sh.order(want(sh.s, 1)))
	o1, o2 := v1.Order.ID, v2.Order.ID
	sh.addTN(t, sh.overseasTN(), "OVERSEAS-SECRET", "")
	sh.addTN(t, domesticTN(o1), "DOM-ONE", "")
	sh.addTN(t, domesticTN(o2), "DOM-TWO", "")

	// The owner.
	mine, err := sh.svc.GetMyGroupBuyOrder(ctx1, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"DOM-ONE"}, trackingNumbers(mine.Order.TrackingNumbers))
	list, _, err := sh.svc.GetMyOrders(ctx1, 10, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, []string{"DOM-ONE"}, trackingNumbers(list[0].Order.TrackingNumbers))
	other, err := sh.svc.GetMyGroupBuyOrder(ctx2, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"DOM-TWO"}, trackingNumbers(other.Order.TrackingNumbers))

	// Nothing the member gets carries an overseas number or someone else's.
	saved := sh.save(t, ctx1, sh.change(want(sh.s, 2)))
	gbView, err := sh.svc.GetGroupBuy(ctx1, sh.gb.ID)
	require.NoError(t, err)
	for what, v := range map[string]any{"GetMyGroupBuyOrder": mine, "GetMyOrders": list, "SaveMyOrder": saved, "GetGroupBuy": gbView} {
		text := jsonText(t, v)
		assert.NotContains(t, text, "OVERSEAS-SECRET", what)
		assert.NotContains(t, text, "DOM-TWO", what)
	}
	assert.Equal(t, []string{"DOM-ONE"}, trackingNumbers(saved.Order.TrackingNumbers), "a write returns the order with them")
	anon, err := sh.svc.GetGroupBuy(context.Background(), sh.gb.ID)
	require.NoError(t, err)
	assert.NotContains(t, jsonText(t, anon), "OVERSEAS-SECRET")

	// The people who run it.
	got, err := sh.svc.GetOrder(sh.orgCtx, o2)
	require.NoError(t, err)
	assert.Equal(t, []string{"DOM-TWO"}, trackingNumbers(got.Order.TrackingNumbers))
	orders, err := sh.svc.ListGroupBuyOrders(sh.orgCtx, service.ListOrdersInput{GroupBuyID: sh.gb.ID})
	require.NoError(t, err)
	byID := map[string][]string{}
	for _, o := range orders.Orders {
		byID[o.Order.ID] = trackingNumbers(o.Order.TrackingNumbers)
	}
	assert.Equal(t, map[string][]string{o1: {"DOM-ONE"}, o2: {"DOM-TWO"}}, byID)
	sum, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"OVERSEAS-SECRET"}, trackingNumbers(sum.OverseasTrackingNumbers))
	for who, ctx := range sh.managerContexts(t) {
		sum, err := sh.svc.GetSpecSummary(ctx, sh.gb.ID)
		require.NoError(t, err, who)
		assert.Equal(t, []string{"OVERSEAS-SECRET"}, trackingNumbers(sum.OverseasTrackingNumbers), who)
	}

	// A member and a stranger are refused as before; so is a draft's.
	_, err = sh.svc.GetSpecSummary(ctx1, sh.gb.ID)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.GetSpecSummary(context.Background(), sh.gb.ID)
	assert.ErrorIs(t, err, domainerr.ErrUnauthorized)
	_, stranger := sh.buyer(t)
	_, err = sh.svc.GetSpecSummary(stranger, sh.gb.ID)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied)
	_, err = sh.svc.GetOrder(stranger, o1)
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, "someone else's order stays private, as in the order AZ-01 test")
}

// TN-06: archiving freezes the items, not the tracking numbers.
func TestRule_TN06_ArchivedGroupBuyStillWritable(t *testing.T) {
	sh := newShop(t)
	_, ctx := sh.buyer(t)
	order := sh.save(t, ctx, sh.order(want(sh.s, 1))).Order.ID
	sh.setStatus(t, "archived")

	os1 := sh.addTN(t, sh.overseasTN(), "OS-A", "")
	dom := sh.addTN(t, domesticTN(order), "DOM-A", "")
	upd, err := sh.svc.UpdateTrackingNumber(sh.orgCtx, os1[0].ID, "OS-B", "n")
	require.NoError(t, err)
	assert.Equal(t, []string{"OS-B"}, trackingNumbers(upd))
	upd, err = sh.svc.UpdateTrackingNumber(sh.orgCtx, dom[0].ID, "DOM-B", "n")
	require.NoError(t, err)
	assert.Equal(t, []string{"DOM-B"}, trackingNumbers(upd))

	v, err := sh.svc.GetOrder(sh.orgCtx, order)
	require.NoError(t, err)
	assert.Equal(t, []string{"DOM-B"}, trackingNumbers(v.Order.TrackingNumbers))
	mine, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"DOM-B"}, trackingNumbers(mine.Order.TrackingNumbers))
	sum, err := sh.svc.GetSpecSummary(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"OS-B"}, trackingNumbers(sum.OverseasTrackingNumbers))

	// Someone who does not run it still cannot see it, so cannot write it.
	_, err = sh.svc.AddTrackingNumber(ctx, sh.overseasTN(), "x", "")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)

	del, err := sh.svc.DeleteTrackingNumber(sh.orgCtx, os1[0].ID)
	require.NoError(t, err)
	assert.Empty(t, del)
	del, err = sh.svc.DeleteTrackingNumber(sh.orgCtx, dom[0].ID)
	require.NoError(t, err)
	assert.Empty(t, del)
}
