package auth

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/util/testutil"
)

func TestBasicAuthenticator(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		authenticator := Middleware(NewBasicAuthenticator(mockUserService, "Password"))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Equal(t, user.ID, request.User.(*TestUser).ID)
			assert.Equal(t, user.Name, request.User.(*TestUser).Name)
			assert.Equal(t, user.Email, request.User.(*TestUser).Email)
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("success_ptr", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[*TestUser]{user: &user}
		authenticator := Middleware(NewBasicAuthenticator(mockUserService, "Password"))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			u := request.User.(**TestUser)
			assert.Equal(t, user.ID, (*u).ID)
			assert.Equal(t, user.Name, (*u).Name)
			assert.Equal(t, user.Email, (*u).Email)
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("wrong_password", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		authenticator := Middleware(NewBasicAuthenticator(mockUserService, "Password"))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "wrong password")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.invalid-credentials")}, body)
		assert.Equal(t, `Basic realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("not_found", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{err: goyave.ErrNotFound}
		authenticator := Middleware(NewBasicAuthenticator(mockUserService, "Password"))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.invalid-credentials")}, body)
		assert.Equal(t, `Basic realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("service_error", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{err: fmt.Errorf("service_error")}
		authenticator := Middleware(NewBasicAuthenticator(mockUserService, "Password"))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("optional_success", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		a := NewBasicAuthenticator(mockUserService, "Password")
		a.Optional = true
		authenticator := Middleware(a)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Equal(t, user.ID, request.User.(*TestUser).ID)
			assert.Equal(t, user.Name, request.User.(*TestUser).Name)
			assert.Equal(t, user.Email, request.User.(*TestUser).Email)
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("optional_wrong_password", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		a := NewBasicAuthenticator(mockUserService, "Password")
		a.Optional = true
		authenticator := MiddlewareWithRealm(a, "custom realm")

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "wrong password")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.invalid-credentials")}, body)
		assert.Equal(t, `Basic realm="custom realm", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("optional_no_auth", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		a := NewBasicAuthenticator(mockUserService, "Password")
		a.Optional = true
		authenticator := Middleware(a)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("no_auth", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		a := NewBasicAuthenticator(mockUserService, "Password")
		authenticator := Middleware(a)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.no-credentials-provided")}, body)
		assert.Equal(t, `Basic realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("non-existing_password_field", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		mockUserService := &MockUserService[TestUser]{user: user}
		authenticator := Middleware(NewBasicAuthenticator(mockUserService, "NotAColumn"))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth(user.Email, "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})
}

func TestConfigBasicAuthenticator(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		server := testutil.NewTestServer(t, testutil.Options{})
		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth("johndoe", "secret")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(ConfigBasicAuth(&BasicConfig{"johndoe", "secret"}), request, func(response *goyave.Response, request *goyave.Request) {
			assert.Equal(t, "johndoe", request.User.(*BasicUser).Name)
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("wrong_password", func(t *testing.T) {
		t.Parallel()
		server := testutil.NewTestServer(t, testutil.Options{})
		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().SetBasicAuth("johndoe", "wrong_password")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(ConfigBasicAuth(&BasicConfig{"johndoe", "secret"}), request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.invalid-credentials")}, body)
		assert.Equal(t, `Basic realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("no_auth", func(t *testing.T) {
		t.Parallel()
		server := testutil.NewTestServer(t, testutil.Options{})
		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(ConfigBasicAuthWithRealm(&BasicConfig{"johndoe", "secret"}, "custom realm"), request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.no-credentials-provided")}, body)
		assert.Equal(t, `Basic realm="custom realm", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})
}
