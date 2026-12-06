package domain

import "github.com/google/uuid"

// ID is the identifier of every entity.
type ID = uuid.UUID

// NilID is the zero identifier.
var NilID = uuid.Nil

// NewID returns a UUID version 7 (RFC 9562): time-ordered, with better index locality than v4.
func NewID() ID {
	return uuid.Must(uuid.NewV7())
}

// ParseID parses a UUID. The field name goes into the error message.
func ParseID(value, field string) (ID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return NilID, InvalidArgument("'%s' must be a UUID.", field)
	}
	return id, nil
}
