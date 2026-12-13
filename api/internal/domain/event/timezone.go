package event

import (
	"fmt"
	"time"
	// The runtime image has no zone database; this one is built in.
	_ "time/tzdata"
)

// FallbackTimeZone is the default zone when none is configured (EV-06).
const FallbackTimeZone = "Asia/Taipei"

// CheckTimeZone reports whether name is an IANA zone name such as
// "Asia/Tokyo". The empty name and "Local" (the server's own zone) are not.
// Names are used as given: no trimming.
func CheckTimeZone(name string) error {
	if name == "" || name == "Local" {
		return fmt.Errorf("time zone %q is not an IANA name such as Asia/Tokyo", name)
	}
	if _, err := time.LoadLocation(name); err != nil {
		return fmt.Errorf("time zone %q is not an IANA name such as Asia/Tokyo", name)
	}
	return nil
}
