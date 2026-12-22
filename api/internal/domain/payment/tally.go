package payment

// Tally accumulates the payment totals of a whole group buy or event
// (PY-15), one order or registration at a time. Pure integers; the amounts
// come from each Summary (PY-06), never re-derived from the records.
// Confirmed + UnpaidAmount - OverpaidAmount = PayableTotal always holds.
type Tally struct {
	PendingCount    int   // pending records; rejected ones are not counted
	PendingAmount   int64 // the sum of those records
	ConfirmedAmount int64 // the sum of the Summaries' confirmed totals
	UnpaidCount     int   // people whose Difference is above 0
	UnpaidAmount    int64 // the sum of those differences
	OverpaidCount   int   // people whose Difference is below 0
	OverpaidAmount  int64 // the sum of what is owed back, as a positive number
	PayableTotal    int64 // the sum of Payable
}

// Add counts one order or registration: its summary and its payment records.
func (t *Tally) Add(s Summary, records []*Record) {
	for _, r := range records {
		if r.Status == RecordPending {
			t.PendingCount++
		}
	}
	t.PendingAmount += s.Pending
	t.ConfirmedAmount += s.Confirmed
	t.PayableTotal += s.Payable
	switch {
	case s.Difference > 0:
		t.UnpaidCount++
		t.UnpaidAmount += s.Difference
	case s.Difference < 0:
		t.OverpaidCount++
		t.OverpaidAmount -= s.Difference
	}
}
