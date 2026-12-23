package service_test

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// Whatever happens to the server, the payments and the rounds, minute by
// minute, with letters of other kinds about the same group buy in between:
// every row ends once there has been time enough, and no two letters that
// tell one person of reported payments are under six hours apart. The seeds
// are fixed, so a failure can be run again.
func TestRule_NT24_AlwaysSixHoursApart(t *testing.T) {
	for _, seed := range []int64{1, 2, 3, 4, 5, 6, 7, 8} {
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
				if strings.Contains(m.Body, "筆付款待確認") {
					handed[m.To] = append(handed[m.To], sh.clk.Now())
				}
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
				case x >= 70 && x < 75:
					to := []string{sh.org.ID, helper.ID}[r.Intn(2)]
					e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
						VALUES (gen_random_uuid(), ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
						[]string{"made_creator", "manager_added"}[r.Intn(2)], to, sh.gb.ID, sh.gb.ID,
						sh.clk.Now(), sh.clk.Now().Add(time.Duration(r.Intn(2))*notify.Delay))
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
