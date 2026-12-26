package auth

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/lang"
	"goyave.dev/goyave/v6/validation"

	"goyave.dev/goyave/v6/util/errwrap"
)

// TODO feature support for golang-jwt/jwt/v5 + more flexibility (more signing methods, don't assume HS256 would be the default everywhere, OIDC discovery, OAuth compatibility or overkill?)
// Basic OAuth compatibility would make the JWTController better. Currently it's very basic.
// https://github.com/go-goyave/goyave/issues/255#issuecomment-3526990125

// ExtraJWTClaims when using the built-in [JWTAuthenticator], this
// key can be used to retrieve the JWT claims in the [goyave.Request.Extra].
type ExtraJWTClaims struct{}

// JWTConfig settings for token generation.
type JWTConfig struct {
	// Secret the secret value used for HMAC signatures.
	Secret string

	RSA   KeyPairConfig
	ECDSA KeyPairConfig

	// Expiry defined the number of seconds a token is valid for.
	// Defaults to 300s.
	Expiry int
}

func (c JWTConfig) RuleSet() validation.RuleSet {
	return validation.RuleSet{
		{Path: validation.CurrentElement, Rules: validation.List{validation.Object()}},
		{Path: "Expiry", Rules: validation.List{validation.Required(), validation.Int(), validation.Min(0)}},
		{Path: "Secret", Rules: validation.List{validation.Required(), validation.String()}},
		{Path: "RSA", Rules: c.RSA.RuleSet()},
		{Path: "ECDSA", Rules: c.ECDSA.RuleSet()},
	}
}

func (c JWTConfig) Default() JWTConfig {
	return JWTConfig{
		Expiry: 300,
	}
}

type KeyPairConfig struct {
	// Public the path to the file containing the PEM-encoded public key
	// in the JWT service filesystem.
	Public string
	// Private the path to the file containing the PEM-encoded private key
	// in the JWT service filesystem.
	Private string
}

func (KeyPairConfig) RuleSet() validation.RuleSet {
	return validation.RuleSet{
		{Path: validation.CurrentElement, Rules: validation.List{validation.Object()}},
		{Path: "Public", Rules: validation.List{validation.Required(), validation.String()}},
		{Path: "Private", Rules: validation.List{validation.Required(), validation.String()}},
	}
}

// JWTService providing signature keys cache and JWT generation.
type JWTService struct {
	fs     fs.FS
	config *JWTConfig
	cache  sync.Map
}

// NewJWTService create a new [JWTService] with the given config and file system.
// The file system is used to get the signing keys.
func NewJWTService(config *JWTConfig, fs fs.FS) *JWTService {
	return &JWTService{
		config: config,
		fs:     fs,
	}
}

// GenerateToken generate a new JWT.
// The token is created using the HMAC SHA256 method and signed using
// the [JWTConfig.Secret] config entry.
// The token is set to expire in the amount of seconds defined by
// the [JWTConfig.Expiry] config entry.
//
// The generated token will contain the following claims:
//   - `sub`: has the value of the `username` parameter
//   - `nbf`: "Not before", the current timestamp is used
//   - `exp`: "Expiry", the current timestamp plus the [JWTConfig.Expiry] config entry.
func (s *JWTService) GenerateToken(username any) (string, error) {
	return s.GenerateTokenWithClaims(jwt.MapClaims{"sub": username}, jwt.SigningMethodHS256)
}

// GenerateTokenWithClaims generates a new JWT with custom claims.
// The token is set to expire in the amount of seconds defined by
// the configuration. See [JWTConfig].
//
// The generated token will also contain the following claims:
//   - `nbf`: "Not before", the current timestamp is used
//   - `exp`: "Expiry", the current timestamp plus the [JWTConfig.Expiry] config entry.
//
// `nbf` and `exp` can be overridden if they are set in the `claims` parameter.
func (s *JWTService) GenerateTokenWithClaims(claims jwt.MapClaims, signingMethod jwt.SigningMethod) (string, error) {
	exp := time.Duration(s.config.Expiry) * time.Second
	now := time.Now()
	customClaims := jwt.MapClaims{
		"nbf": now.Unix(),          // Not Before
		"exp": now.Add(exp).Unix(), // Expiry
	}
	maps.Copy(customClaims, claims)
	token := jwt.NewWithClaims(signingMethod, customClaims)

	key, err := s.GetPrivateKey(signingMethod)
	if err != nil {
		return "", err
	}
	result, err := token.SignedString(key)
	return result, errwrap.New(err)
}

// getKey read the file from the service's filesystem, parses the key with the given
// `parseFn` and returns the parsed key.
// The key is expected to be PEM-encoded.
//
// Parsed keys are cached with their `filePath` as cache key. This improves performance
// by avoiding having to read the file and parse the key on every request.
func (s *JWTService) getKey[T any](filePath string, parseFn func(rawKey []byte) (T, error)) (T, error) {
	if k, ok := s.cache.Load(filePath); ok {
		return k.(T), nil
	}

	rawKey, err := fs.ReadFile(s.fs, filePath)
	if err != nil {
		var zero T
		return zero, errwrap.New(err)
	}

	key, err := parseFn(rawKey)
	if err != nil {
		var zero T
		return zero, errwrap.New(err)
	}

	s.cache.Store(filePath, key)
	return key, nil
}

// GetPrivateKey loads the private key that corresponds to the given `signingMethod`.
func (s *JWTService) GetPrivateKey(signingMethod jwt.SigningMethod) (any, error) {
	switch signingMethod.(type) {
	case *jwt.SigningMethodRSA:
		key, err := s.getKey(s.config.RSA.Private, jwt.ParseRSAPrivateKeyFromPEM)
		if err != nil {
			return nil, errwrap.New(err)
		}
		return key, nil
	case *jwt.SigningMethodECDSA:
		key, err := s.getKey(s.config.ECDSA.Private, jwt.ParseECPrivateKeyFromPEM)
		if err != nil {
			return nil, errwrap.New(err)
		}
		return key, nil
	case *jwt.SigningMethodHMAC:
		return []byte(s.config.Secret), nil
	default:
		return nil, errwrap.New("unsupported JWT signing method: " + signingMethod.Alg())
	}
}

// GetPublicKey loads the public key that corresponds to the given `signingMethod`.
func (s *JWTService) GetPublicKey(signingMethod jwt.SigningMethod) (any, error) {
	switch signingMethod.(type) {
	case *jwt.SigningMethodRSA:
		key, err := s.getKey(s.config.RSA.Public, jwt.ParseRSAPublicKeyFromPEM)
		if err != nil {
			return nil, errwrap.New(err)
		}
		return key, nil
	case *jwt.SigningMethodECDSA:
		key, err := s.getKey(s.config.ECDSA.Public, jwt.ParseECPublicKeyFromPEM)
		if err != nil {
			return nil, errwrap.New(err)
		}
		return key, nil
	case *jwt.SigningMethodHMAC:
		return []byte(s.config.Secret), nil
	default:
		return nil, errwrap.New("unsupported JWT signing method: " + signingMethod.Alg())
	}
}

func (s *JWTService) keyFunc(signingMethod jwt.SigningMethod) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		switch signingMethod.(type) {
		case *jwt.SigningMethodRSA:
			if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
		case *jwt.SigningMethodECDSA:
			if _, ok := token.Method.(*jwt.SigningMethodECDSA); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
		case *jwt.SigningMethodHMAC, nil:
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
		default:
			return nil, errwrap.New("unsupported JWT Signing method: " + signingMethod.Alg())
		}
		return s.GetPublicKey(signingMethod)
	}
}

// TokenSource function collecting the JWT. The token is usually stored
// in a header (`Authorization: Bearer`) or in a cookie.
//
// The second return value indicates if a token was found or not.
// A token can be found but be an empty string. In that case, the token
// is considered as absent.
type TokenSource func(request *goyave.Request) (string, bool)

// TokenSourceBearer a [TokenSource] retrieving the JWT from the headers via [goyave.Request.BearerToken].
func TokenSourceBearer(request *goyave.Request) (string, bool) {
	return request.BearerToken()
}

type jwtAuthenticatorOptions struct {
	tokenSource   TokenSource
	signingMethod jwt.SigningMethod
}

// JWTAuthenticatorOption option for [NewJWTAuthenticator].
type JWTAuthenticatorOption func(opts *jwtAuthenticatorOptions)

// WithSigningMethod defines the signing method used by the [JWTAuthenticator] to verify the token.
// Defaults to [jwt.SigningMethodHS256].
func WithSigningMethod(signingMethod jwt.SigningMethod) JWTAuthenticatorOption {
	return func(opts *jwtAuthenticatorOptions) {
		opts.signingMethod = signingMethod
	}
}

// WithTokenSource defines the [TokenSource] used by the [JWTAuthenticator] to retrieve the token.
// Defaults to [TokenSourceBearer].
func WithTokenSource(tokenSource TokenSource) JWTAuthenticatorOption {
	return func(opts *jwtAuthenticatorOptions) {
		opts.tokenSource = tokenSource
	}
}

// JWTAuthenticator implementation of Authenticator using a JSON Web Token.
//
// The T parameter represents the user DTO and should not be a pointer.
type JWTAuthenticator[T any] struct {
	JWTService *JWTService // TODO use an interface for the JWT service

	UserService UserService[T]

	// TokenSource used to retrieve the token.
	// Defaults to [TokenSourceBearer].
	TokenSource TokenSource

	// SigningMethod expected by this authenticator when parsing JWT.
	// Defaults to [jwt.SigningMethodHS256].
	SigningMethod jwt.SigningMethod

	// ClaimName the name of the claim used to retrieve the user.
	// Defaults to "sub".
	ClaimName string

	// Optional defines if the authenticator allows requests that
	// don't provide credentials. Handlers should therefore check
	// if [goyave.Request.User] is not `nil` before accessing it.
	Optional bool
}

// NewJWTAuthenticator create a new authenticator for the JSON Web Token authentication flow.
//
// The T parameter represents the user DTO and should not be a pointer.
func NewJWTAuthenticator[T any](jwtService *JWTService, userService UserService[T], opts ...JWTAuthenticatorOption) *JWTAuthenticator[T] {
	authenticatorOpts := &jwtAuthenticatorOptions{
		tokenSource:   TokenSourceBearer,
		signingMethod: jwt.SigningMethodHS256,
	}
	for _, o := range opts {
		o(authenticatorOpts)
	}

	a := &JWTAuthenticator[T]{
		JWTService:    jwtService,
		UserService:   userService,
		TokenSource:   authenticatorOpts.tokenSource,
		SigningMethod: authenticatorOpts.signingMethod,
	}
	return a
}

// Authenticate fetch the user corresponding to the token
// found in the given request and returns it.
// If no user can be authenticated, returns an error.
//
// If the token is valid and has claims, those claims will be added to [goyave.Request.Extra] with the key [ExtraJWTClaims].
func (a *JWTAuthenticator[T]) Authenticate(request *goyave.Request) (*T, error) {
	tokenString, ok := a.TokenSource(request)
	if tokenString == "" || !ok {
		if a.Optional {
			return nil, nil
		}
		return nil, goyave.Unauthorized(request.Lang.Get("auth.no-credentials-provided"))
	}

	token, err := jwt.Parse(tokenString, a.JWTService.keyFunc(a.SigningMethod))

	if err == nil && token.Valid {
		if claims, ok := token.Claims.(jwt.MapClaims); ok {
			request.Extra[ExtraJWTClaims{}] = claims

			claimName := a.ClaimName
			if claimName == "" {
				claimName = "sub"
			}
			user, err := a.UserService.GetBySubject(request.Context(), claims[claimName])
			if err != nil {
				if isNotFound(err) {
					return nil, goyave.Unauthorized(request.Lang.Get("auth.invalid-credentials"))
				}
				return nil, errwrap.New(err)
			}

			return user, nil
		}
	}

	return nil, a.makeError(request.Lang, err)
}

func (a *JWTAuthenticator[T]) makeError(language *lang.Language, err error) error {
	if _, ok := errors.AsType[*errwrap.Error](err); ok { // System error
		return errwrap.New(err)
	}
	switch {
	case errors.Is(err, jwt.ErrTokenNotValidYet):
		return goyave.Unauthorized(language.Get("auth.jwt-not-valid-yet"))
	case errors.Is(err, jwt.ErrTokenExpired):
		return goyave.Unauthorized(language.Get("auth.jwt-expired"))
	default:
		return goyave.Unauthorized(language.Get("auth.jwt-invalid"))
	}
}

func (a *JWTAuthenticator[T]) Scheme() string {
	return "Bearer"
}
