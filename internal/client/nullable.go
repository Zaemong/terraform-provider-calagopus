package client

import (
	"bytes"
	"encoding/json"
)

// Nullable is a PATCH field with three states:
//
//   - unset: the field is left out of the JSON, and the panel keeps its value
//   - null: the field is sent as null, and the panel clears it
//   - value: the field is sent with a value
//
// The panel tells "left out" and "null" apart with serde_with's double_option.
// Use it with the `omitzero` JSON tag option.
type Nullable[T any] struct {
	set   bool
	valid bool
	value T
}

// Value returns a Nullable that sends v.
func Value[T any](v T) Nullable[T] {
	return Nullable[T]{set: true, valid: true, value: v}
}

// Null returns a Nullable that sends null.
func Null[T any]() Nullable[T] {
	return Nullable[T]{set: true}
}

// FromPtr returns Null for a nil pointer and Value(*p) otherwise.
func FromPtr[T any](p *T) Nullable[T] {
	if p == nil {
		return Null[T]()
	}
	return Value(*p)
}

// IsZero reports whether the field is unset. encoding/json calls it for `omitzero`.
func (n Nullable[T]) IsZero() bool {
	return !n.set
}

// MarshalJSON writes null or the value.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if !n.valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.value)
}

// UnmarshalJSON reads null or a value. It is only used in tests.
func (n *Nullable[T]) UnmarshalJSON(b []byte) error {
	n.set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		n.valid = false
		var zero T
		n.value = zero
		return nil
	}
	n.valid = true
	return json.Unmarshal(b, &n.value)
}

// Get returns the value and whether it is a non-null value.
func (n Nullable[T]) Get() (T, bool) {
	return n.value, n.valid
}
