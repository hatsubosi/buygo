package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// The title is the key that makes the event safe to seed again: it is made
// only when its creator has none with that title.
const (
	eventTitle = "週末桌遊聚會"

	itemEntry = "入場"
	itemLunch = "午餐便當"
	itemDice  = "紀念骰子" // capped at 2 seats, both taken: the full item
)

func eventInput(now time.Time) service.EventInput {
	start := now.Add(14 * 24 * time.Hour)
	deadline := now.Add(10 * 24 * time.Hour)
	two, thirty := 2, 30
	return service.EventInput{
		Settings: service.EventSettingsInput{
			Title:                eventTitle,
			Description:          "桌遊、午餐與紀念品一次報名；同時報名多個項目有優惠。",
			StartTime:            start,
			EndTime:              start.Add(5 * time.Hour),
			Location:             "台北市中山區 骰子工坊",
			TimeZone:             "Asia/Taipei",
			RegistrationDeadline: &deadline,
			AllowModification:    true,
			Payment:              &service.PaymentSettingsInput{CashEnabled: true, TransferEnabled: true, TransferInstructions: "玉山銀行（808） 戶名 小安"},
			OrganizerContacts:    []organizer.Contact{{Label: "小安", Platform: "line", Handle: "an_buygo"}},
			OrganizerVisibility:  organizer.Participants,
		},
		Items: []service.EventItemInput{
			{Name: itemEntry, Price: 300, MaxParticipants: &thirty, AllowMultiple: true},
			{Name: itemLunch, Price: 150},
			{Name: itemDice, Price: 80, MaxParticipants: &two},
		},
		Discounts: []service.EventDiscountInput{
			{MinDistinctItems: 2, DiscountAmount: 50},
			{MinDistinctItems: 3, DiscountAmount: 120},
		},
	}
}

// seedRegistration is one member's registration: items are item names with
// their seats. attends lists the items whose seats are marked as arrived.
type seedRegistration struct {
	buyer   int // index into seededUsers.buyers
	items   []seedItem
	contact service.ContactInput
	attends []string
}

// eventRegistrations leaves 紀念骰子 with no seat left (user1 and user2 took
// both), user1 registered for all three items (the 120 discount) and user2 for
// two (the 50 one); user4 and user5 have not registered, so flow 4 can.
func eventRegistrations() []seedRegistration {
	return []seedRegistration{
		{buyer: 0, items: []seedItem{{itemEntry, "", 2}, {itemLunch, "", 1}, {itemDice, "", 1}},
			contact: service.ContactInput{Platform: "line", Handle: "user1-line"}, attends: []string{itemEntry}},
		{buyer: 1, items: []seedItem{{itemEntry, "", 1}, {itemDice, "", 1}},
			contact: service.ContactInput{Platform: "line", Handle: "user2-line"}},
		{buyer: 2, items: []seedItem{{itemLunch, "", 1}},
			contact: service.ContactInput{Platform: "line", Handle: "user3-line", Note: "不吃牛"}},
	}
}

// seedEvents makes organizer1's open event through EventService, the same
// code the API runs: three items (one full), two discount levels, three
// registrations by user1 to user3 and the attendance of one of them. Each
// part runs only when its state is not there yet, so seeding again adds nothing.
func seedEvents(ctx context.Context, database *gorm.DB, users *seededUsers, stdout io.Writer) error {
	repo := postgres.NewEventRepository(database)
	organizer := auth.NewContext(ctx, auth.Identity{UserID: users.organizers[0], Role: user.RoleOrganizer})
	now := time.Now()
	// Registrations come a few hours apart, after the event was made a day ago.
	dayAgo := service.NewEventService(repo, func() time.Time { return now.Add(-24 * time.Hour) })

	var id string
	err := database.Raw(`SELECT id FROM events WHERE creator_id = ? AND title = ?`, users.organizers[0], eventTitle).Row().Scan(&id)
	switch {
	case err == nil:
		fmt.Fprintln(stdout, "Event already exists:", eventTitle)
	case errors.Is(err, sql.ErrNoRows):
		view, err := dayAgo.CreateEvent(organizer, eventInput(now))
		if err != nil {
			return fmt.Errorf("create %s: %w", eventTitle, err)
		}
		id = view.Event.ID
		if _, err := dayAgo.UpdateEventStatus(organizer, id, lifecycle.Open, nil, false); err != nil {
			return fmt.Errorf("open %s: %w", eventTitle, err)
		}
		fmt.Fprintln(stdout, "Created event:", eventTitle)
	default:
		return err
	}

	for i, r := range eventRegistrations() {
		buyerID := users.buyers[r.buyer]
		var found int64
		if err := database.Raw(`SELECT count(*) FROM registrations WHERE event_id = ? AND user_id = ?`, id, buyerID).Scan(&found).Error; err != nil {
			return err
		}
		if found > 0 {
			fmt.Fprintf(stdout, "Registration of user%d already exists\n", r.buyer+1)
			continue
		}
		member := auth.NewContext(ctx, auth.Identity{UserID: buyerID, Role: user.RoleUser})
		at := now.Add(-time.Duration(3-i) * time.Hour)
		atReg := service.NewEventService(repo, func() time.Time { return at })
		in := service.SaveMyRegistrationInput{EventID: id, Contact: r.contact}
		for _, it := range r.items {
			itemID, err := eventItemID(database, id, it.product)
			if err != nil {
				return err
			}
			in.Items = append(in.Items, service.RegistrationItemInput{EventItemID: itemID, Quantity: it.quantity})
		}
		view, _, err := atReg.SaveMyRegistration(member, in)
		if err != nil {
			return fmt.Errorf("registration of user%d: %w", r.buyer+1, err)
		}
		fmt.Fprintf(stdout, "Created registration of user%d in %s\n", r.buyer+1, eventTitle)

		if len(r.attends) == 0 {
			continue
		}
		atDoor := service.NewEventService(repo, func() time.Time { return now.Add(-30 * time.Minute) })
		var entries []service.AttendanceInput
		for _, name := range r.attends {
			itemID, err := eventItemID(database, id, name)
			if err != nil {
				return err
			}
			entries = append(entries, service.AttendanceInput{EventItemID: itemID, Attended: 1})
		}
		if _, err := atDoor.SetAttendance(organizer, view.Registration.ID, entries); err != nil {
			return fmt.Errorf("attendance of user%d: %w", r.buyer+1, err)
		}
		fmt.Fprintf(stdout, "Recorded attendance of user%d\n", r.buyer+1)
	}
	return nil
}

func eventItemID(database *gorm.DB, eventID, name string) (string, error) {
	var id string
	if err := database.Raw(`SELECT id FROM event_items WHERE event_id = ? AND name = ?`, eventID, name).Row().Scan(&id); err != nil {
		return "", fmt.Errorf("item %s: %w", name, err)
	}
	return id, nil
}
