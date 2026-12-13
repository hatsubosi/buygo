package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
)

func TestOrganizerContacts_ProtoRoundTrip(t *testing.T) {
	in := &v1.OrganizerContacts{
		Contacts: []*v1.OrganizerContact{
			{Label: "小安", Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "an"},
			nil,
			{Label: "客服", Platform: v1.ContactPlatform_CONTACT_PLATFORM_PLURK, Handle: "help"},
		},
		Visibility: v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_EVERYONE,
	}
	items, vis := fromProtoOrganizerContacts(in)
	assert.Equal(t, []organizer.Contact{{Label: "小安", Platform: "line", Handle: "an"}, {Label: "客服", Platform: "plurk", Handle: "help"}}, items)
	assert.Equal(t, organizer.Everyone, vis)

	out := toProtoOrganizerContacts(organizer.Contacts{Items: items, Visibility: vis})
	assert.Equal(t, v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_EVERYONE, out.Visibility)
	assert.Equal(t, v1.ContactPlatform_CONTACT_PLATFORM_PLURK, out.Contacts[1].Platform)
	assert.Equal(t, "客服", out.Contacts[1].Label)
}

func TestOrganizerContacts_ProtoEdges(t *testing.T) {
	items, vis := fromProtoOrganizerContacts(nil)
	assert.Nil(t, items)
	assert.Equal(t, organizer.Unspecified, vis)

	items, vis = fromProtoOrganizerContacts(&v1.OrganizerContacts{
		Contacts:   []*v1.OrganizerContact{{Label: "x", Platform: v1.ContactPlatform(99), Handle: "h"}},
		Visibility: v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_PARTICIPANTS,
	})
	assert.Equal(t, "", items[0].Platform, "an unknown platform stays empty for the service to reject")
	assert.Equal(t, organizer.Participants, vis)

	assert.Nil(t, toProtoOrganizerContacts(organizer.Contacts{}), "hidden: the field is unset")
	assert.Nil(t, toProtoOrganizerContacts(organizer.Contacts{Visibility: organizer.Participants}), "none: the field is unset")
	one := toProtoOrganizerContacts(organizer.Contacts{Items: []organizer.Contact{{Label: "x", Platform: "line", Handle: "h"}}})
	assert.Equal(t, v1.OrganizerContactVisibility_ORGANIZER_CONTACT_VISIBILITY_PARTICIPANTS, one.Visibility)
}
