// Package device defines shared device identities and ID validation.
package device

import (
	"errors"
	"regexp"
)

// Kind identifies the device collection exposed by the device API.
type Kind string

const (
	Plug  Kind = "plugs"
	Light Kind = "lights"
)

// Ref identifies a device within its collection. The same ID can exist in
// different collections, so both fields are needed to identify a device.
type Ref struct {
	ID   string
	Kind Kind
}

var validID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// ValidID reports whether id is a supported, case-sensitive device ID.
func ValidID(id string) bool {
	return validID.MatchString(id)
}

// Valid reports whether this is a supported device collection.
func (k Kind) Valid() bool { return k == Plug || k == Light }

// Validate checks both parts of a device identity.
func (r Ref) Validate() error {
	if !r.Kind.Valid() {
		return errors.New("unsupported device kind")
	}
	if !ValidID(r.ID) {
		return errors.New("invalid device ID")
	}
	return nil
}
