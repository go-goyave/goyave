package auth

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/lang"
	"goyave.dev/goyave/v6/validation"

	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/typeutil"
)

// ExtraJWTClaims when using the built-in [JWTAuthenticator], this
// key can be used to retrieve the JWT claims in the [goyave.Request.Extra].
type ExtraJWTClaims struct{}

// JWTConfig settings for token generation.
type JWTConfig struct {
	// Secret the secret value used for HMAC signatures.
	Secret string

	RSA     KeyPairConfig
	ECDSA   KeyPairConfig
	Ed25519 KeyPairConfig

	// Expiry defined the number of seconds a token is valid for.
	// Defaults to 300s.
	Expiry int
}

func (c JWTConfig) RuleSet() validation.RuleSet {
	return validation.RuleSet{
		{Path: validation.CurrentElement, Rules: validation.List{validation.Object()}},
		{Path: "Expiry", Rules: validation.List{validation.Required(), validation.Int(), validation.Min(0)}},
		{Path: "Secret", Rules: validation.List{validation.String()}},
		{Path: "RSA", Rules: c.RSA.RuleSet()},
		{Path: "ECDSA", Rules: c.ECDSA.RuleSet()},
		{Path: "Ed25519", Rules: c.Ed25519.RuleSet()},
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
//
// The token is generated using the given signing method. Depending on the signing method family, the token will be signed with like so:
//   - HMAC: using [JWTConfig.Secret]
//   - RSA: using the private key file located at the path defined in [JWTConfig.RSA]'s [KeyPairConfig.Private].
//   - ECDSA: using the private key file located at the path defined in [JWTConfig.ECDSA]'s [KeyPairConfig.Private].
//
// Registered claims [jwt.RegisteredClaims.IssuedAt] ("iat"), [jwt.RegisteredClaims.NotBefore] ("nbf") and [jwt.RegisteredClaims.ExpiresAt] ("exp")
// are defined by default based on the value returned by [time.Now] when this method is called.
// [jwt.RegisteredClaims.ExpiresAt] is calculated with [JWTConfig.Expiry].
// These default values can be overridden if the given `claims` define them with a non-zero value.
//
// It is recommended to define [jwt.RegisteredClaims.Subject] so the [Authenticator] knows the user performing the request.
//
// It is recommended to use a pointer for generic type C.
//
// If you provide a custom claims type other than [jwt.MapClaims] or [*jwt.RegisteredClaims], you must make sure that it can receive
// the JSON fields "iat", "nbf" and "exp". This is because the base claims set by default are converted into your custom type first
// so your custom claims can be merged with them.
//
// The easiest way to use a custom struct type as claims is to compose with [jwt.RegisteredClaims]. Custom fields should always define a
// json struct tag for all their fields with a field name and `omitempty`.
//
//	type CustomClaims struct {
//		CustomField string `json:"custom_field,omitempty"`
//		jwt.RegisteredClaims
//	}
func (s *JWTService) GenerateToken[C jwt.Claims](signingMethod jwt.SigningMethod, claims C, opts ...jwt.TokenOption) (string, error) {
	key, err := s.GetPrivateKey(signingMethod)
	if err != nil {
		return "", errwrap.New(err)
	}

	now := time.Now()
	exp := time.Duration(s.config.Expiry) * time.Second
	baseClaims := &jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(exp)),
	}
	mergedClaims, err := typeutil.Convert[C](baseClaims)
	if err != nil {
		return "", errwrap.Errorf("failed to generate JWT: cannot convert base claims into type %T: %w", mergedClaims, err)
	}
	typeutil.Copy(&mergedClaims, claims)

	token := jwt.NewWithClaims(signingMethod, mergedClaims, opts...)

	signed, err := token.SignedString(key)
	if err != nil {
		return "", errwrap.New(err)
	}
	return signed, nil
}

// ParseToken from the input string, using the expected `signingMethod`.
//
// The signing method of the token must match the expected signing method. Otherwise the token is rejected.
// Depending on the signing method family, the token signature will be checked like so:
//   - HMAC: using [JWTConfig.Secret]
//   - RSA: using the public key file located at the path defined in [JWTConfig.RSA]'s [KeyPairConfig.Public].
//   - ECDSA: using the public key file located at the path defined in [JWTConfig.ECDSA]'s [KeyPairConfig.Public].
//
// The C parameter represents the JWT claims type, such as [jwt.MapClaims] or [jwt.RegisteredClaims].
// It must not be a pointer.
// The easiest way to use a custom struct type as claims is to compose with [jwt.RegisteredClaims].
// Implementing [jwt.ClaimsValidator] is recommended to make sure your custom claims are valid.
// Errors returned by [jwt.ClaimsValidator.Validate] should not be wrapped with [errwrap.New] because
// they are not system errors.
//
//	type CustomClaims struct {
//		CustomField string `json:"custom_field,omitempty"`
//		jwt.RegisteredClaims
//	}
//
//	func (c CustomClaims) Validate() error {
//		if c.CustomField != "foo" {
//			return errors.New("custom_field value must be 'foo'")
//		}
//		return nil
//	}
//
// Even if this method doesn't return an error, it is still recommended to check [jwt.Token.Valid].
func (s *JWTService) ParseToken[C any, CC Claims[C]](tokenString string, signingMethod jwt.SigningMethod, opts ...jwt.ParserOption) (*jwt.Token, error) {
	claims := CC(new(C))
	token, err := jwt.ParseWithClaims(tokenString, claims, s.keyFunc(signingMethod), opts...)
	if err != nil {
		return nil, err
	}
	return token, nil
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
	case *jwt.SigningMethodRSA, *jwt.SigningMethodRSAPSS:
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
	case *jwt.SigningMethodEd25519:
		key, err := s.getKey(s.config.Ed25519.Private, jwt.ParseEdPrivateKeyFromPEM)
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
	case *jwt.SigningMethodRSA, *jwt.SigningMethodRSAPSS:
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
	case *jwt.SigningMethodEd25519:
		key, err := s.getKey(s.config.Ed25519.Public, jwt.ParseEdPublicKeyFromPEM)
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
		case *jwt.SigningMethodRSAPSS:
			if _, ok := token.Method.(*jwt.SigningMethodRSAPSS); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
		case *jwt.SigningMethodECDSA:
			if _, ok := token.Method.(*jwt.SigningMethodECDSA); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
		case *jwt.SigningMethodEd25519:
			if _, ok := token.Method.(*jwt.SigningMethodEd25519); !ok {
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

// TokenSource collecting the JWT.
type TokenSource interface {
	// GetToken retrieves the token from the given request.
	// The token is usually stored in a header (`Authorization: Bearer`) or in a cookie.
	//
	// The second return value indicates if a token was found or not.
	// A token can be found but be an empty string. In that case, the token
	// is considered as absent.
	GetToken(request *goyave.Request) (string, bool)

	// Scheme returns the [Scheme] corresponding to the source.
	Scheme() Scheme
}

type tokenSourceBearer struct{}

func (tokenSourceBearer) GetToken(request *goyave.Request) (string, bool) {
	return request.BearerToken()
}

func (tokenSourceBearer) Scheme() Scheme {
	return SchemeBearer
}

// TokenSourceBearer a [TokenSource] retrieving the JWT from the headers via [goyave.Request.BearerToken].
func TokenSourceBearer() TokenSource {
	return &tokenSourceBearer{}
}

type jwtAuthenticatorOptions struct {
	tokenSource   TokenSource
	signingMethod jwt.SigningMethod
	parserOpts    []jwt.ParserOption
	optional      bool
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

// WithParserOptions defines the [jwt.ParserOption] given to the [jwt.Parser].
func WithParserOptions(parserOpts ...jwt.ParserOption) JWTAuthenticatorOption {
	return func(opts *jwtAuthenticatorOptions) {
		opts.parserOpts = parserOpts
	}
}

// WithOptional defines if the [JWTAuthenticator] allows requests that
// don't provide credentials. Handlers should therefore check
// if [goyave.Request.User] is not `nil` before accessing it.
func WithOptional() JWTAuthenticatorOption {
	return func(opts *jwtAuthenticatorOptions) {
		opts.optional = true
	}
}

// Claims is a type constraint allowing reflection-less [jwt.Claims] pointer instantiation.
type Claims[T any] interface {
	*T
	jwt.Claims
}

// JWTAuthenticator implementation of Authenticator using a JSON Web Token.
//
// The C parameter represents the JWT claims type and must not be a pointer.
// Type C is used to infer type CC (see [Claims]).
//
// The U parameter represents the user DTO and should not be a pointer.
type JWTAuthenticator[C any, CC Claims[C], U any] struct {
	JWTService *JWTService // We don't use an interface because interfaces cannot have generic type parameters

	UserService UserService[U]

	// TokenSource used to retrieve the token.
	// Defaults to [TokenSourceBearer].
	TokenSource TokenSource

	// SigningMethod expected by this authenticator when parsing JWT.
	// Defaults to [jwt.SigningMethodHS256].
	SigningMethod jwt.SigningMethod

	// ParserOptions the [jwt.ParserOption] given to the [jwt.Parser].
	ParserOptions []jwt.ParserOption

	// Optional defines if the authenticator allows requests that
	// don't provide credentials. Handlers should therefore check
	// if [goyave.Request.User] is not `nil` before accessing it.
	Optional bool
}

// NewJWTAuthenticator create a new authenticator for the JSON Web Token authentication flow.
//
// The U parameter represents the user DTO and should not be a pointer.
//
// The C parameter represents the JWT claims type, such as [jwt.MapClaims] or [jwt.RegisteredClaims].
// It must not be a pointer.
// The easiest way to use a custom struct type as claims is to compose with [jwt.RegisteredClaims].
// Implementing [jwt.ClaimsValidator] is recommended to make sure your custom claims are valid.
// Errors returned by [jwt.ClaimsValidator.Validate] should not be wrapped with [errwrap.New] because
// they are not system errors.
//
//	type CustomClaims struct {
//		CustomField string `json:"custom_field,omitempty"`
//		jwt.RegisteredClaims
//	}
//
//	func (c CustomClaims) Validate() error {
//		if c.CustomField != "foo" {
//			return errors.New("custom_field value must be 'foo'")
//		}
//		return nil
//	}
func NewJWTAuthenticator[C any, CC Claims[C], U any](jwtService *JWTService, userService UserService[U], opts ...JWTAuthenticatorOption) *JWTAuthenticator[C, CC, U] {
	authenticatorOpts := &jwtAuthenticatorOptions{
		tokenSource:   TokenSourceBearer(),
		signingMethod: jwt.SigningMethodHS256,
	}
	for _, o := range opts {
		o(authenticatorOpts)
	}

	a := &JWTAuthenticator[C, CC, U]{
		JWTService:    jwtService,
		UserService:   userService,
		TokenSource:   authenticatorOpts.tokenSource,
		SigningMethod: authenticatorOpts.signingMethod,
		ParserOptions: authenticatorOpts.parserOpts,
		Optional:      authenticatorOpts.optional,
	}
	return a
}

// Authenticate retrieves the token from the [JWTAuthenticator.TokenSource],
// parses and validates it, then fetches the user corresponding to the token's subject.
// The subject is found in the token's claims via [jwt.Claims.GetSubject].
//
// If no user can be authenticated, returns a [*goyave.UnauthorizedError] error.
//
// If the token is valid, its claims will be added to [goyave.Request.Extra] with the key [ExtraJWTClaims].
// The type of the claims will always be the same as generic parameter `*C`.
func (a *JWTAuthenticator[C, CC, U]) Authenticate(request *goyave.Request) (*U, error) {
	tokenString, ok := a.TokenSource.GetToken(request)
	if tokenString == "" || !ok {
		if a.Optional {
			return nil, nil
		}
		return nil, NewUnauthorizedError(a.TokenSource.Scheme(), request.Lang.Get("auth.no-credentials-provided"))
	}

	token, err := a.JWTService.ParseToken[C, CC](tokenString, a.SigningMethod, a.ParserOptions...)
	if err != nil || !token.Valid {
		return nil, a.makeError(request.Lang, err)
	}
	claims := token.Claims.(CC)

	request.Extra[ExtraJWTClaims{}] = claims

	subject, err := claims.GetSubject()
	if err != nil {
		return nil, NewUnauthorizedError(a.TokenSource.Scheme(), request.Lang.Get("auth.invalid-credentials"), a.headerParams("malformed token: missing sub")...)
	}
	user, err := a.UserService.GetBySubject(request.Context(), subject)
	if err != nil {
		if isNotFound(err) {
			return nil, NewUnauthorizedError(a.TokenSource.Scheme(), request.Lang.Get("auth.invalid-credentials"), a.headerParams("unknown user")...)
		}
		return nil, errwrap.New(err)
	}

	return user, nil
}

func (a *JWTAuthenticator[C, CC, U]) makeError(language *lang.Language, err error) error {
	if _, ok := errors.AsType[*errwrap.Error](err); ok { // System error
		return errwrap.New(err)
	}
	scheme := a.TokenSource.Scheme()
	switch {
	case errors.Is(err, jwt.ErrTokenNotValidYet):
		return NewUnauthorizedError(scheme, language.Get("auth.jwt-not-valid-yet"), a.headerParams(err.Error())...)
	case errors.Is(err, jwt.ErrTokenExpired):
		return NewUnauthorizedError(scheme, language.Get("auth.jwt-expired"), a.headerParams(err.Error())...)
	case errors.Is(err, jwt.ErrTokenUsedBeforeIssued):
		return NewUnauthorizedError(scheme, language.Get("auth.jwt-used-before-issued"), a.headerParams(err.Error())...)
	default:
		return NewUnauthorizedError(scheme, language.Get("auth.jwt-invalid"), a.headerParams(err.Error())...)
	}
}

var headerParamErrorInvalidToken = AuthenticateHeaderParam{Name: "error", Value: "invalid_token"}

func (*JWTAuthenticator[C, CC, U]) headerParams(description string) []AuthenticateHeaderParam {
	return []AuthenticateHeaderParam{
		headerParamErrorInvalidToken,
		{Name: "error_description", Value: description},
	}
}
