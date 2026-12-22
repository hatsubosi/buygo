package payment_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// one is a person: what is payable and the records they have.
type one struct {
	payable int64
	records []*payment.Record
}

func rec(status payment.RecordStatus, amount int64) *payment.Record {
	return &payment.Record{Status: status, Amount: amount}
}

func tallyOf(people ...one) payment.Tally {
	var t payment.Tally
	for _, p := range people {
		confirmed, pending := payment.Totals(p.records)
		t.Add(payment.Summarize(p.payable, confirmed, pending), p.records)
	}
	return t
}

func TestTally(t *testing.T) {
	paid := one{300, []*payment.Record{rec(payment.RecordConfirmed, 300)}}
	waiting := one{300, []*payment.Record{rec(payment.RecordPending, 300)}}
	partial := one{500, []*payment.Record{rec(payment.RecordConfirmed, 200), rec(payment.RecordRejected, 100)}}
	over := one{300, []*payment.Record{rec(payment.RecordConfirmed, 400)}}
	refunded := one{300, []*payment.Record{rec(payment.RecordConfirmed, 400), rec(payment.RecordConfirmed, -50)}}
	cases := []struct {
		name   string
		people []one
		want   payment.Tally
	}{
		{"nobody", nil, payment.Tally{}},
		{"paid in full", []one{paid}, payment.Tally{ConfirmedAmount: 300, PayableTotal: 300}},
		{"pending only is unpaid, and counted apart", []one{waiting},
			payment.Tally{PendingCount: 1, PendingAmount: 300, UnpaidCount: 1, UnpaidAmount: 300, PayableTotal: 300}},
		{"rejected records count for nothing", []one{partial},
			payment.Tally{ConfirmedAmount: 200, UnpaidCount: 1, UnpaidAmount: 300, PayableTotal: 500}},
		{"overpaid is a positive refund", []one{over},
			payment.Tally{ConfirmedAmount: 400, OverpaidCount: 1, OverpaidAmount: 100, PayableTotal: 300}},
		{"a manager's refund lowers confirmed", []one{refunded},
			payment.Tally{ConfirmedAmount: 350, OverpaidCount: 1, OverpaidAmount: 50, PayableTotal: 300}},
		{"two pending records on one person", []one{{300, []*payment.Record{rec(payment.RecordPending, 100), rec(payment.RecordPending, 50)}}},
			payment.Tally{PendingCount: 2, PendingAmount: 150, UnpaidCount: 1, UnpaidAmount: 300, PayableTotal: 300}},
		{"zero payable and nothing paid is neither", []one{{0, nil}}, payment.Tally{}},
		{"everyone", []one{paid, waiting, partial, over, refunded},
			payment.Tally{PendingCount: 1, PendingAmount: 300, ConfirmedAmount: 1250, UnpaidCount: 2, UnpaidAmount: 600,
				OverpaidCount: 2, OverpaidAmount: 150, PayableTotal: 1700}},
	}
	for _, c := range cases {
		got := tallyOf(c.people...)
		assert.Equal(t, c.want, got, c.name)
		assert.Equal(t, got.PayableTotal, got.ConfirmedAmount+got.UnpaidAmount-got.OverpaidAmount, "%s: the identity", c.name)
	}
}
