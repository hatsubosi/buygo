package handler

import (
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

// fromProtoVisibility passes who can see a group buy or an event to the
// service as sent (GB-25, EV-07). A value this API does not know becomes a
// text the service rejects, so a newer client is told instead of being saved
// as everyone.
func fromProtoVisibility(v v1.ItemVisibility) visibility.Visibility {
	switch v {
	case v1.ItemVisibility_ITEM_VISIBILITY_UNSPECIFIED:
		return visibility.Unspecified
	case v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE:
		return visibility.Everyone
	case v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN:
		return visibility.SignedIn
	}
	return visibility.Visibility("unknown")
}

// toProtoVisibility writes who can see it; a value never saved reads as everyone.
func toProtoVisibility(v visibility.Visibility) v1.ItemVisibility {
	if v == visibility.SignedIn {
		return v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN
	}
	return v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE
}
