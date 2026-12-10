package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sentinel errors. Wrap them with fmt.Errorf("...: %w", ErrX) and map them to
// transport status codes in exactly one place (adapter/httpapi).
var (
	ErrNotFound            = errors.New("not found")
	ErrUnauthorized        = errors.New("unauthorized")
	ErrForbidden           = errors.New("forbidden")
	ErrConflict            = errors.New("conflict")
	ErrInvalid             = errors.New("invalid")
	ErrUpstream            = errors.New("upstream failure")
	ErrRangeNotSatisfiable = errors.New("range not satisfiable")
)

// MaxNameLen is the longest node name we accept, in bytes.
const MaxNameLen = 255

// ValidateName checks a folder or file name.
func ValidateName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("name is empty: %w", ErrInvalid)
	case len(name) > MaxNameLen:
		return fmt.Errorf("name is longer than %d bytes: %w", MaxNameLen, ErrInvalid)
	case !utf8.ValidString(name):
		return fmt.Errorf("name is not valid UTF-8: %w", ErrInvalid)
	case name == "." || name == "..":
		return fmt.Errorf("name %q is reserved: %w", name, ErrInvalid)
	case strings.TrimSpace(name) != name:
		return fmt.Errorf("name has leading or trailing spaces: %w", ErrInvalid)
	case strings.ContainsAny(name, `/\`):
		return fmt.Errorf("name contains a slash: %w", ErrInvalid)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("name contains a control character: %w", ErrInvalid)
		}
	}
	return nil
}
