package auth

import (
	"log/slog"
	"strings"

	"github.com/samber/lo"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/slogx"
)

// Scheme semantic authentication scheme as defined by https://www.iana.org/assignments/http-authschemes.
//
// For custom mechanisms outside of RFC 9110 challenge-response framework, such as cookies, it
// is acceptable to use a scheme that is not part of the list linked above.
type Scheme string

const (
	SchemeBearer       Scheme = "Bearer"
	SchemeBasic        Scheme = "Basic"
	SchemeConcealed    Scheme = "Concealed"
	SchemeDigest       Scheme = "Digest"
	SchemeDPoP         Scheme = "DPoP"
	SchemeGNAP         Scheme = "GNAP"
	SchemeHOBA         Scheme = "HOBA"
	SchemeMutual       Scheme = "Mutual"
	SchemeNegotiate    Scheme = "Negotiate"
	SchemeOAuth        Scheme = "OAuth"
	SchemePrivateToken Scheme = "PrivateToken"
	SchemeSCRAM1       Scheme = "SCRAM-SHA-1"
	SchemeSCRAM256     Scheme = "SCRAM-SHA-256"
	SchemeVapid        Scheme = "vapid"
	// SchemeCookie non-standard authentication scheme
	SchemeCookie Scheme = "Cookie"
)

// AuthenticateHeaderParam header parameter in the form `name="value"`, used
// to generate the WWW-Authenticate header in case of failed authentication.
type AuthenticateHeaderParam struct {
	Name string
	// Value must be ASCII only.
	Value string
}

func (p AuthenticateHeaderParam) Len() int {
	return len(p.Name) + len(p.Value) + 3 // 3 because of =""
}

// UnauthorizedError is an extension of [goyave.UnauthorizedError]. It provides additional information
// as to why the authentication failed and is used by the authentication middleware to generate the
// WWW-Authenticate header.
type UnauthorizedError struct {
	goyave.UnauthorizedError
	Scheme Scheme
	Params []AuthenticateHeaderParam
}

// NewUnauthorizedError returns a new [UnauthorizedError].
//
// The message must be a localized string. It is meant to be displayed to end-users.
func NewUnauthorizedError(scheme Scheme, message string, params ...AuthenticateHeaderParam) *UnauthorizedError {
	return &UnauthorizedError{
		UnauthorizedError: *goyave.Unauthorized(message),
		Scheme:            scheme,
		Params:            params,
	}
}

// ToChallengeString convert the error into a challenge string for the WWW-Authenticate header.
func (e UnauthorizedError) ToChallengeString(realm string) string {
	paramsLen := lo.SumBy(e.Params, func(p AuthenticateHeaderParam) int { return p.Len() })

	var b strings.Builder
	b.Grow(len(e.Scheme) +
		len(realm) + 9 + // ` realm=""`
		paramsLen +
		(len(e.Params) * 2), // `, ` between each param
	)
	_, _ = b.WriteString(string(e.Scheme))

	_, _ = b.WriteString(` realm="`)
	_, _ = b.WriteString(realm)
	_, _ = b.WriteRune('"')

	for _, p := range e.Params {
		_, _ = b.WriteString(", ")
		_, _ = b.WriteString(p.Name)
		_, _ = b.WriteString(`="`)
		_, _ = b.WriteString(p.Value)
		_, _ = b.WriteRune('"')
	}

	return b.String()
}

func (e *UnauthorizedError) Unwrap() error {
	return &e.UnauthorizedError
}

func (e *UnauthorizedError) LogValue() slog.Value {
	group := slog.GroupValue(
		slog.String("Scheme", string(e.Scheme)),
		slog.Any("Params", slogx.StructValue(e.Params)),
	)
	return group
}

var _ goyave.ClientError = (*UnauthorizedError)(nil)
