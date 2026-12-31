package auth

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"goyave.dev/goyave/v6"
)

func TestAuthenticateHeaderParam(t *testing.T) {
	p := AuthenticateHeaderParam{
		Name:  "abc",
		Value: "defgh",
	}
	assert.Equal(t, 11, p.Len())
}

func TestUnauthorizedError(t *testing.T) {
	t.Run("ToChallengeString", func(t *testing.T) {
		cases := []struct {
			desc  string
			err   func() *UnauthorizedError
			realm string
			want  string
		}{
			{
				desc: "basic",
				err: func() *UnauthorizedError {
					return NewUnauthorizedError(SchemeBasic, "wrong password", headerParamCharset)
				},
				realm: "custom_realm",
				want:  `Basic realm="custom_realm", charset="UTF-8"`,
			},
			{
				desc: "empty_realm", // We expect the realm parameter to be there, it's required
				err: func() *UnauthorizedError {
					return NewUnauthorizedError(SchemeBasic, "wrong password", headerParamCharset)
				},
				realm: "",
				want:  `Basic realm="", charset="UTF-8"`,
			},
			{
				desc: "bearer",
				err: func() *UnauthorizedError {
					return NewUnauthorizedError(SchemeBearer, "invalid token", headerParamErrorInvalidToken, AuthenticateHeaderParam{Name: "error_description", Value: "description"})
				},
				realm: "custom_realm",
				want:  `Bearer realm="custom_realm", error="invalid_token", error_description="description"`,
			},
		}

		for _, c := range cases {
			t.Run(c.desc, func(t *testing.T) {
				err := c.err()
				assert.Equal(t, c.want, err.ToChallengeString(c.realm))
			})
		}
	})

	t.Run("Unwrap", func(t *testing.T) {
		e := NewUnauthorizedError(SchemeBearer, "message")
		underlying, ok := errors.AsType[*goyave.UnauthorizedError](e)
		require.True(t, ok)
		assert.Equal(t, &e.UnauthorizedError, underlying)
	})

	t.Run("LogValue", func(t *testing.T) {
		e := NewUnauthorizedError(SchemeBasic, "message", headerParamCharset)
		v := e.LogValue()

		want := slog.GroupValue(
			slog.String("Scheme", string(e.Scheme)),
			slog.GroupAttrs("Params",
				slog.GroupAttrs("0",
					slog.String("Name", headerParamCharset.Name),
					slog.String("Value", headerParamCharset.Value),
				),
			),
		)

		assert.Equal(t, want, v)
	})
}

func BenchmarkToChallengeString(b *testing.B) {
	b.ReportAllocs() // Expect 1 alloc only
	for b.Loop() {
		err := NewUnauthorizedError(SchemeBearer, "invalid token", headerParamErrorInvalidToken, AuthenticateHeaderParam{Name: "error_description", Value: "description"})
		_ = err.ToChallengeString("custom_realm")
	}
}
