package auth

import (
	"fmt"
	"net/http"
	"path"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/fsutil/osfs"
	"goyave.dev/goyave/v6/util/testutil"
)

func TestJWTService(t *testing.T) {
	t.Run("GenerateToken", func(t *testing.T) {
		rootDir := testutil.FindRootDirectory()
		cases := []struct {
			desc          string
			config        *JWTConfig
			signingMethod jwt.SigningMethod
		}{
			{
				desc: "HMAC",
				config: &JWTConfig{
					Expiry: 20,
					Secret: "secret",
				},
				signingMethod: jwt.SigningMethodHS256,
			},
			{
				desc: "RSA",
				config: &JWTConfig{
					Expiry: 20,
					RSA: KeyPairConfig{
						Public:  path.Join(rootDir, "resources/rsa/public.pem"),
						Private: path.Join(rootDir, "resources/rsa/private.pem"),
					},
				},
				signingMethod: jwt.SigningMethodRS256,
			},
			{
				desc: "ECSDA",
				config: &JWTConfig{
					Expiry: 20,
					ECDSA: KeyPairConfig{
						Public:  path.Join(rootDir, "resources/ecdsa/public.pem"),
						Private: path.Join(rootDir, "resources/ecdsa/private.pem"),
					},
				},
				signingMethod: jwt.SigningMethodES256,
			},
		}

		for _, c := range cases {
			t.Run(c.desc, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					service := NewJWTService(c.config, &osfs.FS{})

					now := time.Now()
					expiry := time.Duration(20) * time.Second

					type CustomClaims struct {
						CustomField string `json:"custom_field,omitempty"`
						jwt.RegisteredClaims
					}
					inputClaims := CustomClaims{
						CustomField: "test",
						Subject:     "johndoe",
					}

					tokenString, err := service.GenerateToken(c.signingMethod, inputClaims)
					require.NoError(t, err)
					parsedToken, err := jwt.ParseWithClaims(tokenString, &CustomClaims{}, service.keyFunc(c.signingMethod))

					require.NoError(t, err)
					assert.True(t, parsedToken.Valid)
					assert.Equal(t, c.signingMethod, parsedToken.Method)

					claims, ok := parsedToken.Claims.(*CustomClaims)
					if assert.True(t, ok) {
						assert.Equal(t, "test", claims.CustomField)
						assert.Equal(t, "johndoe", claims.Subject)
						assert.Equal(t, jwt.NewNumericDate(now), claims.NotBefore)
						assert.Equal(t, jwt.NewNumericDate(now), claims.IssuedAt)
						assert.Equal(t, jwt.NewNumericDate(now.Add(expiry)), claims.ExpiresAt)
					}
				})
			})
		}
	})

	t.Run("GenerateToken_override_registered_claims", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			config := &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			}
			service := NewJWTService(config, &osfs.FS{})

			now := time.Now()
			type CustomClaims struct {
				CustomField string `json:"custom_field,omitempty"`
				jwt.RegisteredClaims
			}
			inputClaims := &CustomClaims{
				CustomField: "test",
				Subject:     "johndoe",
				NotBefore:   jwt.NewNumericDate(now.Add(time.Hour * 24)),
				Issuer:      "test issuer",
				IssuedAt:    jwt.NewNumericDate(now.Add(time.Second)),
				ExpiresAt:   jwt.NewNumericDate(now.Add(time.Hour*24 + time.Second)),
				ID:          "id_test",
				Audience:    jwt.ClaimStrings{"somebody_else"},
			}

			tokenString, err := service.GenerateToken(jwt.SigningMethodHS256, inputClaims)
			require.NoError(t, err)

			// Advance time so the token is valid when parsed (otherwise we get "token is not valid yet")
			time.Sleep(time.Hour * 24)

			parsedToken, err := jwt.ParseWithClaims(tokenString, &CustomClaims{}, service.keyFunc(jwt.SigningMethodHS256))

			require.NoError(t, err)
			assert.True(t, parsedToken.Valid)
			assert.Equal(t, jwt.SigningMethodHS256, parsedToken.Method)

			assert.Equal(t, inputClaims, parsedToken.Claims)
		})
	})

	t.Run("GenerateToken_no_custom_claims", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			config := &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			}
			service := NewJWTService(config, &osfs.FS{})

			now := time.Now()
			expiry := time.Duration(20) * time.Second

			tokenString, err := service.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{})
			require.NoError(t, err)
			parsedToken, err := jwt.ParseWithClaims(tokenString, &jwt.RegisteredClaims{}, service.keyFunc(jwt.SigningMethodHS256))

			require.NoError(t, err)
			assert.True(t, parsedToken.Valid)
			assert.Equal(t, jwt.SigningMethodHS256, parsedToken.Method)

			claims, ok := parsedToken.Claims.(*jwt.RegisteredClaims)
			if assert.True(t, ok) {
				assert.Equal(t, jwt.NewNumericDate(now), claims.NotBefore)
				assert.Equal(t, jwt.NewNumericDate(now), claims.IssuedAt)
				assert.Equal(t, jwt.NewNumericDate(now.Add(expiry)), claims.ExpiresAt)
			}
		})
	})

	t.Run("GenerateToken_unsupported_signing_method", func(t *testing.T) {
		t.Parallel()
		config := &JWTConfig{
			Expiry: 20,
		}
		service := NewJWTService(config, &osfs.FS{})

		_, err := service.GenerateToken(jwt.SigningMethodPS256, jwt.MapClaims{})
		require.Error(t, err)
		assert.ErrorContains(t, err, "unsupported JWT signing method")
	})
}

func TestJWTAuthenticator(t *testing.T) {
	t.Run("Default_values", func(t *testing.T) {
		jwtService := NewJWTService(&JWTConfig{}, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService)
		assert.Same(t, jwtService, a.JWTService)
		assert.Same(t, mockUserService, a.UserService)
		assert.Equal(t, reflect.ValueOf(TokenSourceBearer).Pointer(), reflect.ValueOf(a.TokenSource).Pointer())
		assert.Same(t, jwt.SigningMethodHS256, a.SigningMethod)
	})

	t.Run("Options", func(t *testing.T) {
		jwtService := NewJWTService(&JWTConfig{}, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}

		src := func(_ *goyave.Request) (string, bool) { return "", true }

		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(src), WithSigningMethod(jwt.SigningMethodES256))
		assert.Same(t, jwtService, a.JWTService)
		assert.Same(t, mockUserService, a.UserService)
		assert.Equal(t, reflect.ValueOf(src).Pointer(), reflect.ValueOf(a.TokenSource).Pointer())
		assert.Same(t, jwt.SigningMethodES256, a.SigningMethod)
	})

	t.Run("success_hs256", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)

		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{user: user}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: user.Email})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Equal(t, user.ID, request.User.(*TestUser).ID)
			assert.Equal(t, user.Name, request.User.(*TestUser).Name)
			assert.Equal(t, user.Email, request.User.(*TestUser).Email)
			assert.Contains(t, request.Extra, ExtraJWTClaims{})
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("success_rsa", func(t *testing.T) {
		t.Parallel()
		rootDir := testutil.FindRootDirectory()
		server, user, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			RSA: KeyPairConfig{
				Public:  path.Join(rootDir, "resources/rsa/public.pem"),
				Private: path.Join(rootDir, "resources/rsa/private.pem"),
			},
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{user: user}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodRS256))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodRS256, jwt.RegisteredClaims{Subject: user.Email})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Equal(t, user.ID, request.User.(*TestUser).ID)
			assert.Equal(t, user.Name, request.User.(*TestUser).Name)
			assert.Equal(t, user.Email, request.User.(*TestUser).Email)
			assert.Contains(t, request.Extra, ExtraJWTClaims{})
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("success_ecdsa", func(t *testing.T) {
		t.Parallel()
		rootDir := testutil.FindRootDirectory()
		server, user, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			ECDSA: KeyPairConfig{
				Public:  path.Join(rootDir, "resources/ecdsa/public.pem"),
				Private: path.Join(rootDir, "resources/ecdsa/private.pem"),
			},
		}
		jwtService := NewJWTService(config, &osfs.FS{})

		mockUserService := &MockUserService[TestUser]{user: user}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodES256))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodES256, jwt.RegisteredClaims{Subject: user.Email})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Equal(t, user.ID, request.User.(*TestUser).ID)
			assert.Equal(t, user.Name, request.User.(*TestUser).Name)
			assert.Equal(t, user.Email, request.User.(*TestUser).Email)
			assert.Contains(t, request.Extra, ExtraJWTClaims{})
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("invalid_token", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer invalidtoken")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-invalid")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("token_not_valid_yet", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		claims := jwt.RegisteredClaims{
			Subject:   user.Email,
			NotBefore: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		}
		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, claims)
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-not-valid-yet")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("token_expired", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		claims := jwt.RegisteredClaims{
			Subject:   user.Email,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		}
		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, claims)
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-expired")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("unknown_user", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{
			err: goyave.ErrNotFound,
		}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "notjohndoe@example.org"})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.invalid-credentials")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("service_error", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{err: fmt.Errorf("service_error")}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "notjohndoe@example.org"})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, _ *goyave.Request) {
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("unexpected_method_hmac", func(t *testing.T) {
		t.Parallel()
		rootDir := testutil.FindRootDirectory()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			RSA: KeyPairConfig{
				Public:  path.Join(rootDir, "resources/rsa/public.pem"),
				Private: path.Join(rootDir, "resources/rsa/private.pem"),
			},
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodRS256, jwt.RegisteredClaims{Subject: "johndoe@example.org"})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-invalid")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("unexpected_method_rsa", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodRS256))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "johndoe@example.org"})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-invalid")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("unexpected_method_ecdsa", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodES256))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "johndoe@example.org"})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-invalid")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("unsupported_algorithm", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodPS256))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "johndoe@example.org"})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		user, err := authenticator.Authenticate(request)
		assert.Nil(t, user)
		var goyaveErr *errwrap.Error
		assert.ErrorAs(t, err, &goyaveErr)
		assert.ErrorContains(t, err, "unsupported JWT Signing method")
	})

	t.Run("no_auth", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		authenticator := Middleware(NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256)))

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.no-credentials-provided")}, body)
		assert.Equal(t, `Bearer realm="Authorization required", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("optional_success", func(t *testing.T) {
		t.Parallel()
		server, user, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{
			user: user,
		}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256))
		a.Optional = true
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: user.Email})
		require.NoError(t, err)

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer "+token)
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

	t.Run("optional_invalid_token", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256))
		a.Optional = true
		authenticator := MiddlewareWithRealm(a, "custom realm")

		request := server.NewTestRequest(http.MethodGet, "/protected", nil)
		request.Request().Header.Set("Authorization", "Bearer invalidtoken")
		request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
		resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
			assert.Nil(t, request.User)
			assert.Fail(t, "middleware passed despite failed authentication")
			response.Status(http.StatusOK)
		})
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
		assert.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get("auth.jwt-invalid")}, body)
		assert.Equal(t, `Bearer realm="custom realm", charset="UTF-8"`, resp.Header.Get("WWW-Authenticate"))
	})

	t.Run("optional_no_auth", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator(jwtService, mockUserService, WithTokenSource(TokenSourceBearer), WithSigningMethod(jwt.SigningMethodHS256))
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
}
