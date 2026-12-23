package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"goyave.dev/goyave/v6"
)

// MetaAuth the authentication middleware will only authenticate the user
// if this meta is present in the matched route or any of its parent and is equal to `true`.
type MetaAuth struct{}

const defaultRealm = "Authorization required"

// Authenticator is an object in charge of authenticating a client.
//
// The generic type should be a DTO and not be a pointer. The [goyave.Request.User]
// will use this type on successful authentication.
type Authenticator[T any] interface {
	// Authenticate fetch the user corresponding to the credentials
	// found in the given request and returns it.
	// If no user can be authenticated, returns the [goyave.ClientError] detailing why the
	// authentication failed.
	//
	// Any returned error that doesn't implement [goyave.ClientError] will be considered
	// as a system error and result in a 500 response.
	// Errors caused by missing or invalid credentials should be of type [goyave.UnauthorizedError].
	// [goyave.ClientError] don't need to be wrapped using [errwrap.New] since they're not internal errors.
	Authenticate(request *goyave.Request) (*T, error)
}

// SchemeAuthenticator let [Authenticator] implementations indicate their scheme
// for use in the WWW-Authenticate header returned when authentication fails.
// The header is not returned if the authenticator doesn't implement this interface.
type SchemeAuthenticator interface {
	// Scheme returns the authenticator's scheme.
	// The returned value should be one of the values in the IANA's HTTP Authentication Schemes list.
	// https://www.iana.org/assignments/http-authschemes/http-authschemes.xhtml
	Scheme() string
}

// UserService is the dependency of authenticators used to retrieve a user by its "username".
//
// A username is actually any identifier (an ID, a email, a name, etc). It is the responsibility
// of the service implementation to check the type of the "username" and either convert it or
// return an error simulating a non-existing record ([goyave.NotFoundError]).
//
// If the record could not be found, the error returned should be of type [goyave.NotFoundError].
type UserService[T any] interface {
	FindByUsername(ctx context.Context, username any) (*T, error) // TODO think again about this interface so username can be a generic type and rename FindBySubject or something. Also should be GetBy because there's only one record
}

// Unauthorizer can be implemented by authenticators to define custom behavior when authentication fails.
type Unauthorizer interface {
	OnUnauthorized(response *goyave.Response, request *goyave.Request, err goyave.ClientError)
}

// Handler a middleware that automatically sets the [goyave.Request.User] if the
// authenticator succeeds.
//
// Supports the [Unauthorizer] interface.
//
// The T parameter represents the user DTO and should not be a pointer.
type Handler[T any] struct {
	Authenticator[T]

	// Realm describes the protected area. It is returned in the
	// `WWW-Authenticate` header on authentication failure if the
	// Authenticator implements [SchemeAuthenticator].
	//
	// "Authorization Required" is used by default when creating the
	// middleware with [Middleware].
	Realm string
}

// Handle on success, set the [goyave.Request.User] to the user returned by the authenticator
// and inject it in the request's [context.Context]. The user can be retrieved from the
// context using [UserFromContext].
//
// Blocks if the authentication is not successful.
// If the authenticator implements [SchemeAuthenticator], add the `WWW-Authenticate` header
// to the response.
// If the authenticator implements [Unauthorizer], [Unauthorizer.OnUnauthorized] is called,
// otherwise the error is returned with [goyave.Response.Error].
//
// If the matched route doesn't contain the [MetaAuth] or if it's not equal to `true`,
// the middleware is skipped.
func (m *Handler[T]) Handle(next goyave.Handler) goyave.Handler {
	return func(response *goyave.Response, request *goyave.Request) {
		if requireAuth, ok := request.Route.LookupMeta(MetaAuth{}); !ok || requireAuth != true {
			next(response, request)
			return
		}

		user, err := m.Authenticate(request)
		if err != nil {
			clientErr, ok := errors.AsType[goyave.ClientError](err)
			if !ok {
				// System error, report, return 500 and early return.
				response.Error(err)
				return
			}
			if authenticateHeader := m.getAuthenticateHeader(); authenticateHeader != "" {
				response.Header().Set("WWW-Authenticate", authenticateHeader)
			}
			if unauthorizer, ok := m.Authenticator.(Unauthorizer); ok {
				unauthorizer.OnUnauthorized(response, request, clientErr)
				return
			}
			response.Error(clientErr) // Let the response handle the [goyave.ClientError].
			return
		}
		request.User = user
		request.WithContext(ContextWithUser(request.Context(), user))
		next(response, request)
	}
}

func (m *Handler[T]) getAuthenticateHeader() string {
	sa, ok := m.Authenticator.(SchemeAuthenticator)
	if !ok {
		return ""
	}
	return fmt.Sprintf(`%s realm="%s", charset="UTF-8"`, sa.Scheme(), m.Realm)
}

// Middleware returns an authentication middleware which will use the given
// authenticator and set the [goyave.Request.User] according to the generic type `T`, which
// should be a DTO.
//
// This middleware should be used as a global middleware, and all routes (or routers)
// that require authentication should have the meta [MetaAuth] set to `true`.
// If the matched route or any of its parent doesn't have this meta or if it's not equal to
// `true`, the authentication is skipped.
func Middleware[T any](authenticator Authenticator[T]) *Handler[T] {
	return MiddlewareWithRealm(authenticator, defaultRealm)
}

// MiddlewareWithRealm is the same as [Middleware] but with a custom realm description.
// The realm describes the protected area and is returned in the `WWW-Authenticate` header
// when the authentication fails.
// Note that the `WWW-Authenticate` header is NOT added to the response if the authenticator
// doesn't implement [SchemeAuthenticator].
func MiddlewareWithRealm[T any](authenticator Authenticator[T], realm string) *Handler[T] {
	return &Handler[T]{
		Authenticator: authenticator,
		Realm:         realm,
	}
}

// userCtxKey the key used to store the authenticated user in the context.
type userCtxKey struct{}

// ContextWithUser inject the given user as a context value. The user
// can be retrieved from the returned context using [UserFromContext].
func ContextWithUser(ctx context.Context, user any) context.Context {
	return context.WithValue(ctx, userCtxKey{}, user)
}

// UserFromContext return the authenticated user stored in the given context or nil.
// The type T should be identical to the type used in your [Authenticator]. If the user
// stored in the context isn't of type `T`, a zero-value is returned.
//
//	user := UserFromContext[*dto.InternalUser](ctx)
func UserFromContext[T any](ctx context.Context) T {
	if u, ok := ctx.Value(userCtxKey{}).(T); ok {
		return u
	}
	return lo.Empty[T]()
}

func isNotFound(err error) bool {
	_, notFound := errors.AsType[*goyave.NotFoundError](err)
	return notFound || errors.Is(err, gorm.ErrRecordNotFound)
}
