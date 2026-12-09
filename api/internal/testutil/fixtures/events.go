package fixtures

import (
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
)

// EventRow describes an event for Event. Zero values: Title "Event <name>",
// Status "open", StartTime orderrow.DefaultTime and EndTime two hours later.
// The other columns take the table's defaults (modification allowed, cash on).
type EventRow struct {
	Title     string
	Status    string
	StartTime time.Time
	EndTime   time.Time
}

// Event inserts an event named name (its ID is ID(name)) created by creatorID,
// straight in SQL, and returns the event ID. The creator is not made a
// manager; use EventManager for that.
func Event(t testing.TB, db *gorm.DB, name, creatorID string, rows ...EventRow) string {
	t.Helper()
	var r EventRow
	if len(rows) > 0 {
		r = rows[0]
	}
	if r.Title == "" {
		r.Title = "Event " + name
	}
	if r.Status == "" {
		r.Status = "open"
	}
	if r.StartTime.IsZero() {
		r.StartTime = orderrow.DefaultTime
	}
	if r.EndTime.IsZero() {
		r.EndTime = r.StartTime.Add(2 * time.Hour)
	}
	id := ID(name)
	err := db.Exec(`INSERT INTO events (id, creator_id, title, status, start_time, end_time) VALUES (?, ?, ?, ?, ?, ?)`,
		id, creatorID, r.Title, r.Status, r.StartTime, r.EndTime).Error
	if err != nil {
		t.Fatalf("fixtures.Event(%q): %v", name, err)
	}
	return id
}

// EventManager makes userID a manager of the event, straight in SQL, for
// tests that need a manager but are not about the invite flow.
func EventManager(t testing.TB, db *gorm.DB, eventID, userID string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO event_managers (event_id, user_id) VALUES (?, ?)`, eventID, userID).Error; err != nil {
		t.Fatalf("fixtures.EventManager(%s, %s): %v", eventID, userID, err)
	}
}

// EventItem inserts an item named name (its ID is ID(name)) in the event at
// the given price (NT$), with no limits, and returns the item ID.
func EventItem(t testing.TB, db *gorm.DB, name, eventID string, price int64) string {
	t.Helper()
	id := ID(name)
	if err := db.Exec(`INSERT INTO event_items (id, event_id, name, price) VALUES (?, ?, ?, ?)`, id, eventID, "Item "+name, price).Error; err != nil {
		t.Fatalf("fixtures.EventItem(%q): %v", name, err)
	}
	return id
}

// Registration inserts a registration named name (its ID is ID(name)) of
// userID in the event, with a line contact and a check-in code derived from
// the name, and returns the registration ID.
func Registration(t testing.TB, db *gorm.DB, name, eventID, userID string) string {
	t.Helper()
	id := ID(name)
	code := strings.ReplaceAll(id, "-", "") // 32 characters, unique per name
	err := db.Exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code)
		VALUES (?, ?, ?, 'line', '@test', ?)`, id, eventID, userID, code).Error
	if err != nil {
		t.Fatalf("fixtures.Registration(%q): %v", name, err)
	}
	return id
}

// RegistrationItem adds a line to the registration: quantity of the event
// item at unitPrice, none attended yet.
func RegistrationItem(t testing.TB, db *gorm.DB, registrationID, eventItemID string, quantity int, unitPrice int64) {
	t.Helper()
	err := db.Exec(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price) VALUES (?, ?, ?, ?)`,
		registrationID, eventItemID, quantity, unitPrice).Error
	if err != nil {
		t.Fatalf("fixtures.RegistrationItem(%s, %s): %v", registrationID, eventItemID, err)
	}
}

// RegistrationPayment inserts a payment named name (its ID is ID(name)) on the
// registration, in the status, method, amount, paid_at and recorded_by p
// gives (p.OrderID is ignored), and returns the payment ID.
func RegistrationPayment(t testing.TB, db *gorm.DB, name, registrationID string, p PaymentRow) string {
	t.Helper()
	p.ID = ID(name)
	p.OrderID = ""
	p.RegistrationID = registrationID
	orderrow.InsertPayment(t, db, p)
	return p.ID
}
