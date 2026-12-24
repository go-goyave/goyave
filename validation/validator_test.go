package validation

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"goyave.dev/goyave/v6/lang"
	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/fsutil"
	"goyave.dev/goyave/v6/util/fsutil/osfs"
	"goyave.dev/goyave/v6/util/walk"
)

type extraKey struct{}

type testValidator struct {
	placeholders func(ctx *Context) []string
	validateFunc func(v Validator, ctx *Context) bool
	BaseValidator
	isType          bool
	isTypeDependent bool
}

func (v *testValidator) Validate(ctx *Context) bool {
	return v.validateFunc(v, ctx)
}

func (v *testValidator) IsTypeDependent() bool {
	return v.isTypeDependent
}

func (v *testValidator) IsType() bool {
	return v.isType
}

func (v *testValidator) MessagePlaceholders(ctx *Context) []string {
	if v.placeholders != nil {
		return v.placeholders(ctx)
	}
	return []string{}
}

func (v *testValidator) Name() string {
	return "test_validator"
}

func TestContext(t *testing.T) {
	t.Run("Errors", func(t *testing.T) {
		c := &Context{}
		c.AddError(fmt.Errorf("err1"), fmt.Errorf("err2"), fmt.Errorf("err3"))
		assert.Len(t, c.errors, 3)
		for i, e := range c.Errors() {
			err, ok := e.(*errwrap.Error)
			if assert.True(t, ok) {
				assert.Equal(t, []error{fmt.Errorf("err%d", i+1)}, err.Unwrap())
			}
		}
	})

	t.Run("AddArrayElementValidationErrors", func(t *testing.T) {
		c := &Context{}
		c.AddArrayElementValidationErrors(1, 2, 3)
		assert.Equal(t, []int{1, 2, 3}, c.arrayElementErrors)
	})
}

func TestGetFieldName(t *testing.T) {
	language := lang.New().GetDefault()

	cases := []struct {
		path *walk.Path
		desc string
		want string
	}{
		{desc: "CurrentElement", path: walk.MustParse(""), want: "body"},
		{desc: "untranslated_property", path: walk.MustParse("property"), want: "property"},
		{desc: "untranslated_object.property", path: walk.MustParse("object.property"), want: "property"},
		{desc: "untranslated_array[]", path: walk.MustParse("array[]"), want: "array"},
		{desc: "translated_email", path: walk.MustParse("email"), want: "email address"},
		{desc: "translated_object.email", path: walk.MustParse("object.email"), want: "email address"},
		{desc: "translated_email[]", path: walk.MustParse("email[]"), want: "email address"},
		{desc: `prop\\er\.ty`, path: walk.MustParse(`prop\\er\.ty`), want: `prop\er.ty`},
		{desc: `untranslated_object.prop\\er\.ty`, path: walk.MustParse(`object.prop\\er\.ty`), want: `prop\er.ty`},
		{desc: `escaped_array\[]`, path: walk.MustParse(`escaped_array\[]`), want: "escaped_array"},
		{desc: `\.`, path: walk.MustParse(`\.`), want: "."},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			assert.Equal(t, c.want, GetFieldName(language, c.path))
		})
	}
}

func TestGetFieldType(t *testing.T) {
	cases := []struct {
		desc  string
		value any
		want  string
	}{
		{desc: "numeric_int", value: 1, want: FieldTypeNumeric},
		{desc: "numeric_int8", value: int8(1), want: FieldTypeNumeric},
		{desc: "numeric_int16", value: int16(1), want: FieldTypeNumeric},
		{desc: "numeric_int32", value: int32(1), want: FieldTypeNumeric},
		{desc: "numeric_int64", value: int64(1), want: FieldTypeNumeric},
		{desc: "numeric_uint", value: uint(1), want: FieldTypeNumeric},
		{desc: "numeric_uint8", value: uint8(1), want: FieldTypeNumeric},
		{desc: "numeric_uint16", value: uint16(1), want: FieldTypeNumeric},
		{desc: "numeric_uint32", value: uint32(1), want: FieldTypeNumeric},
		{desc: "numeric_uint64", value: uint64(1), want: FieldTypeNumeric},
		{desc: "numeric_float32", value: float32(1), want: FieldTypeNumeric},
		{desc: "numeric_float64", value: float64(1), want: FieldTypeNumeric},
		{desc: "string", value: "", want: FieldTypeString},
		{desc: "bool", value: true, want: FieldTypeBool},
		{desc: "slice_int", value: []int{}, want: FieldTypeArray},
		{desc: "slice_string", value: []string{}, want: FieldTypeArray},
		{desc: "slice_file", value: []fsutil.File{}, want: FieldTypeFile},
		{desc: "object", value: map[string]any{}, want: FieldTypeObject},
		{desc: "unsupported", value: struct{}{}, want: FieldTypeUnsupported},
		{desc: "unsupported_uintptr", value: uintptr(1), want: FieldTypeUnsupported},
		{desc: "unsupported_complex64", value: complex64(1), want: FieldTypeUnsupported},
		{desc: "unsupported_complex128", value: complex128(1), want: FieldTypeUnsupported},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			assert.Equal(t, c.want, GetFieldType(c.value))
		})
	}
}

func TestValidateExtraNotNil(t *testing.T) {
	options := &Options{
		Data: nil,
		Lang: lang.New().GetDefault(),
		Rules: RuleSet{
			{Path: CurrentElement, Rules: List{Required()}},
		},
	}
	vErrs, errs := Validate(options)
	require.NotNil(t, vErrs) // The body is required
	require.Empty(t, errs)
	assert.NotNil(t, options.Extra)
}

func TestValidate(t *testing.T) {
	testLang := lang.New()
	require.NoError(t, testLang.Load(osfs.New("."), "en-US", "../resources/lang/en-US"))

	cases := []struct {
		desc                 string
		wantData             any
		options              *Options
		wantValidationErrors *Errors
		wantErrors           []error
	}{
		{
			desc: "nil_data",
			options: &Options{
				Data: nil,
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required()}},
					{Path: "property", Rules: List{Required()}},
				},
			},
			wantValidationErrors: &Errors{
				Errors: []string{"The body is required."},
				// No field errors, they are skipped because parent is absent
			},
			wantErrors: nil,
		},
		{
			desc: "context",
			options: &Options{
				Data:  map[string]any{"property": "value"},
				Extra: map[any]any{extraKey{}: "value"},
				Lang:  testLang.GetLanguage("en-US"),
				Rules: RuleSet{
					{Path: "property", Rules: List{&testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							// Context content
							assert.Equal(t, map[any]any{extraKey{}: "value"}, ctx.Extra)
							assert.Equal(t, map[string]any{"property": "value"}, ctx.Data)
							assert.Equal(t, "value", ctx.Value)
							assert.Equal(t, map[string]any{"property": "value"}, ctx.Parent)
							assert.Equal(t, "property", ctx.Name)
							assert.NotNil(t, ctx.Field) // Content of the field is tested by RuleSet
							assert.False(t, ctx.Now.IsZero())
							assert.False(t, ctx.Invalid)
							assert.True(t, ctx.Found)
							assert.Equal(t, walk.MustParse("property"), ctx.Path())
							assert.Equal(t, testLang.GetLanguage("en-US"), ctx.Lang)
							return true
						},
					}}},
				},
			},
		},
		{
			desc: "now_option_set",
			options: &Options{
				Now: lo.Must(time.Parse(time.RFC3339, "2023-06-28T00:00:00Z")),
				Rules: RuleSet{
					{Path: "property", Rules: List{&testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							assert.Equal(t, lo.Must(time.Parse(time.RFC3339, "2023-06-28T00:00:00Z")), ctx.Now)
							return true
						},
					}}},
				},
			},
		},
		{
			desc: "absent_parent_not_found",
			options: &Options{
				Data: map[string]any{"property": "value"},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required()}},
					{Path: "object", Rules: List{Required(),
						&testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.False(t, ctx.Found)
								return true
							},
						},
					}},
					{Path: "object.property", Rules: List{Required()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"object": &Errors{
						Errors: []string{"The object is required."},
					},
					// object.property is skipped because parent "object" not found
				},
			},
			wantErrors: nil,
		},
		{
			desc: "absent_not_required",
			options: &Options{
				Data: map[string]any{"property": "value"},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required()}},
					{Path: "object", Rules: List{Object(),
						&testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.False(t, ctx.Found)
								return true
							},
						},
					}},
					{Path: "object.property", Rules: List{Required()}},
				},
			},
		},
		{
			desc: "absent_required_if",
			options: &Options{
				Data:  map[string]any{"property": "value", "object": map[string]any{}},
				Lang:  lang.New().GetDefault(),
				Extra: map[any]any{extraKey{}: "value"},
				Rules: RuleSet{
					{Path: "property", Rules: List{Required()}},
					{Path: "object", Rules: List{Object()}},
					{Path: "object.property", Rules: List{RequiredIf(func(ctx *Context) bool {
						// Test the contents of the Context given to the RequiredIf validator
						// is correctly set both in isAbsent and when executing the validator
						t := ctx.Context.Value(testCtxKey{}).(*testing.T)
						assert.Equal(t, map[any]any{extraKey{}: "value"}, ctx.Extra)
						assert.Equal(t, map[string]any{"property": "value", "object": map[string]any{}}, ctx.Data)
						assert.Nil(t, ctx.Value)
						assert.Equal(t, map[string]any{}, ctx.Parent)
						assert.Equal(t, "property", ctx.Name)
						assert.NotNil(t, ctx.Field) // Content of the field is tested by RuleSet
						assert.False(t, ctx.Now.IsZero())
						assert.False(t, ctx.Invalid)
						assert.False(t, ctx.Found)
						assert.Equal(t, walk.MustParse("object.property"), ctx.Path())
						return true
					})}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"object": &Errors{
						Fields: FieldsErrors{
							"property": {
								Errors: []string{"The property is required."},
							},
						},
					},
				},
			},
		},
		{
			desc: "root_absent_not_required",
			options: &Options{
				Data: nil,
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Object()}},
					{Path: "property", Rules: List{Required()}},
				},
			},
		},
		{
			desc: "root_absent_required",
			options: &Options{
				Data: nil,
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Object(),
						&testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.False(t, ctx.Found)
								return true
							},
						},
					}},
					{Path: "property", Rules: List{Required()}},
				},
			},
			wantValidationErrors: &Errors{
				Errors: []string{"The body is required.", "The body must be an object."},
			},
		},
		{
			desc: "root_nullable",
			options: &Options{
				Data: nil,
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Nullable(), Object()}},
					{Path: "property", Rules: List{Required()}},
				},
			},
		},
		{
			desc: "absent_nullable_not_required",
			options: &Options{
				Data: map[string]any{},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{String(),
						&testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.False(t, ctx.Found)
								return true
							},
						},
						Nullable(),
					}},
				},
			},
		},
		{
			desc: "absent_nullable_required",
			options: &Options{
				Data: map[string]any{},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), String(), Nullable()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{
						Errors: []string{"The property is required.", "The property must be a string."},
					},
				},
			},
		},
		{
			desc: "nil_delete_from_parent",
			options: &Options{
				Data: map[string]any{"property": nil},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), String(),
						&testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.False(t, ctx.Found)
								return true
							},
						},
					}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{
						Errors: []string{"The property is required.", "The property must be a string."},
					},
				},
			},
			wantData: map[string]any{},
		},
		{
			desc: "nil_delete_from_parent_not_validated",
			options: &Options{
				Data: map[string]any{"property": nil},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{String()}},
				},
			},
			wantData: map[string]any{},
		},
		{
			desc: "nil_nullable_dont_delete_from_parent",
			options: &Options{
				Data: map[string]any{"property": nil},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), Nullable()}},
				},
			},
			wantData: map[string]any{"property": nil},
		},
		{
			desc: "root_array",
			options: &Options{
				Data: []any{"a", "b", "c"},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Array()}},
					{Path: "[]", Rules: List{String()}},
				},
			},
			wantData: []string{"a", "b", "c"},
		},
		{
			desc: "root_object_array",
			options: &Options{
				Data: []any{map[string]any{"value": "a"}, map[string]any{"value": "b"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Array()}},
					{Path: "[]", Rules: List{Object()}},
					{Path: "[].value", Rules: List{Required(), String()}},
				},
			},
			wantData: []map[string]any{{"value": "a"}, {"value": "b"}},
		},
		{
			desc: "root_object_array_with_error",
			options: &Options{
				Data: []any{map[string]any{"value": "a"}, map[string]any{"value": "b"}, "c"},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Array()}},
					{Path: "[]", Rules: List{Object()}},
					{Path: "[].value", Rules: List{Required(), String()}},
				},
			},
			wantValidationErrors: &Errors{
				Elements: ArrayErrors{
					2: &Errors{
						Errors: []string{"The body elements must be objects."},
					},
				},
			},
		},
		{
			desc: "root_object_array_with_deep_error",
			options: &Options{
				Data: []any{map[string]any{"value": "a"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Array()}},
					{Path: "[]", Rules: List{Object()}},
					{Path: "[].value", Rules: List{Required(), Object()}},
				},
			},
			wantValidationErrors: &Errors{
				Elements: ArrayErrors{
					0: &Errors{
						Fields: FieldsErrors{
							"value": &Errors{
								Errors: []string{"The value must be an object."},
							},
						},
					},
				},
			},
		},
		{
			desc: "root_n_array",
			options: &Options{
				Data: [][]any{{"a", "b"}, {"c", ""}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Array()}},
					{Path: "[]", Rules: List{Array()}},
					{Path: "[][]", Rules: List{String()}},
				},
			},
			wantData: [][]string{{"a", "b"}, {"c", ""}},
		},
		{
			desc: "root_string",
			options: &Options{
				Data: "foobar",
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), String()}},
				},
			},
			wantData: "foobar",
		},
		{
			desc: "root_number",
			options: &Options{
				Data: "123",
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Int()}},
				},
			},
			wantData: 123,
		},
		{
			desc: "composition_context_data", // We expect the ctx.Data to be the data relative to the composed RuleSet (prefixDepth)
			options: &Options{
				Data: map[string]any{"object": map[string]any{"property": "value"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "object", Rules: RuleSet{
						{Path: CurrentElement, Rules: List{Required(), Object()}},
						{Path: "property", Rules: List{Required(), String(), &testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.Equal(t, map[string]any{"property": "value"}, ctx.Data)
								return true
							},
						}}},
					}},
				},
			},
		},
		{
			desc: "composition_context_data_array",
			options: &Options{
				Data: map[string]any{"composedArray": [][]string{{"a"}}, "array": [][]string{{"b"}}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "composedArray", Rules: RuleSet{
						{Path: CurrentElement, Rules: List{Required(), Array(), &testValidator{
							validateFunc: func(_ Validator, ctx *Context) bool {
								assert.Equal(t, [][]string{{"a"}}, ctx.Data)
								return true
							},
						}}},
						{Path: "[]", Rules: RuleSet{
							{Path: CurrentElement, Rules: List{Required(), Array(), &testValidator{
								validateFunc: func(_ Validator, ctx *Context) bool {
									assert.Equal(t, []string{"a"}, ctx.Data)
									return true
								},
							}}},
							{Path: "[]", Rules: RuleSet{
								{Path: CurrentElement, Rules: List{Required(), String(), &testValidator{
									validateFunc: func(_ Validator, ctx *Context) bool {
										assert.Equal(t, "a", ctx.Data)
										return true
									},
								}}},
							}},
						}},
					}},
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Required(), Array()}},
					{Path: "array[][]", Rules: List{Required(), String(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							assert.Equal(t, map[string]any{"composedArray": [][]string{{"a"}}, "array": [][]string{{"b"}}}, ctx.Data)
							return true
						},
					}}},
				},
			},
			wantData: map[string]any{"composedArray": [][]string{{"a"}}, "array": [][]string{{"b"}}},
		},
		{
			desc: "non-nullable_nil_array_element",
			options: &Options{
				Data: map[string]any{"array": []any{"a", nil, "b"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Required()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Elements: ArrayErrors{
							1: &Errors{Errors: []string{"The array elements are required."}},
						},
					},
				},
			},
		},
		{
			desc: "nil_array_element",
			options: &Options{
				Data: map[string]any{"array": []any{"a", nil, "b"}, "nullableArray": []any{"a", nil, "b"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Required()}},
					{Path: "nullableArray", Rules: List{Required(), Array()}},
					{Path: "nullableArray[]", Rules: List{Nullable()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Elements: ArrayErrors{
							1: &Errors{Errors: []string{"The array elements are required."}},
						},
					},
				},
			},
		},
		{
			desc: "single_value_array_conversion",
			options: &Options{
				Data:                     map[string]any{"singleValueArray": "a", "array": []string{"b", "c"}, "escapedArray[]": "[]"},
				ConvertSingleValueArrays: true,
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{String()}},
					{Path: "singleValueArray", Rules: List{Required(), Array()}},
					{Path: "singleValueArray[]", Rules: List{String()}},
					{Path: `escapedArray\[\]`, Rules: List{Array()}},
					{Path: `escapedArray\[\][]`, Rules: List{String()}},
				},
			},
			wantData: map[string]any{"singleValueArray": []string{"a"}, "array": []string{"b", "c"}, "escapedArray[]": []string{"[]"}},
		},
		{
			desc: "single_value_nil_array_conversion",
			options: &Options{
				Data:                     map[string]any{"singleValueArray": nil},
				ConvertSingleValueArrays: true,
				Rules: RuleSet{
					{Path: "singleValueArray", Rules: List{Array()}},
					{Path: "singleValueArray[]", Rules: List{String()}},
				},
			},
			wantData: map[string]any{},
		},
		{
			desc: "single_value_nullable_nil_array_conversion",
			options: &Options{
				Data:                     map[string]any{"singleValueArray": nil},
				ConvertSingleValueArrays: true,
				Rules: RuleSet{
					{Path: "singleValueArray", Rules: List{Nullable(), Array()}},
					{Path: "singleValueArray[]", Rules: List{String()}},
				},
			},
			wantData: map[string]any{"singleValueArray": nil},
		},
		{
			desc: "errors",
			options: &Options{
				Data: map[string]any{"property": "a"},
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							ctx.AddError(fmt.Errorf("test error 1"), fmt.Errorf("test error 2"))
							return true
						},
					}}},
				},
			},
			wantErrors: []error{fmt.Errorf("test error 1"), fmt.Errorf("test error 2")},
		},
		{
			desc: "validation_errors",
			options: &Options{
				Data: map[string]any{"property": "a", "object": map[string]any{"property": "c"}, "array": []any{"d"}, "narray": []any{[]any{1, "e", 3}}, "number": 0},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), Int()}},
					{Path: "number", Rules: List{Required(), Int(), Between(1, 4)}},
					{Path: "missing", Rules: List{Required(), String()}},
					{Path: "object", Rules: List{Required(), Object()}},
					{Path: "object.property", Rules: List{Required(), Int()}},
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Int()}},
					{Path: "narray", Rules: List{Required(), Array()}},
					{Path: "narray[]", Rules: List{Required(), Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{Errors: []string{"The property must be an integer."}},
					"number":   &Errors{Errors: []string{"The number must be between 1 and 4."}},
					"missing":  &Errors{Errors: []string{"The missing is required.", "The missing must be a string."}},
					"object": &Errors{
						Fields: FieldsErrors{
							"property": &Errors{Errors: []string{"The property must be an integer."}},
						},
					},
					"array": &Errors{
						Elements: ArrayErrors{
							0: &Errors{Errors: []string{"The array elements must be integers."}},
						},
					},
					"narray": &Errors{
						Elements: ArrayErrors{
							0: &Errors{
								Elements: ArrayErrors{
									1: &Errors{Errors: []string{"The narray elements must be integers."}},
								},
							},
						},
					},
				},
			},
		},
		{
			desc: "added_errors",
			options: &Options{
				Data: map[string]any{},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{&addErrorValidator{
						addedValidationErrors: []AddedValidationError[string]{
							{Path: walk.MustParse("property"), Error: "added error"},
							{Path: walk.MustParse("object.addedProp"), Error: "added error"},
							{Path: &walk.Path{Type: walk.PathTypeArray, Name: new("array"), Index: new(3), Next: &walk.Path{Type: walk.PathTypeElement}}, Error: "added error"},
							{Path: &walk.Path{Type: walk.PathTypeArray, Name: new("narray"), Index: new(0), Next: &walk.Path{Type: walk.PathTypeArray, Index: new(3), Next: &walk.Path{Type: walk.PathTypeElement}}}, Error: "added error"},
						},
						returnValue: true,
					}}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{Errors: []string{"added error"}},
					"object": &Errors{
						Fields: FieldsErrors{
							"addedProp": &Errors{Errors: []string{"added error"}},
						},
					},
					"array": &Errors{
						Elements: ArrayErrors{
							3: &Errors{Errors: []string{"added error"}},
						},
					},
					"narray": &Errors{
						Elements: ArrayErrors{
							0: &Errors{
								Elements: ArrayErrors{
									3: &Errors{Errors: []string{"added error"}},
								},
							},
						},
					},
				},
			},
		},
		{
			desc: "added_errors_invalid", // Regression test: added errors for validators that returned false were wrongfully discarded
			options: &Options{
				Data: map[string]any{},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{&addErrorValidator{
						addedValidationErrors: []AddedValidationError[string]{
							{Path: walk.MustParse("property"), Error: "added error"},
							{Path: walk.MustParse("object.addedProp"), Error: "added error"},
							{Path: &walk.Path{Type: walk.PathTypeArray, Name: new("array"), Index: new(3), Next: &walk.Path{Type: walk.PathTypeElement}}, Error: "added error"},
							{Path: &walk.Path{Type: walk.PathTypeArray, Name: new("narray"), Index: new(0), Next: &walk.Path{Type: walk.PathTypeArray, Index: new(3), Next: &walk.Path{Type: walk.PathTypeElement}}}, Error: "added error"},
						},
						returnValue: false,
					}}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{Errors: []string{"added error"}},
					"object": &Errors{
						Fields: FieldsErrors{
							"addedProp": &Errors{Errors: []string{"added error"}},
						},
					},
					"array": &Errors{
						Elements: ArrayErrors{
							3: &Errors{Errors: []string{"added error"}},
						},
					},
					"narray": &Errors{
						Elements: ArrayErrors{
							0: &Errors{
								Elements: ArrayErrors{
									3: &Errors{Errors: []string{"added error"}},
								},
							},
						},
					},
				},
				Errors: []string{"validation.rules.addErrorValidator"},
			},
		},
		{
			desc: "merge_errors",
			options: &Options{
				Data: map[string]any{"property": "a", "object": map[string]any{"property": "c"}, "array": []any{"d"}, "narray": []any{[]any{1, "e", 3}}, "number": 0},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), Int()}},
					{Path: "number", Rules: List{Required(), Int(), Between(1, 4)}},
					{Path: "missing", Rules: List{Required(), String()}},
					{Path: "object", Rules: List{Required(), Object()}},
					{Path: "object.property", Rules: List{Required(), Int()}},
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Int()}},
					{Path: "narray", Rules: List{Required(), Array()}},
					{Path: "narray[]", Rules: List{Required(), Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
					{Path: CurrentElement, Rules: List{&addErrorsValidator{
						addedValidationErrors: []AddedValidationError[*Errors]{
							{Path: walk.MustParse("object"), Error: &Errors{
								Fields: FieldsErrors{
									"mergeProp": &Errors{
										Errors: []string{"merge err"},
									},
								},
								Elements: ArrayErrors{
									5: &Errors{
										Errors: []string{"merge err"},
									},
								},
								Errors: []string{"merge err"},
							}},
							{
								Path: &walk.Path{
									Type:  walk.PathTypeArray,
									Name:  new("array"),
									Index: new(0),
									Next:  &walk.Path{Type: walk.PathTypeElement},
								},
								Error: &Errors{
									Errors: []string{"merge err"},
								},
							},
							{
								Path: &walk.Path{
									Type:  walk.PathTypeArray,
									Name:  new("narray"),
									Index: new(0),
									Next: &walk.Path{
										Type:  walk.PathTypeArray,
										Index: new(2),
										Next:  &walk.Path{Type: walk.PathTypeElement},
									},
								},
								Error: &Errors{
									Errors: []string{"merge err"},
								},
							},
						},
						returnValue: true,
					}}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{Errors: []string{"The property must be an integer."}},
					"number":   &Errors{Errors: []string{"The number must be between 1 and 4."}},
					"missing":  &Errors{Errors: []string{"The missing is required.", "The missing must be a string."}},
					"object": &Errors{
						Fields: FieldsErrors{
							"property":  &Errors{Errors: []string{"The property must be an integer."}},
							"mergeProp": &Errors{Errors: []string{"merge err"}},
						},
						Elements: ArrayErrors{
							5: &Errors{Errors: []string{"merge err"}},
						},
						Errors: []string{"merge err"},
					},
					"array": &Errors{
						Elements: ArrayErrors{
							0: &Errors{Errors: []string{"The array elements must be integers.", "merge err"}},
						},
					},
					"narray": &Errors{
						Elements: ArrayErrors{
							0: &Errors{
								Elements: ArrayErrors{
									1: &Errors{Errors: []string{"The narray elements must be integers."}},
									2: &Errors{Errors: []string{"merge err"}},
								},
							},
						},
					},
				},
			},
		},
		{
			desc: "merge_errors_invalid", // Regression test: added errors for validators that returned false were wrongfully discarded
			options: &Options{
				Data: map[string]any{"property": "a", "object": map[string]any{"property": "c"}, "array": []any{"d"}, "narray": []any{[]any{1, "e", 3}}, "number": 0},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), Int()}},
					{Path: "number", Rules: List{Required(), Int(), Between(1, 4)}},
					{Path: "missing", Rules: List{Required(), String()}},
					{Path: "object", Rules: List{Required(), Object()}},
					{Path: "object.property", Rules: List{Required(), Int()}},
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Int()}},
					{Path: "narray", Rules: List{Required(), Array()}},
					{Path: "narray[]", Rules: List{Required(), Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
					{Path: CurrentElement, Rules: List{&addErrorsValidator{
						addedValidationErrors: []AddedValidationError[*Errors]{
							{Path: walk.MustParse("object"), Error: &Errors{
								Fields: FieldsErrors{
									"mergeProp": &Errors{
										Errors: []string{"merge err"},
									},
								},
								Elements: ArrayErrors{
									5: &Errors{
										Errors: []string{"merge err"},
									},
								},
								Errors: []string{"merge err"},
							}},
							{
								Path: &walk.Path{
									Type:  walk.PathTypeArray,
									Name:  new("array"),
									Index: new(0),
									Next:  &walk.Path{Type: walk.PathTypeElement},
								},
								Error: &Errors{
									Errors: []string{"merge err"},
								},
							},
							{
								Path: &walk.Path{
									Type:  walk.PathTypeArray,
									Name:  new("narray"),
									Index: new(0),
									Next: &walk.Path{
										Type:  walk.PathTypeArray,
										Index: new(2),
										Next:  &walk.Path{Type: walk.PathTypeElement},
									},
								},
								Error: &Errors{
									Errors: []string{"merge err"},
								},
							},
						},
						returnValue: false,
					}}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{Errors: []string{"The property must be an integer."}},
					"number":   &Errors{Errors: []string{"The number must be between 1 and 4."}},
					"missing":  &Errors{Errors: []string{"The missing is required.", "The missing must be a string."}},
					"object": &Errors{
						Fields: FieldsErrors{
							"property":  &Errors{Errors: []string{"The property must be an integer."}},
							"mergeProp": &Errors{Errors: []string{"merge err"}},
						},
						Elements: ArrayErrors{
							5: &Errors{Errors: []string{"merge err"}},
						},
						Errors: []string{"merge err"},
					},
					"array": &Errors{
						Elements: ArrayErrors{
							0: &Errors{Errors: []string{"The array elements must be integers.", "merge err"}},
						},
					},
					"narray": &Errors{
						Elements: ArrayErrors{
							0: &Errors{
								Elements: ArrayErrors{
									1: &Errors{Errors: []string{"The narray elements must be integers."}},
									2: &Errors{Errors: []string{"merge err"}},
								},
							},
						},
					},
				},
				Errors: []string{"validation.rules.addErrorsValidator"},
			},
		},
		{
			desc: "array_elements_validation_errors",
			options: &Options{
				Data: map[string]any{"array": []any{"d", "e", "f"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							ctx.AddArrayElementValidationErrors(2, 3)
							return true
						},
					}}},
					{Path: "array[]", Rules: List{String()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Elements: ArrayErrors{
							2: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
							3: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
						},
					},
				},
			},
		},
		{
			desc: "array_elements_validation_errors_invalid", // Regression test: added errors for validators that returned false were wrongfully discarded
			options: &Options{
				Data: map[string]any{"array": []any{"d", "e", "f"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							ctx.AddArrayElementValidationErrors(2, 3)
							return false
						},
					}}},
					{Path: "array[]", Rules: List{String()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Elements: ArrayErrors{
							2: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
							3: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
						},
						Errors: []string{"validation.rules.test_validator"},
					},
				},
			},
		},
		{
			desc: "root_array_elements_validation_errors",
			options: &Options{
				Data: []any{"d", "e", "f"},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: CurrentElement, Rules: List{Required(), Array(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							ctx.AddArrayElementValidationErrors(2, 3)
							return true
						},
					}}},
					{Path: "[]", Rules: List{String()}},
				},
			},
			wantValidationErrors: &Errors{
				Elements: ArrayErrors{
					2: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
					3: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
				},
			},
		},
		{
			desc: "nested_array_elements_validation_errors",
			options: &Options{
				Data: map[string]any{"array": []any{map[string]any{"nested": []any{"d", "e", "f"}}}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Object()}},
					{Path: "array[].nested", Rules: List{Array(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							ctx.AddArrayElementValidationErrors(2, 3)
							return true
						},
					}}},
					{Path: "array[].nested[]", Rules: List{String()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Elements: ArrayErrors{
							0: {
								Fields: FieldsErrors{
									"nested": {
										Elements: ArrayErrors{
											2: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
											3: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
										},
									},
								},
							},
						},
					},
				},
			},
		},
		{
			desc: "two_dimensional_array_elements_validation_errors",
			options: &Options{
				Data: map[string]any{"array": [][]any{{"d", "e", "f"}}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Array(), &testValidator{
						validateFunc: func(_ Validator, ctx *Context) bool {
							ctx.AddArrayElementValidationErrors(2, 3)
							return true
						},
					}}},
					{Path: "array[][]", Rules: List{String()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Elements: ArrayErrors{
							0: {
								Elements: ArrayErrors{
									2: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
									3: &Errors{Errors: []string{"validation.rules.test_validator.element"}},
								},
							},
						},
					},
				},
			},
		},
		{
			desc: "type_conversion",
			options: &Options{
				Data: map[string]any{"property": "123", "object": map[string]any{"property": "456"}, "array": []any{"7"}, "narray": []any{[]any{1, "8", 3}}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "property", Rules: List{Required(), Int()}},
					{Path: "object", Rules: List{Required(), Object()}},
					{Path: "object.property", Rules: List{Required(), Int()}},
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Int()}},
					{Path: "narray", Rules: List{Required(), Array()}},
					{Path: "narray[]", Rules: List{Required(), Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
				},
			},
			wantData: map[string]any{"property": 123, "object": map[string]any{"property": 456}, "array": []int{7}, "narray": [][]int{{1, 8, 3}}},
		},
		{
			desc: "empty_array",
			options: &Options{
				Data: map[string]any{"narray": []any{}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "narray", Rules: List{Required(), Array()}},
					{Path: "narray[]", Rules: List{Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
				},
			},
			wantData: map[string]any{"narray": []any{}},
		},
		{
			desc: "empty_narray",
			options: &Options{
				Data: map[string]any{"narray": []any{[]any{}}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "narray", Rules: List{Required(), Array()}},
					{Path: "narray[]", Rules: List{Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
				},
			},
			wantData: map[string]any{"narray": [][]any{{}}},
		},
		{
			desc: "nil_array",
			options: &Options{
				Data: map[string]any{"narray": nil},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "narray", Rules: List{Required(), Nullable(), Array()}},
					{Path: "narray[]", Rules: List{Required(), Array()}},
					{Path: "narray[][]", Rules: List{Int()}},
				},
			},
			wantData: map[string]any{"narray": nil},
		},
		{
			desc: "type-dependent",
			options: &Options{
				Data: map[string]any{"guessString": "string", "guessNumeric": 1, "guessArray": []string{}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "string", Rules: List{Required(), String(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
					{Path: "integer", Rules: List{Required(), Int(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
					{Path: "float", Rules: List{Required(), Float64(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
					{Path: "array", Rules: List{Required(), Array(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
					{Path: "guessString", Rules: List{Required(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
					{Path: "guessNumeric", Rules: List{Required(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
					{Path: "guessArray", Rules: List{Required(), &testValidator{
						isTypeDependent: true,
						validateFunc: func(_ Validator, _ *Context) bool {
							return false
						},
					}}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"string":       &Errors{Errors: []string{"The string is required.", "The string must be a string.", "validation.rules.test_validator.string"}},
					"integer":      &Errors{Errors: []string{"The integer is required.", "The integer must be an integer.", "validation.rules.test_validator.numeric"}},
					"float":        &Errors{Errors: []string{"The float is required.", "The float must be numeric.", "validation.rules.test_validator.numeric"}},
					"array":        &Errors{Errors: []string{"The array is required.", "The array must be an array.", "validation.rules.test_validator.array"}},
					"guessString":  &Errors{Errors: []string{"validation.rules.test_validator.string"}},
					"guessNumeric": &Errors{Errors: []string{"validation.rules.test_validator.numeric"}},
					"guessArray":   &Errors{Errors: []string{"validation.rules.test_validator.array"}},
				},
			},
		},
		{
			desc: "expect_array_got_map",
			options: &Options{
				Data: map[string]any{"array": map[string]any{"key": "value"}},
				Lang: lang.New().GetDefault(),
				Rules: RuleSet{
					{Path: "array", Rules: List{Required(), Array()}},
					{Path: "array[]", Rules: List{Int()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"array": &Errors{
						Errors: []string{"The array must be an array."},
					},
				},
			},
		},
		{
			desc: "no_language_provided_in_options",
			options: &Options{
				Data: map[string]any{"property": nil},
				Rules: RuleSet{
					{Path: "property", Rules: List{Required()}},
				},
			},
			wantValidationErrors: &Errors{
				Fields: FieldsErrors{
					"property": &Errors{
						Errors: []string{"The property is required."}, // Translated message (using lang.Default)
					},
				},
			},
			wantData: map[string]any{},
		},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			c.options.Context = context.WithValue(t.Context(), testCtxKey{}, t)
			validationErrors, errs := Validate(c.options)
			assert.Equal(t, c.wantValidationErrors, validationErrors)
			assert.Len(t, errs, len(c.wantErrors))
			for i, e := range errs {
				err, ok := e.(*errwrap.Error)
				if assert.True(t, ok) {
					assert.Equal(t, []error{c.wantErrors[i]}, err.Unwrap())
				}
			}

			if c.wantData != nil {
				assert.Equal(t, c.wantData, c.options.Data)
			}
		})
	}
}

func TestAddedErrors(t *testing.T) {
	ctx := &Context{}
	expectAddedErrors := []AddedValidationError[string]{
		{Path: walk.MustParse("field1"), Error: "error"},
		{Path: walk.MustParse("field2"), Error: "error"},
	}
	expectArrayElementErrors := []int{4, 6}
	expectMergeErrors := []AddedValidationError[*Errors]{
		{Path: walk.MustParse("field1"), Error: &Errors{
			Fields: FieldsErrors{"field1": &Errors{Errors: []string{"error"}}},
		}},
		{Path: walk.MustParse("field2"), Error: &Errors{Errors: []string{"error"}}},
	}

	ctx.addedValidationErrors = expectAddedErrors
	ctx.arrayElementErrors = expectArrayElementErrors
	ctx.mergeErrors = expectMergeErrors

	assert.Equal(t, expectAddedErrors, ctx.AddedValidationError())
	assert.Equal(t, expectArrayElementErrors, ctx.ArrayElementErrors())
	assert.Equal(t, expectMergeErrors, ctx.AddedValidationErrors())
}

type addErrorValidator struct {
	BaseValidator
	addedValidationErrors []AddedValidationError[string]
	returnValue           bool
}

func (addErrorValidator) Name() string {
	return "addErrorValidator"
}

func (v addErrorValidator) Validate(ctx *Context) bool {
	for _, e := range v.addedValidationErrors {
		ctx.AddValidationError(e.Path, e.Error)
	}
	return v.returnValue
}

type addErrorsValidator struct {
	BaseValidator
	addedValidationErrors []AddedValidationError[*Errors]
	returnValue           bool
}

func (addErrorsValidator) Name() string {
	return "addErrorsValidator"
}

func (v addErrorsValidator) Validate(ctx *Context) bool {
	for _, e := range v.addedValidationErrors {
		ctx.AddValidationErrors(e.Path, e.Error)
	}
	return v.returnValue
}

func TestValidateWithContext(t *testing.T) {
	cases := []struct {
		ctx    context.Context
		expect func(*testing.T, context.Context) bool
		desc   string
	}{
		{
			desc: "default_background",
			ctx:  nil,
			expect: func(t *testing.T, ctx context.Context) bool {
				return assert.Equal(t, context.Background(), ctx)
			},
		},
		{
			desc: "custom",
			ctx:  context.WithValue(context.Background(), testCtxKey{}, "test-value"),
			expect: func(t *testing.T, ctx context.Context) bool {
				return assert.Equal(t, "test-value", ctx.Value(testCtxKey{}))
			},
		},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			opts := &Options{
				Data:    map[string]any{},
				Context: c.ctx,
				Rules: RuleSet{
					{
						Path:  CurrentElement,
						Rules: List{&ctxValidator{t: t, expect: c.expect}},
					},
				},
			}

			validationErrors, errs := Validate(opts)
			require.Nil(t, errs)
			require.Nil(t, validationErrors)
		})
	}
}

type testCtxKey struct{}

type ctxValidator struct {
	t      *testing.T
	expect func(*testing.T, context.Context) bool
	BaseValidator
}

func (ctxValidator) Name() string {
	return "ctxValidator"
}

func (v ctxValidator) Validate(ctx *Context) bool {
	return v.expect(v.t, ctx.Context)
}

func TestValidateMessageOverride(t *testing.T) {
	lang := lang.New()
	require.NoError(t, lang.Load(osfs.New("."), "en-US", "../resources/lang/en-US"))
	opts := &Options{
		Data: map[string]any{
			"field": "str",
		},
		Lang: lang.GetDefault(),
		Rules: RuleSet{
			{
				Path:  "field",
				Rules: List{WithMessage(Between(123, 456), "validation.rules.messageOverride")},
			},
		},
	}

	validationErrors, errs := Validate(opts)
	require.Nil(t, errs)

	want := &Errors{
		Fields: FieldsErrors{
			"field": {Errors: []string{"Custom error message: placeholders work: 'field', 123 - 456"}},
		},
	}
	assert.Equal(t, want, validationErrors)
}
