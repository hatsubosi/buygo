package service_test

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// Whatever happens to the server and the payments, minute by minute: every
// payment_reported row ends with an outcome once there has been time enough,
// and no two letters handed over to one person about one group buy are under
// six hours apart. The seeds are fixed, so a failure can be run again.
func TestRule_NT24_AlwaysSixHoursApart(t *testing.T) {
	for _, seed := range []int64{1, 2, 3, 4} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(seed))
			sh, e := mailShop(t, 0)
			e.confirm(t, sh.org.ID, "org@example.com")
			helper, _ := sh.helper(t, "helper")
			e.confirm(t, helper.ID, "helper@example.com")
			ctx, o := sh.ordered(t)

			handed := map[string][]time.Time{}
			var down notify.Failure // 0: the server works
			e.mailer.on = func(c context.Context, m notify.Message) error {
				if down != 0 {
					return failing(down)(c, m)
				}
				handed[m.To] = append(handed[m.To], sh.clk.Now())
				return nil
			}
			minute := func() {
				sh.clk.Advance(time.Minute)
				e.send(t)
			}
			// The failures after which no letter was handed over.
			failures := []notify.Failure{notify.FailureConnection, notify.FailureTemporary,
				notify.FailureRecipient, notify.FailureMessage}
			var pending []string
			for range 2000 {
				switch x := r.Intn(1000); {
				case x < 15 && len(pending) < 3:
					v := sh.addPayment(t, ctx, o.ID, cash(1))
					pending = append(pending, v.Order.Payments[len(v.Order.Payments)-1].ID)
				case x >= 15 && x < 30 && len(pending) > 0:
					i := r.Intn(len(pending))
					_, err := sh.svc.DeleteMyPayment(ctx, pending[i])
					require.NoError(t, err)
					pending = append(pending[:i], pending[i+1:]...)
				case x >= 30 && x < 38:
					down = failures[r.Intn(len(failures))]
				case x >= 38 && x < 55:
					down = 0
				case x >= 55 && x < 70:
					e.claim(t) // a round that dies with its claim
				}
				minute()
			}
			down = 0
			left := func() (n int) {
				require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications WHERE done_at IS NULL`).Scan(&n).Error)
				return n
			}
			for range 5 * 24 * 60 {
				if left() == 0 {
					break
				}
				minute()
			}
			assert.Zero(t, left(), "every row ends")
			require.NotEmpty(t, handed)
			for to, at := range handed {
				for i := 1; i < len(at); i++ {
					assert.GreaterOrEqual(t, at[i].Sub(at[i-1]), notify.PaymentReportedEvery, "%s, letter %d", to, i)
				}
			}
		})
	}
}
