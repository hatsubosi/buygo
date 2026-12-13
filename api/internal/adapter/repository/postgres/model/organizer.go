package model

import "github.com/hatsubosi/buygo/api/internal/domain/organizer"

// OrganizerContact is one element of the organizer_contacts column of
// group_buys and events.
type OrganizerContact struct {
	Label    string `json:"label"`
	Platform string `json:"platform"`
	Handle   string `json:"handle"`
}

func organizerContactsToDomain(rows []OrganizerContact, visibility string) organizer.Contacts {
	out := organizer.Contacts{Visibility: organizer.Visibility(visibility)}
	for _, r := range rows {
		out.Items = append(out.Items, organizer.Contact{Label: r.Label, Platform: r.Platform, Handle: r.Handle})
	}
	return out
}

// organizerContactsFromDomain never returns nil: a nil slice would be stored
// as JSON null, which the column refuses.
func organizerContactsFromDomain(c organizer.Contacts) []OrganizerContact {
	rows := make([]OrganizerContact, 0, len(c.Items))
	for _, it := range c.Items {
		rows = append(rows, OrganizerContact{Label: it.Label, Platform: it.Platform, Handle: it.Handle})
	}
	return rows
}

// organizerVisibilityFromDomain falls back to the column's default for a set
// that was never given one.
func organizerVisibilityFromDomain(c organizer.Contacts) string {
	if c.Visibility == organizer.Unspecified {
		return string(organizer.Participants)
	}
	return string(c.Visibility)
}
