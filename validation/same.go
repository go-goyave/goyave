package validation

import (
	"fmt"
	"reflect"

	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/walk"
)

// SameValidator validates the field under validation is strictly equal to the field identified
// by the given path. Values of different types are never equal.
// For arrays, objects and numbers, the values are compared using [reflect.DeepEqual].
// For numbers, make sure the two compared numbers have the same type. A `uint` with value `1` will be considered
// different from an `int` with value `1`.
// Files and unsupported types are not checked and never pass this validator.
type SameValidator struct {
	Path *walk.Path
	BaseValidator
}

// Validate checks the field under validation satisfies this validator's criteria.
func (v *SameValidator) Validate(ctx *Context) bool {
	fieldType := GetFieldType(ctx.Value)
	ok := true

	if fieldType == FieldTypeUnsupported || fieldType == FieldTypeFile {
		// We cannot validate this field
		return false
	}

	v.Path.Walk(ctx.Data, func(c *walk.Context) {
		lastParent := c.Path.LastParent()
		if lastParent != nil && lastParent.Type == walk.PathTypeArray && c.Found == walk.ElementNotFound {
			return
		}

		if c.Found != walk.Found {
			ok = false
			c.Break()
			return
		}

		switch fieldType {
		case FieldTypeString:
			str, okStr := c.Value.(string)
			ok = okStr && ctx.Value.(string) == str
		case FieldTypeBool:
			b, okBool := c.Value.(bool)
			ok = okBool && ctx.Value.(bool) == b
		case FieldTypeArray, FieldTypeObject, FieldTypeNumeric:
			ok = reflect.DeepEqual(ctx.Value, c.Value)
		}

		if !ok {
			c.Break()
		}
	})
	return ok
}

// Name returns the string name of the validator.
func (v *SameValidator) Name() string { return "same" }

// MessagePlaceholders returns the ":other" placeholder.
func (v *SameValidator) MessagePlaceholders(c *Context) []string {
	return []string{
		":other", GetFieldName(c.Lang, v.Path),
	}
}

// Same validates the field under validation is strictly equal to the field identified
// by the given path. Values of different types are never equal.
// For arrays, objects and numbers, the values are compared using [reflect.DeepEqual].
// For numbers, make sure the two compared numbers have the same type. A `uint` with value `1` will be considered
// different from an `int` with value `1`.
// Files and unsupported types are not checked and never pass this validator.
func Same(path string) *SameValidator {
	p, err := walk.Parse(path)
	if err != nil {
		panic(errwrap.NewSkip(fmt.Errorf("validation.Same: path parse error: %w", err), 3))
	}
	return &SameValidator{Path: p}
}
