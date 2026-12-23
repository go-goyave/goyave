package typeutil

import (
	"encoding/json/v2"

	"goyave.dev/copier"
	"goyave.dev/goyave/v6/util/errwrap"
)

// Convert anything into the desired type using JSON marshaling and unmarshaling.
//
// By default, field names matching is case-insensitive. If you want to change this
// behavior, pass the option [json.MatchCaseInsensitiveNames] with a `false` value.
//
// If the type already matches, the input is returned directly.
func Convert[T any](data any, opts ...json.Options) (T, error) {
	if v, ok := data.(T); ok {
		return v, nil
	}
	jsonOpts := make([]json.Options, 0, len(opts)+1)
	jsonOpts = append(jsonOpts, json.MatchCaseInsensitiveNames(true))
	jsonOpts = append(jsonOpts, opts...)

	var result T
	buf, err := json.Marshal(data, jsonOpts...)
	if err != nil {
		return result, errwrap.NewSkip(err, 3)
	}
	err = json.Unmarshal(buf, &result, jsonOpts...)
	return result, errwrap.NewSkip(err, 3)
}

// MustConvert anything into the desired type using JSON marshaling and unmarshaling.
// Panics if it fails.
//
// By default, field names matching is case-insensitive. If you want to change this
// behavior, pass the option [json.MatchCaseInsensitiveNames] with a `false` value.
//
// If the type already matches, the input is returned directly.
func MustConvert[T any](data any, opts ...json.Options) T {
	res, err := Convert[T](data, opts...)
	if err != nil {
		panic(err)
	}
	return res
}

// Copy deep-copy a DTO's non-zero fields to the given model. The model is updated in-place and returned.
// Field names are matched in a case sensitive way.
// If you need to copy a zero-value (empty string, `false`, 0, etc) into the destination model, your DTO
// can take advantage of [Undefined].
// Panics if an error occurs.
func Copy[T, D any](model *T, dto D) *T {
	err := copier.CopyWithOption(model, dto, copier.Option{IgnoreEmpty: true, DeepCopy: true, CaseSensitive: true})
	if err != nil {
		panic(errwrap.NewSkip(err, 3))
	}
	return model
}
