package handler

import (
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
)

// fromProtoOrganizerContacts passes the contacts to the service as sent; the
// service checks them (GB-23, EV-05). A platform the API does not know
// becomes "", which the service rejects.
func fromProtoOrganizerContacts(c *v1.OrganizerContacts) ([]organizer.Contact, organizer.Visibility) {
	if c == nil {
		return nil, organizer.Unspecified
	}
	var items []organizer.Contact
	for _, it := range c.Contacts {
		if it == nil {
			continue
		}
		platform, _ := fromProtoContactPlatform(it.Platform)
		items = append(items, organizer.Contact{Label: it.Label, Platform: platform, Handle: it.Handle})
	}
	var vis organizer.Visibility
	switch c.Visibility {
	case v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_PARTICIPANTS:
		vis = organizer.Participants
	case v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_EVERYONE:
		vis = organizer.Everyone
	}
	return items, vis
}

// toProtoOrganizerContacts writes the contacts the service left visible to
// the caller; the field stays unset when there is nothing to show.
func toProtoOrganizerContacts(c organizer.Contacts) *v1.OrganizerContacts {
	if len(c.Items) == 0 {
		return nil
	}
	out := &v1.OrganizerContacts{}
	for _, it := range c.Items {
		platform, _ := toProtoContactPlatform(it.Platform)
		out.Contacts = append(out.Contacts, &v1.OrganizerContact{Label: it.Label, Platform: platform, Handle: it.Handle})
	}
	switch c.Visibility {
	case organizer.Everyone:
		out.Visibility = v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_EVERYONE
	default:
		out.Visibility = v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_PARTICIPANTS
	}
	return out
}
