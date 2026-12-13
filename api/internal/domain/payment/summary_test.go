package payment_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

func TestRule_PY06_DerivedPaymentStatus(t *testing.T) {
	cases := []struct {
		name                        string
		payable, confirmed, pending int64
		want                        payment.Summary
	}{
		{"nothing confirmed", 500, 0, 0,
			payment.Summary{Payable: 500, Difference: 500, Status: payment.StatusUnpaid}},
		{"only pending counts as unpaid", 500, 0, 500,
			payment.Summary{Payable: 500, Pending: 500, Difference: 500, Status: payment.StatusUnpaid}},
		{"refund below zero is still unpaid", 500, -30, 0,
			payment.Summary{Payable: 500, Confirmed: -30, Difference: 530, Status: payment.StatusUnpaid}},
		{"partial", 500, 1, 0,
			payment.Summary{Payable: 500, Confirmed: 1, Difference: 499, Status: payment.StatusPartial}},
		{"partial one short", 500, 499, 100,
			payment.Summary{Payable: 500, Confirmed: 499, Pending: 100, Difference: 1, Status: payment.StatusPartial}},
		{"paid exactly", 500, 500, 0,
			payment.Summary{Payable: 500, Confirmed: 500, Status: payment.StatusPaid}},
		{"overpaid by one", 500, 501, 0,
			payment.Summary{Payable: 500, Confirmed: 501, Difference: -1, Status: payment.StatusOverpaid}},
		{"zero payable, no payments is paid", 0, 0, 0,
			payment.Summary{Status: payment.StatusPaid}},
		{"zero payable, pending only is paid", 0, 0, 200,
			payment.Summary{Pending: 200, Status: payment.StatusPaid}},
		{"zero payable, confirmed is overpaid", 0, 200, 0,
			payment.Summary{Confirmed: 200, Difference: -200, Status: payment.StatusOverpaid}},
		{"zero payable, refund larger than paid is unpaid", 0, -50, 0,
			payment.Summary{Confirmed: -50, Difference: 50, Status: payment.StatusUnpaid}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, payment.Summarize(c.payable, c.confirmed, c.pending))
		})
	}
}

// A payable below zero counts as zero (PY-13); Summarize is where that
// happens for orders and registrations alike.
func TestSummarize_NegativePayableCountsAsZero(t *testing.T) {
	assert.Equal(t, payment.Summary{Status: payment.StatusPaid}, payment.Summarize(-120, 0, 0))
	assert.Equal(t, payment.Summary{Confirmed: 100, Difference: -100, Status: payment.StatusOverpaid},
		payment.Summarize(-120, 100, 0))
}

func TestTotals_SumsConfirmedAndPendingOnly(t *testing.T) {
	records := []*payment.Record{
		{Amount: 300, Status: payment.RecordConfirmed},
		{Amount: -20, Status: payment.RecordConfirmed},
		{Amount: 100, Status: payment.RecordPending},
		{Amount: 40, Status: payment.RecordPending},
		{Amount: 50, Status: payment.RecordRejected},
	}
	confirmed, pending := payment.Totals(records)
	assert.Equal(t, int64(280), confirmed)
	assert.Equal(t, int64(140), pending)

	confirmed, pending = payment.Totals(nil)
	assert.Zero(t, confirmed)
	assert.Zero(t, pending)
}

// A-15: what the member reported is not asked for again.
func TestSummary_Unreported(t *testing.T) {
	assert.Equal(t, int64(100), payment.Summarize(100, 0, 0).Unreported())
	assert.Equal(t, int64(30), payment.Summarize(100, 20, 50).Unreported())
	assert.Equal(t, int64(0), payment.Summarize(100, 0, 100).Unreported())
	assert.Equal(t, int64(0), payment.Summarize(100, 50, 80).Unreported(), "reported too much")
	assert.Equal(t, int64(0), payment.Summarize(100, 150, 0).Unreported(), "overpaid")
}
