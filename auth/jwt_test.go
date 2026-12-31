package auth

import (
	"fmt"
	"net/http"
	"path"
	"testing"
	"testing/synctest"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/fsutil/osfs"
	"goyave.dev/goyave/v6/util/testutil"
	"goyave.dev/goyave/v6/validation"
)

// mockSigningMethod mock for [jwt.SigningMethod], used to test how unsupported signing methods behave
type mockSigningMethod struct{}

func (m *mockSigningMethod) Alg() string {
	return "unsupported"
}

func (m *mockSigningMethod) Sign(_ string, _ any) ([]byte, error) {
	return nil, nil
}

func (m *mockSigningMethod) Verify(_ string, _ []byte, _ any) error {
	return nil
}

func TestJWTService(t *testing.T) {
	t.Run("generate_and_parse", func(t *testing.T) {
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
				desc: "RSA-PSS",
				config: &JWTConfig{
					Expiry: 20,
					RSA: KeyPairConfig{
						Public:  path.Join(rootDir, "resources/rsa/public.pem"),
						Private: path.Join(rootDir, "resources/rsa/private.pem"),
					},
				},
				signingMethod: jwt.SigningMethodPS256,
			},
			{
				desc: "ECDSA",
				config: &JWTConfig{
					Expiry: 20,
					ECDSA: KeyPairConfig{
						Public:  path.Join(rootDir, "resources/ecdsa/public.pem"),
						Private: path.Join(rootDir, "resources/ecdsa/private.pem"),
					},
				},
				signingMethod: jwt.SigningMethodES256,
			},
			{
				desc: "Ed25519",
				config: &JWTConfig{
					Expiry: 20,
					Ed25519: KeyPairConfig{
						Public:  path.Join(rootDir, "resources/ed25519/public.pem"),
						Private: path.Join(rootDir, "resources/ed25519/private.pem"),
					},
				},
				signingMethod: jwt.SigningMethodEdDSA,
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
					parsedToken, err := service.ParseToken[CustomClaims](tokenString, c.signingMethod)

					require.NoError(t, err)
					assert.True(t, parsedToken.Valid)
					assert.Equal(t, c.signingMethod, parsedToken.Method)

					claims, ok := parsedToken.Claims.(*CustomClaims)
					require.True(t, ok)
					assert.Equal(t, "test", claims.CustomField)
					assert.Equal(t, "johndoe", claims.Subject)
					assert.Equal(t, jwt.NewNumericDate(now), claims.NotBefore)
					assert.Equal(t, jwt.NewNumericDate(now), claims.IssuedAt)
					assert.Equal(t, jwt.NewNumericDate(now.Add(expiry)), claims.ExpiresAt)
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

		_, err := service.GenerateToken(&mockSigningMethod{}, jwt.MapClaims{})
		require.Error(t, err)
		assert.ErrorContains(t, err, "unsupported JWT signing method")
	})
}

func TestJWTAuthenticator(t *testing.T) {
	t.Run("Default_values", func(t *testing.T) {
		jwtService := NewJWTService(&JWTConfig{}, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService)
		assert.Same(t, jwtService, a.JWTService)
		assert.Same(t, mockUserService, a.UserService)
		assert.Equal(t, &tokenSourceBearer{}, a.TokenSource)
		assert.Same(t, jwt.SigningMethodHS256, a.SigningMethod)
	})

	t.Run("Options", func(t *testing.T) {
		jwtService := NewJWTService(&JWTConfig{}, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}

		src := TokenSourceBearer()

		a := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService,
			WithTokenSource(src),
			WithSigningMethod(jwt.SigningMethodES256),
			WithParserOptions(jwt.WithExpirationRequired(), jwt.WithAudience("someone")),
			WithOptional(),
		)
		assert.Same(t, jwtService, a.JWTService)
		assert.Same(t, mockUserService, a.UserService)
		assert.Equal(t, src, a.TokenSource)
		assert.Same(t, jwt.SigningMethodES256, a.SigningMethod)
		assert.Len(t, a.ParserOptions, 2) // We can't check functions equality, checking the value has been copied with the len is enough
		assert.True(t, a.Optional)
	})

	rootDir := testutil.FindRootDirectory()
	cases := []struct {
		desc               string
		config             *JWTConfig
		genSigningMethod   jwt.SigningMethod
		checkSigningMethod jwt.SigningMethod
		claims             func(user *TestUser, now time.Time) *jwt.RegisteredClaims
		additionalOptions  []JWTAuthenticatorOption
		wantMessage        string
		wantHeaderValue    string
		wantSuccess        bool
	}{
		{
			desc: "success_hmac",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodHS256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess: true,
		},
		{
			desc: "success_rsa",
			config: &JWTConfig{
				Expiry: 20,
				RSA: KeyPairConfig{
					Public:  path.Join(rootDir, "resources/rsa/public.pem"),
					Private: path.Join(rootDir, "resources/rsa/private.pem"),
				},
			},
			genSigningMethod:   jwt.SigningMethodRS256,
			checkSigningMethod: jwt.SigningMethodRS256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess: true,
		},
		{
			desc: "success_rsa_pss",
			config: &JWTConfig{
				Expiry: 20,
				RSA: KeyPairConfig{
					Public:  path.Join(rootDir, "resources/rsa/public.pem"),
					Private: path.Join(rootDir, "resources/rsa/private.pem"),
				},
			},
			genSigningMethod:   jwt.SigningMethodPS256,
			checkSigningMethod: jwt.SigningMethodPS256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess: true,
		},
		{
			desc: "success_ecdsa",
			config: &JWTConfig{
				Expiry: 20,
				ECDSA: KeyPairConfig{
					Public:  path.Join(rootDir, "resources/ecdsa/public.pem"),
					Private: path.Join(rootDir, "resources/ecdsa/private.pem"),
				},
			},
			genSigningMethod:   jwt.SigningMethodES256,
			checkSigningMethod: jwt.SigningMethodES256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess: true,
		},
		{
			desc: "success_ed25519",
			config: &JWTConfig{
				Expiry: 20,
				Ed25519: KeyPairConfig{
					Public:  path.Join(rootDir, "resources/ed25519/public.pem"),
					Private: path.Join(rootDir, "resources/ed25519/private.pem"),
				},
			},
			genSigningMethod:   jwt.SigningMethodEdDSA,
			checkSigningMethod: jwt.SigningMethodEdDSA,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess: true,
		},
		{
			desc: "token_not_valid_yet",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodHS256,
			claims: func(user *TestUser, now time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{
					Subject:   user.Email,
					NotBefore: jwt.NewNumericDate(now.Add(time.Hour)),
				}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-not-valid-yet",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token has invalid claims: token is not valid yet"`,
		},
		{
			desc: "token_used_before_issued",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodHS256,
			additionalOptions:  []JWTAuthenticatorOption{WithParserOptions(jwt.WithIssuedAt())},
			claims: func(user *TestUser, now time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{
					Subject:  user.Email,
					IssuedAt: jwt.NewNumericDate(now.Add(time.Hour)),
				}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-used-before-issued",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token has invalid claims: token used before issued"`,
		},
		{
			desc: "token_expired",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodHS256,
			claims: func(user *TestUser, now time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{
					Subject:   user.Email,
					ExpiresAt: jwt.NewNumericDate(now.Add(-time.Hour)),
				}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-expired",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token has invalid claims: token is expired by 1h0m0s"`,
		},
		{
			desc: "unexpected_method_hmac",
			config: &JWTConfig{
				Expiry: 20,
				RSA: KeyPairConfig{
					Public:  path.Join(rootDir, "resources/rsa/public.pem"),
					Private: path.Join(rootDir, "resources/rsa/private.pem"),
				},
			},
			genSigningMethod:   jwt.SigningMethodRS256,
			checkSigningMethod: jwt.SigningMethodHS256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-invalid",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token is unverifiable: error while executing keyfunc: unexpected signing method: RS256"`,
		},
		{
			desc: "unexpected_method_rsa",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodRS256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-invalid",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token is unverifiable: error while executing keyfunc: unexpected signing method: HS256"`,
		},
		{
			desc: "unexpected_method_rsa_pss",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodPS256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-invalid",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token is unverifiable: error while executing keyfunc: unexpected signing method: HS256"`,
		},
		{
			desc: "unexpected_method_ecdsa",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodES256,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-invalid",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token is unverifiable: error while executing keyfunc: unexpected signing method: HS256"`,
		},
		{
			desc: "unexpected_method_ed25519",
			config: &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			},
			genSigningMethod:   jwt.SigningMethodHS256,
			checkSigningMethod: jwt.SigningMethodEdDSA,
			claims: func(user *TestUser, _ time.Time) *jwt.RegisteredClaims {
				return &jwt.RegisteredClaims{Subject: user.Email}
			},
			wantSuccess:     false,
			wantMessage:     "auth.jwt-invalid",
			wantHeaderValue: `Bearer realm="api", error="invalid_token", error_description="token is unverifiable: error while executing keyfunc: unexpected signing method: HS256"`,
		},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				server, user, _ := prepareAuthenticatorTest(t)

				now := time.Now()
				expiry := time.Duration(c.config.Expiry) * time.Second
				jwtService := NewJWTService(c.config, &osfs.FS{})
				mockUserService := &MockUserService[TestUser]{user: user}
				authenticator := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, append(
					[]JWTAuthenticatorOption{
						WithTokenSource(TokenSourceBearer()),
						WithSigningMethod(c.checkSigningMethod),
					},
					c.additionalOptions...,
				)...)
				middleware := Middleware(authenticator)

				token, err := jwtService.GenerateToken(c.genSigningMethod, c.claims(user, now))
				require.NoError(t, err)

				request := server.NewTestRequest(http.MethodGet, "/protected", nil)
				request.Request().Header.Set("Authorization", "Bearer "+token)
				request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
				resp := server.TestMiddleware(middleware, request, func(response *goyave.Response, request *goyave.Request) {
					if c.wantSuccess {
						assert.Equal(t, user.ID, request.User.(*TestUser).ID)
						assert.Equal(t, user.Name, request.User.(*TestUser).Name)
						assert.Equal(t, user.Email, request.User.(*TestUser).Email)
						want := &jwt.RegisteredClaims{
							Subject:   user.Email,
							IssuedAt:  jwt.NewNumericDate(now),
							NotBefore: jwt.NewNumericDate(now),
							ExpiresAt: jwt.NewNumericDate(now.Add(expiry)),
						}
						assert.Equal(t, want, request.Extra[ExtraJWTClaims{}])
					} else {
						assert.Nil(t, request.User)
						assert.Fail(t, "middleware passed despite failed authentication")
					}
					response.Status(http.StatusOK)
				})
				if c.wantSuccess {
					assert.Equal(t, http.StatusOK, resp.StatusCode)
					assert.NoError(t, resp.Body.Close())
					assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
				} else {
					assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
					body, err := testutil.ReadJSONBody[map[string]string](resp.Body)
					assert.NoError(t, resp.Body.Close())
					require.NoError(t, err)
					assert.Equal(t, map[string]string{"error": server.Lang.GetDefault().Get(c.wantMessage)}, body)
					assert.Equal(t, c.wantHeaderValue, resp.Header.Get("WWW-Authenticate"))
				}
			})
		})
	}

	t.Run("success_custom_claims", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			server, user, _ := prepareAuthenticatorTest(t)

			config := &JWTConfig{
				Expiry: 20,
				Secret: "secret",
			}
			now := time.Now()
			expiry := time.Duration(20) * time.Second
			jwtService := NewJWTService(config, &osfs.FS{})
			mockUserService := &MockUserService[TestUser]{user: user}

			type CustomClaims struct {
				CustomField string `json:"custom_field,omitempty"`
				jwt.RegisteredClaims
			}

			authenticator := Middleware(NewJWTAuthenticator[CustomClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(jwt.SigningMethodHS256)))

			token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, &CustomClaims{CustomField: "abc", Subject: user.Email})
			require.NoError(t, err)

			request := server.NewTestRequest(http.MethodGet, "/protected", nil)
			request.Request().Header.Set("Authorization", "Bearer "+token)
			request.Route = &goyave.Route{Meta: map[any]any{MetaAuth{}: true}}
			resp := server.TestMiddleware(authenticator, request, func(response *goyave.Response, request *goyave.Request) {
				assert.Equal(t, user.ID, request.User.(*TestUser).ID)
				assert.Equal(t, user.Name, request.User.(*TestUser).Name)
				assert.Equal(t, user.Email, request.User.(*TestUser).Email)
				if assert.Contains(t, request.Extra, ExtraJWTClaims{}) {
					want := &CustomClaims{
						CustomField: "abc",
						Subject:     user.Email,
						IssuedAt:    jwt.NewNumericDate(now),
						NotBefore:   jwt.NewNumericDate(now),
						ExpiresAt:   jwt.NewNumericDate(now.Add(expiry)),
					}
					assert.Equal(t, want, request.Extra[ExtraJWTClaims{}])
				}
				response.Status(http.StatusOK)
			})
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.NoError(t, resp.Body.Close())
			assert.Empty(t, resp.Header.Get("WWW-Authenticate"))
		})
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
		authenticator := Middleware(NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(jwt.SigningMethodHS256)))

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
		assert.Equal(t, `Bearer realm="api", error="invalid_token", error_description="token is malformed: token contains an invalid number of segments"`, resp.Header.Get("WWW-Authenticate"))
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
		authenticator := Middleware(NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(jwt.SigningMethodHS256)))

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, &jwt.RegisteredClaims{Subject: "notjohndoe@example.org"})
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
		assert.Equal(t, `Bearer realm="api", error="invalid_token", error_description="unknown user"`, resp.Header.Get("WWW-Authenticate"))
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
		authenticator := Middleware(NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(jwt.SigningMethodHS256)))

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, &jwt.RegisteredClaims{Subject: "notjohndoe@example.org"})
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

	t.Run("unsupported_algorithm", func(t *testing.T) {
		t.Parallel()
		server, _, _ := prepareAuthenticatorTest(t)
		config := &JWTConfig{
			Expiry: 20,
			Secret: "secret",
		}
		jwtService := NewJWTService(config, &osfs.FS{})
		mockUserService := &MockUserService[TestUser]{}
		a := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(&mockSigningMethod{}))
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, &jwt.RegisteredClaims{Subject: "johndoe@example.org"})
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
		authenticator := Middleware(NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(jwt.SigningMethodHS256)))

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
		assert.Equal(t, `Bearer realm="api"`, resp.Header.Get("WWW-Authenticate"))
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
		a := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService,
			WithTokenSource(TokenSourceBearer()),
			WithSigningMethod(jwt.SigningMethodHS256),
			WithOptional(),
		)
		authenticator := Middleware(a)

		token, err := jwtService.GenerateToken(jwt.SigningMethodHS256, &jwt.RegisteredClaims{Subject: user.Email})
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
		a := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService,
			WithTokenSource(TokenSourceBearer()),
			WithSigningMethod(jwt.SigningMethodHS256),
			WithOptional(),
		)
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
		assert.Equal(t, `Bearer realm="custom realm", error="invalid_token", error_description="token is malformed: token contains an invalid number of segments"`, resp.Header.Get("WWW-Authenticate"))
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
		a := NewJWTAuthenticator[jwt.RegisteredClaims](jwtService, mockUserService, WithTokenSource(TokenSourceBearer()), WithSigningMethod(jwt.SigningMethodHS256))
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

func TestConfig(t *testing.T) {
	cfg := &JWTConfig{}

	assert.Equal(t, JWTConfig{Expiry: 300}, cfg.Default())
	ruleset := cfg.RuleSet()

	expectedPaths := []string{validation.CurrentElement, "Expiry", "Secret", "RSA", "ECDSA", "Ed25519"}
	for _, ep := range expectedPaths {
		assert.True(t, lo.ContainsBy(ruleset, func(r *validation.FieldRules) bool {
			return r.Path == ep
		}), "ruleset is expected to contain field with path %q", ep)
	}

	t.Run("KeyPairConfig", func(t *testing.T) {
		cfg := &KeyPairConfig{}

		ruleset := cfg.RuleSet()
		expectedPaths := []string{validation.CurrentElement, "Private", "Public"}
		for _, ep := range expectedPaths {
			assert.True(t, lo.ContainsBy(ruleset, func(r *validation.FieldRules) bool {
				return r.Path == ep
			}), "ruleset is expected to contain field with path %q", ep)
		}
	})
}
