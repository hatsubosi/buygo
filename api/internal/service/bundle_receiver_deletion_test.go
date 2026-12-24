package service_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// P22 for the two writes that give a member with no order here something of a
// bundle, against that member deleting themselves: the insert of their order
// waits for their users row, which the deletion holds.
func TestBundleDeleteSelfAgainstNewReceiver(t *testing.T) {
	for name, build := range map[string]func(*testing.T, *figures, string) func() error{
		"owner change before settling": func(t *testing.T, f *figures, me string) func() error {
			return f.changeCall(asPreviewed(f.previewOwner(t, f.id, me), me))
		},
		"owner change after settling": func(t *testing.T, f *figures, me string) func() error {
			f.to(t, groupbuy.GroupBuyStatusEnded)
			return f.changeCall(asPreviewed(f.previewOwner(t, f.id, me), me))
		},
		"move": func(t *testing.T, f *figures, me string) func() error {
			f.to(t, groupbuy.GroupBuyStatusEnded)
			return f.moveCall(f.previewedMove(t, f.lineOf(t, f.owner, f.id, f.s[9]), me, 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			type round struct {
				e          *accEnv
				f          *figures
				me         string
				del, write func() error
				before     []string
			}
			state := func(t *testing.T, f *figures) []string {
				var out []string
				require.NoError(t, f.db.Raw(`SELECT concat(b.owner_id, ' ', i.order_id, ' ', i.spec_id, ' ', i.quantity, ' ', i.bundle_fallback)
					FROM bundles b JOIN order_items i ON i.bundle_id = b.id ORDER BY 1`).Scan(&out).Error)
				return out
			}
			setup := func(t *testing.T) round {
				e := newAccEnv(t)
				pgtest.FailOnDeadlock(t, e.db)
				f := figuresIn(t, e.shop, figureBox(), nil)
				u, ctx := f.buyer(t)
				write := build(t, f, u.ID)
				return round{e: e, f: f, me: u.ID, write: write, before: state(t, f),
					del: func() error { return e.accounts.DeleteMe(ctx, u.DisplayName) }}
			}
			ordersOfMe := func(t *testing.T, r round) int {
				return r.f.count2(t, `SELECT count(*) FROM orders WHERE user_id = ?`, r.me)
			}
			deletionWon := func(t *testing.T, r round, writeErr error) {
				require.ErrorIs(t, writeErr, service.ErrNotFound)
				assert.Zero(t, ordersOfMe(t, r), "no order, no contact")
				assert.Equal(t, r.before, state(t, r.f), "the owner and every line as they were")
			}
			writeWon := func(t *testing.T, r round, delErr error) {
				require.Truef(t, isAny(delErr, domainerr.ErrAborted, domainerr.ErrFailedPrecondition), "%v", delErr)
				require.ErrorIs(t, r.del(), service.ErrFailedPrecondition, "and again, now that it is seen")
				assert.Equal(t, 1, ordersOfMe(t, r))
			}

			t.Run("the deletion first", func(t *testing.T) {
				r := setup(t)
				// The deletion holds the users row and waits for a session of theirs.
				sid := uuid.NewString()
				require.NoError(t, r.f.db.Exec(`INSERT INTO sessions (id, token_hash, user_id, created_at, last_seen_at, expires_at)
					VALUES (?, ?, ?, now(), now(), now())`, sid, []byte(sid), r.me).Error)
				delErr, writeErr := r.f.inTurn(t, "sessions", sid, r.del, r.write)
				require.NoError(t, delErr)
				deletionWon(t, r, writeErr)
			})
			t.Run("the write first", func(t *testing.T) {
				r := setup(t)
				// The write has inserted their order and waits for the owner's.
				writeErr, delErr := r.f.inTurn(t, "orders", r.f.orderOfUser(t, r.f.owner), r.write, r.del)
				require.NoError(t, writeErr)
				writeWon(t, r, delErr)
			})
			t.Run("racing", func(t *testing.T) {
				for i := range raceRounds {
					r := setup(t)
					errs := released(2, func(j int) error {
						time.Sleep(time.Duration(rand.IntN(4)) * time.Millisecond)
						return []func() error{r.del, r.write}[j]()
					})
					if errs[0] == nil {
						deletionWon(t, r, errs[1])
					} else {
						require.NoError(t, errs[1], "round %d: %v", i, errs[0])
						writeWon(t, r, errs[0])
					}
					require.False(t, t.Failed(), "round %d", i)
				}
			})
		})
	}
}
