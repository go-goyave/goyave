package typeutil

import (
	"database/sql"
	"database/sql/driver"
	"encoding"
	"encoding/json/v2"

	"goyave.dev/copier"
	"goyave.dev/goyave/v6/util/errwrap"
)

// Undefined utility type wrapping a generic value used to differentiate
// between the absence of a field and its zero value, without using pointers.
//
// This is especially useful when using wrappers such as [sql.NullString], which
// are structures that encode/decode to a non-struct value. When working with
// requests that may or may not contain a field that is a nullable value, you cannot
// use pointers to define the presence or absence of this kind of structure. Thus the
// case where the field is absent (zero-value) and where the field is present but has
// a null value are indistinguishable.
//
// This type implements:
//   - [encoding.TextUnmarshaler]
//   - [json.Unmarshaler]
//   - [json.Marshaler]
//   - [driver.Valuer]
//   - [sql.Scanner]
//
// It is recommended to use the json tag `omitzero` on struct fields of type [Undefined]
// to properly handle JSON marshaling, model mapping and DTO conversion.
//
// This type can be used in response DTOs or for scanning database results. This is useful when
// you don't always select all fields from the model and you don't want the unselected fields to
// show in the response.
type Undefined[T any] struct {
	Val     T
	Present bool
}

// NewUndefined creates a new [Undefined] wrapper with `Present` set to `true`.
func NewUndefined[T any](val T) Undefined[T] {
	return Undefined[T]{
		Val:     val,
		Present: true,
	}
}

// Set the value. Automatically sets [Undefined.Present] to `true`.
func (u *Undefined[T]) Set(value T) {
	u.Val = value
	u.Present = true
}

// Unset the value (reset to zero-value) and set [Undefined.Present] to `false`.
// This effectively works like if the value was entirely removed from the struct.
func (u *Undefined[T]) Unset() {
	var v T
	u.Val = v
	u.Present = false
}

// UnmarshalJSON implements [json.Unmarshaler].
// On successful unmarshal of the underlying value, sets the [Undefined.Present] field to `true`.
func (u *Undefined[T]) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &u.Val); err != nil {
		return errwrap.Errorf("typeutil.Undefined: couldn't unmarshal JSON: %w", err)
	}

	u.Present = true
	return nil
}

// MarshalJSON implements [json.Marshaler].
// Only the value is marshaled, even if the field is not present.
// Therefore, it is recommended to use the json tag `omitzero`.
func (u Undefined[T]) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(u.Val)
	if err != nil {
		return nil, errwrap.Errorf("typeutil.Undefined: couldn't JSON marshal: %w", err)
	}
	return data, nil
}

// UnmarshalText implements [encoding.TextUnmarshaler].
// On successful unmarshal of the underlying value, set the [Undefined.Present] to `true`.
// This implementation will return an error if the underlying value doesn't implement
// [encoding.TextUnmarshaler].
func (u *Undefined[T]) UnmarshalText(text []byte) error {
	u.Present = len(text) > 0
	if textUnmarshaler, ok := any(&u.Val).(encoding.TextUnmarshaler); ok {
		if err := textUnmarshaler.UnmarshalText(text); err != nil {
			return errwrap.New(err)
		}
		u.Present = true
		return nil
	}

	return errwrap.New("typeutil.Undefined: cannot unmarshal text: underlying value doesn't implement encoding.TextUnmarshaler")
}

// IsZero returns true for non-present values.
func (u Undefined[T]) IsZero() bool {
	return !u.Present
}

// IsPresent returns true for present values.
func (u Undefined[T]) IsPresent() bool {
	return u.Present
}

// Value implements the [driver.Valuer] interface.
func (u Undefined[T]) Value() (driver.Value, error) {
	if !u.Present {
		return nil, nil
	}

	if valuer, ok := any(u.Val).(driver.Valuer); ok {
		v, err := valuer.Value()
		return v, errwrap.New(err)
	}
	return u.Val, nil
}

// Scan implements the [sql.Scanner] interface.
//
// When called, always set [Undefined.Present] to `true`.
//
// If `src` is of type [Undefined], [*Undefined], `T` or `*T`, the value is copied
// directly. In case of nil pointer, T's zero value is used instead.
//
// If the generic type T implements [sql.Scanner] and `src`'s type doesn't match any of
// the above, T's `Scan()` method will be used.
//
// This implementation is also useful in the case of model mapping with [goyave.dev/goyave/v6/util/typeutil.Copy].
func (u *Undefined[T]) Scan(src any) error {
	u.Present = true

	switch val := src.(type) {
	case nil:
		var t T
		u.Val = t
	case Undefined[T]:
		u.Val = val.Val
	case *Undefined[T]:
		if val == nil {
			var t T
			u.Val = t
		} else {
			u.Val = val.Val
		}
	case T:
		u.Val = val
	case *T:
		if val == nil {
			var t T
			u.Val = t
		} else {
			u.Val = *val
		}
	default:
		if scanner, ok := any(&u.Val).(sql.Scanner); ok {
			return errwrap.New(scanner.Scan(src))
		}
		var t T
		return errwrap.Errorf("typeutil.Undefined: Scan() incompatible types (src: %T, dst: %T)", src, t)
	}
	return nil
}

// CopyValue implements the copier.Valuer interface.
func (u Undefined[T]) CopyValue() any {
	if !u.Present {
		return nil
	}

	if valuer, ok := any(u.Val).(copier.Valuer); ok {
		return valuer.CopyValue()
	}
	return u.Val
}

// Default return the value if present, otherwise returns the given default value.
func (u Undefined[T]) Default(defaultValue T) T {
	if u.Present {
		return u.Val
	}
	return defaultValue
}
