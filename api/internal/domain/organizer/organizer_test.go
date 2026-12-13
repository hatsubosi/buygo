package organizer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
)

func one(label, platform, handle string) []organizer.Contact {
	return []organizer.Contact{{Label: label, Platform: platform, Handle: handle}}
}

func TestParse_TrimsAndDefaultsTheVisibility(t *testing.T) {
	got, err := organizer.Parse(one(" 小安 ", "line", " an "), organizer.Unspecified)
	require.NoError(t, err)
	assert.Equal(t, organizer.Contacts{Items: one("小安", "line", "an"), Visibility: organizer.Participants}, got)

	got, err = organizer.Parse(nil, organizer.Everyone)
	require.NoError(t, err)
	assert.Equal(t, organizer.Contacts{Visibility: organizer.Participants}, got, "no contacts: nothing to make public")
}

func TestParse_Limits(t *testing.T) {
	ok := func(label, handle string) error {
		_, err := organizer.Parse(one(label, "other", handle), organizer.Everyone)
		return err
	}
	assert.NoError(t, ok(strings.Repeat("字", organizer.MaxLabelRunes), strings.Repeat("字", organizer.MaxHandleRunes)))
	for name, err := range map[string]error{
		"label too long":  ok(strings.Repeat("字", organizer.MaxLabelRunes+1), "h"),
		"handle too long": ok("l", strings.Repeat("字", organizer.MaxHandleRunes+1)),
		"blank label":     ok(" ", "h"),
		"blank handle":    ok("l", " "),
	} {
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, name)
	}
	_, err := organizer.Parse(one("l", "fax", "h"), organizer.Participants)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "unknown platform")
	_, err = organizer.Parse(one("l", "line", "h"), "friends")
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "unknown visibility")

	var six []organizer.Contact
	for range organizer.MaxContacts + 1 {
		six = append(six, one("l", "line", "h")...)
	}
	_, err = organizer.Parse(six, organizer.Participants)
	assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, "six")
	_, err = organizer.Parse(six[:organizer.MaxContacts], organizer.Participants)
	assert.NoError(t, err, "five")
}

func TestContacts_Redacted(t *testing.T) {
	items := one("l", "line", "h")
	for _, tc := range []struct {
		vis         organizer.Visibility
		participant bool
		shown       bool
	}{
		{organizer.Participants, false, false},
		{organizer.Participants, true, true},
		{organizer.Everyone, false, true},
		{organizer.Everyone, true, true},
	} {
		got := organizer.Contacts{Items: items, Visibility: tc.vis}.Redacted(tc.participant)
		if tc.shown {
			assert.Equal(t, organizer.Contacts{Items: items, Visibility: tc.vis}, got, "%s %v", tc.vis, tc.participant)
		} else {
			assert.Equal(t, organizer.Contacts{}, got, "%s %v", tc.vis, tc.participant)
		}
	}
}
