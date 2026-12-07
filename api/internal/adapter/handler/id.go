package handler

import (
	"errors"

	"connectrpc.com/connect"
	"github.com/google/uuid"
)

var errInvalidID = errors.New("not found")

// checkID returns a NotFound error when id, taken from a request, is not a
// valid uuid. Every stored ID is a uuid, so such an ID cannot point at
// anything; checking here keeps it from reaching the database as a type
// error.
//
// Use it only for fields that must point at existing data. Where an empty
// string has a meaning (SpecInput.id: empty means a new spec), check for
// empty first and call this only for a non-empty value.
func checkID(id string) error {
	if len(id) != 36 { // reject the 32-digit, braced and urn: forms uuid.Parse also takes
		return connect.NewError(connect.CodeNotFound, errInvalidID)
	}
	if _, err := uuid.Parse(id); err != nil {
		return connect.NewError(connect.CodeNotFound, errInvalidID)
	}
	return nil
}

// checkIDs applies checkID to each id.
func checkIDs(ids []string) error {
	for _, id := range ids {
		if err := checkID(id); err != nil {
			return err
		}
	}
	return nil
}

// checkOptionalID is checkID for a field where empty has a meaning (a new
// row, or nothing chosen): empty passes, anything else must be a uuid.
func checkOptionalID(id string) error {
	if id == "" {
		return nil
	}
	return checkID(id)
}
