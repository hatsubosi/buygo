// Package lifecycle holds what group buys and events share about their
// status (A-1): the four stored states, the deadline that closes an open
// one, and the table of allowed changes.
package lifecycle

import "time"

// Status is the stored status. The proto calls them draft, open, closed,
// archived.
type Status int

const (
	Unspecified Status = 0
	Draft       Status = 1
	Open        Status = 2
	Closed      Status = 3
	Archived    Status = 4
)

// PersonalDataRetention is how long an archived one keeps recipient data and
// account digits (GB-22, EV-04), counted from when it was archived.
const PersonalDataRetention = 90 * 24 * time.Hour

// ArchivedAt is the archived_at of one whose status becomes to at now: the
// count starts when it is archived and ends when it is restored (A-1).
func ArchivedAt(to Status, now time.Time) *time.Time {
	if to != Archived {
		return nil
	}
	return &now
}

// Effective applies the deadline to the stored status (A-1, GB-03): an open
// one whose deadline has passed counts as closed.
func Effective(s Status, deadline *time.Time, now time.Time) Status {
	if s == Open && deadline != nil && !now.Before(*deadline) {
		return Closed
	}
	return s
}

// transitions is the table of allowed status changes (A-1), from the
// effective status. Moving to or from archived is for the creator only.
var transitions = map[Status][]Status{
	Draft:    {Open, Archived},
	Open:     {Closed, Draft, Archived},
	Closed:   {Open, Draft, Archived},
	Archived: {Closed},
}

// TransitionAllowed reports whether the table of A-1 allows from → to.
func TransitionAllowed(from, to Status) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// Valid reports whether s is one of the four states.
func (s Status) Valid() bool {
	return s >= Draft && s <= Archived
}

// Label is the word users see for the status (GLOSSARY.md).
func (s Status) Label() string {
	switch s {
	case Draft:
		return "草稿"
	case Open:
		return "開放中"
	case Closed:
		return "已截止"
	case Archived:
		return "已封存"
	}
	return ""
}

// Text is the status as the status columns store it.
func (s Status) Text() string {
	switch s {
	case Open:
		return "open"
	case Closed:
		return "closed"
	case Archived:
		return "archived"
	default:
		return "draft"
	}
}

// FromText reads a status column; anything unknown is a draft.
func FromText(s string) Status {
	switch s {
	case "open":
		return Open
	case "closed":
		return Closed
	case "archived":
		return Archived
	default:
		return Draft
	}
}
