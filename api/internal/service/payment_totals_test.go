package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
)

// requireIdentity: confirmed + unpaid - overpaid = payable (PY-15).
func requireIdentity(t *testing.T, got payment.Tally, msg string) {
	t.Helper()
	assert.Equal(t, got.PayableTotal, got.ConfirmedAmount+got.UnpaidAmount-got.OverpaidAmount, "%s: confirmed + unpaid - overpaid", msg)
}

// transferRow is a payment row paid by bank transfer.
func transferRow(owner string, status string, last5 string, amount int64, by string) orderrow.Payment {
	return orderrow.Payment{OrderID: owner, Status: status, Method: orderrow.MethodTransfer, AccountLast5: last5,
		Amount: amount, RecordedBy: by, ConfirmedBy: map[bool]string{true: by}[status == orderrow.PaymentConfirmed]}
}

// paymentShop is the list shop with the money cases of PY-15 on top of it:
//
//	A  pays 25 in full by a confirmed transfer (last five 10001)
//	B  confirmed 10 of 25, and a rejected record of 7 (last five 20002)
//	C  and D pay their 85 in full in cash
//	E  25 payable, nothing confirmed, a pending cash record of 10
//	F  25 payable, confirmed 100, then a manager's refund of -30
func newPaymentShop(t *testing.T) *listShop {
	t.Helper()
	ls := newListShop(t)
	by := ls.org.ID
	require.NoError(t, ls.db.Exec(`UPDATE payments SET method = 'transfer', account_last5 = '10001' WHERE id = ?`, fixtures.ID("pay-a")).Error)
	fixtures.Payment(t, ls.db, "pay-b1", transferRow(ls.b, orderrow.PaymentConfirmed, "30003", 10, by))
	fixtures.Payment(t, ls.db, "pay-b2", transferRow(ls.b, orderrow.PaymentRejected, "20002", 7, by))
	fixtures.Payment(t, ls.db, "pay-f2", orderrow.Payment{OrderID: ls.f, Status: orderrow.PaymentConfirmed, Amount: -30, RecordedBy: by})
	return ls
}

var groupBuyTotals = payment.Tally{
	PendingCount: 1, PendingAmount: 10, ConfirmedAmount: 275,
	UnpaidCount: 2, UnpaidAmount: 40, OverpaidCount: 1, OverpaidAmount: 45, PayableTotal: 270,
}

// PY-15: the totals cover the whole group buy, whatever the query, the
// filter and the page.
func TestRule_PY15_PaymentTotals_GroupBuy(t *testing.T) {
	ls := newPaymentShop(t)
	got := ls.list(t, service.ListOrdersInput{})
	assert.Equal(t, groupBuyTotals, got.PaymentTotals)
	requireIdentity(t, got.PaymentTotals, "all")

	inputs := map[string]service.ListOrdersInput{
		"query one person": {Query: "buyer-c"},
		"query nobody":     {Query: "no-one-is-called-this"},
		"page 2 of size 1": {Limit: 1, Offset: 1},
		"past the end":     {Limit: 1, Offset: 50},
	}
	for _, f := range groupbuy.OrderFilters {
		inputs["filter "+string(rune('0'+int(f)))] = service.ListOrdersInput{Filter: f}
	}
	for name, in := range inputs {
		got := ls.list(t, in)
		assert.Equal(t, groupBuyTotals, got.PaymentTotals, name)
	}

	// An archived group buy still returns them.
	require.NoError(t, ls.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, ls.gb.ID).Error)
	assert.Equal(t, groupBuyTotals, ls.list(t, service.ListOrdersInput{}).PaymentTotals, "archived")

	// No orders: all zeros.
	empty := newShop(t)
	none, err := empty.svc.ListGroupBuyOrders(empty.orgCtx, service.ListOrdersInput{GroupBuyID: empty.gb.ID})
	require.NoError(t, err)
	assert.Equal(t, payment.Tally{}, none.PaymentTotals)
}

// PY-16: the search also finds the person whose payment record has the
// digits, whatever the record's status.
func TestRule_PY16_SearchMatchesLast5_GroupBuy(t *testing.T) {
	ls := newPaymentShop(t)
	by := ls.org.ID
	fixtures.Payment(t, ls.db, "pay-e2", transferRow(ls.e, orderrow.PaymentPending, "12345", 5, by))
	fixtures.Payment(t, ls.db, "pay-c2", transferRow(ls.c, orderrow.PaymentConfirmed, "67890", 5, by))
	whole := ls.list(t, service.ListOrdersInput{Filter: groupbuy.OrderFilterNotFullyPaid})

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"pending record, 3 of 5 digits", "345", []string{ls.e}},
		{"confirmed record, 3 of 5 digits", "789", []string{ls.c}},
		{"rejected record, 3 of 5 digits", "200", []string{ls.b}},
		{"a whole last five", "10001", []string{ls.a}},
		{"nobody has it", "99999", nil},
	}
	for _, c := range cases {
		got := ls.list(t, service.ListOrdersInput{Query: c.query})
		if c.want == nil {
			assert.Empty(t, got.Orders, c.name)
		} else {
			assert.Equal(t, c.want, orderIDs(got), c.name)
		}
		assert.Equal(t, len(c.want), got.Total, c.name)
		assert.Equal(t, whole.FilterCounts, got.FilterCounts, "%s: counts ignore the query", c.name)
		assert.Equal(t, groupBuyTotals.PayableTotal, got.PaymentTotals.PayableTotal, c.name)
		assert.Equal(t, whole.PaymentTotals, got.PaymentTotals, "%s: totals ignore the query", c.name)
	}

	// The person's own words still work, and a digit query narrows with a filter.
	assert.Equal(t, []string{ls.b}, orderIDs(ls.list(t, service.ListOrdersInput{Query: "BUYER-c"})))
	assert.Equal(t, []string{ls.e}, orderIDs(ls.list(t, service.ListOrdersInput{Query: "345", Filter: groupbuy.OrderFilterPaymentPending})))
	assert.Empty(t, ls.list(t, service.ListOrdersInput{Query: "345", Filter: groupbuy.OrderFilterOverpaid}).Orders)
	assert.Len(t, ls.list(t, service.ListOrdersInput{}).Orders, 6, "an empty query still matches everyone")

	// An archived group buy is searched the same way: its payments are still confirmed there (PY-14).
	require.NoError(t, ls.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, ls.gb.ID).Error)
	assert.Equal(t, []string{ls.e}, orderIDs(ls.list(t, service.ListOrdersInput{Query: "345"})), "archived: pending record")
	assert.Equal(t, []string{ls.b}, orderIDs(ls.list(t, service.ListOrdersInput{Query: "200"})), "archived: rejected record")
	assert.Empty(t, ls.list(t, service.ListOrdersInput{Query: "99999"}).Orders, "archived: nobody has it")
}

// regMoney is the event of PY-15: five registrations of 300, 300, 500, 300
// and 300, in this order.
//
//	R1 confirmed transfer 300 (last five 11111): paid
//	R2 pending transfer 300 (22222): nothing confirmed
//	R3 confirmed 200 (33333) and a rejected 100 (44444) of 500: partly paid
//	R4 confirmed 400 (55555): overpaid by 100
//	R5 confirmed 400 (66666) and a manager's refund of -50: overpaid by 50
func newRegMoney(t *testing.T) (*regEnv, []string) {
	t.Helper()
	e := newRegEnv(t, nil)
	var ids []string
	for _, item := range []int{0, 0, 1, 0, 0} {
		_, ctx := e.member(t)
		ids = append(ids, e.register(t, ctx, seat(e.items[item], 1)).Registration.ID)
		e.clk.Advance(time.Minute)
	}
	pay := func(name, reg, status, last5 string, amount int64) {
		p := transferRow("", status, last5, amount, e.org.ID)
		if last5 == "" {
			p.Method = orderrow.MethodCash
		}
		fixtures.RegistrationPayment(t, e.db, name, reg, p)
	}
	pay("r1", ids[0], orderrow.PaymentConfirmed, "11111", 300)
	pay("r2", ids[1], orderrow.PaymentPending, "22222", 300)
	pay("r3a", ids[2], orderrow.PaymentConfirmed, "33333", 200)
	pay("r3b", ids[2], orderrow.PaymentRejected, "44444", 100)
	pay("r4", ids[3], orderrow.PaymentConfirmed, "55555", 400)
	pay("r5a", ids[4], orderrow.PaymentConfirmed, "66666", 400)
	pay("r5b", ids[4], orderrow.PaymentConfirmed, "", -50)
	return e, ids
}

var eventTotals = payment.Tally{
	PendingCount: 1, PendingAmount: 300, ConfirmedAmount: 1250,
	UnpaidCount: 2, UnpaidAmount: 600, OverpaidCount: 2, OverpaidAmount: 150, PayableTotal: 1700,
}

func TestRule_PY15_PaymentTotals_Event(t *testing.T) {
	e, ids := newRegMoney(t)
	got := e.list(t, e.orgCtx, service.ListRegistrationsInput{})
	assert.Equal(t, eventTotals, got.PaymentTotals)
	requireIdentity(t, got.PaymentTotals, "all")

	inputs := map[string]service.ListRegistrationsInput{
		"query one person":    {Query: "member-3"},
		"query nobody":        {Query: "no-one-is-called-this"},
		"page 2 of size 1":    {Limit: 1, Offset: 1},
		"past the end":        {Limit: 1, Offset: 50},
		"item filter":         {EventItemID: e.items[1].ID},
		"not fully paid":      {NotFullyPaidOnly: true},
		"overpaid":            {OverpaidOnly: true},
		"payment pending":     {PaymentPendingOnly: true},
		"not fully attended":  {NotFullyAttendedOnly: true},
		"filters and a query": {NotFullyPaidOnly: true, Query: "member-2"},
		"filtered, page of 1": {OverpaidOnly: true, Limit: 1, Offset: 1},
	}
	for name, in := range inputs {
		assert.Equal(t, eventTotals, e.list(t, e.orgCtx, in).PaymentTotals, name)
	}
	assert.Len(t, ids, 5)

	// An archived event still returns them.
	e.putEvent(t, e.evID, lifecycle.Archived, nil)
	assert.Equal(t, eventTotals, e.list(t, e.orgCtx, service.ListRegistrationsInput{}).PaymentTotals, "archived")

	// No registrations: all zeros.
	empty := newRegEnv(t, nil)
	assert.Equal(t, payment.Tally{}, empty.list(t, empty.orgCtx, service.ListRegistrationsInput{}).PaymentTotals)
}

func TestRule_PY16_SearchMatchesLast5_Event(t *testing.T) {
	e, ids := newRegMoney(t)
	whole := e.list(t, e.orgCtx, service.ListRegistrationsInput{})
	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"pending record, 3 of 5 digits", "222", []string{ids[1]}},
		{"confirmed record, 3 of 5 digits", "333", []string{ids[2]}},
		{"rejected record, 3 of 5 digits", "444", []string{ids[2]}},
		{"a whole last five", "55555", []string{ids[3]}},
		{"nobody has it", "99999", nil},
	}
	for _, c := range cases {
		got := e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: c.query})
		assert.Equal(t, append([]string{}, c.want...), ids2(got), c.name)
		assert.Equal(t, len(c.want), got.Total, c.name)
		assert.Equal(t, whole.TotalCount, got.TotalCount, "%s: counts ignore the query", c.name)
		assert.Equal(t, whole.NotFullyPaidCount, got.NotFullyPaidCount, c.name)
		assert.Equal(t, whole.OverpaidCount, got.OverpaidCount, c.name)
		assert.Equal(t, whole.PaymentPendingCount, got.PaymentPendingCount, c.name)
		assert.Equal(t, eventTotals, got.PaymentTotals, "%s: totals ignore the query", c.name)
	}
	// The person's own words still work, and a digit query combines with a filter.
	assert.Equal(t, []string{ids[2]}, ids2(e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "MEMBER-3"})))
	assert.Equal(t, []string{ids[1]}, ids2(e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "222", PaymentPendingOnly: true})))
	assert.Empty(t, e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "222", OverpaidOnly: true}).Registrations)
	assert.Len(t, e.list(t, e.orgCtx, service.ListRegistrationsInput{}).Registrations, 5, "an empty query still matches everyone")

	// An archived event is searched the same way.
	e.putEvent(t, e.evID, lifecycle.Archived, nil)
	assert.Equal(t, []string{ids[1]}, ids2(e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "222"})), "archived: pending record")
	assert.Equal(t, []string{ids[2]}, ids2(e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "444"})), "archived: rejected record")
	assert.Empty(t, e.list(t, e.orgCtx, service.ListRegistrationsInput{Query: "99999"}).Registrations, "archived: nobody has it")
}

func ids2(l *service.RegistrationList) []string { return ids(l.Registrations) }
