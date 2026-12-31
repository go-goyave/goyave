- Config revamp
    - strongly-typed system, returns a struct
    - load from one or multiple sources (merging)
      - support for loading from raw bytes, a stream/reader, embedded file, embedded file system, os file system. Can be expanded if needed by implementing config.Source
    - support for custom umarshaler / other formats (yml, toml, ...)
    - environment variable interpolation full support
      - "environment variable is not set" error doesn't exist anymore when loading configuration with environment variables. An empty string is used instead in that case.
    - support for slices and slices of objects
    - powerful validation using the goyave validator
    - support for default values
    - server timeout configuration entries are now in ms
    - added SQL connection's max idle time setting.
    - added Gorm settings: FullSaveAssociations, PrepareStmtMaxSize, PrepareStmtTTL, IgnoreRelationshipsWhenMigrating, QueryFields, CreateBatchSize, TranslateError, PropagateUnscoped
    - testutil.Server lets you choose source and config type 
    - section and field names are now in PascalCase
    - default values changed (host is now [::1])
    - database config is not included in the default config. If you use a database, you can add it with composing `database.Config` in your config struct. Use a `map[string]database.Config` if you need multiple connections.
    - database config `GORM` entry renamed to `ORM` since the database package is now ORM-agnostic. The `database.Config` structure is generic: the `ORM` field depends on the ORM you are using and is provided by the ORM adapter package.
    - GOYAVE_ENV renamed to ENV. Only effective when using the default source.
- util/errors renamed to errwrap to avoid package name collisions with std and dependency confusion
- fixed changing `errwrap.MaxStackDepth` had no effect.
- slog:
  - package renamed to slogx to avoid package name collisions with std and dependency confusion (x for extension)
  - global default logger. The default handler is in dev mode if the ENV variable is empty, equal to "local" or "localhost" (case-insensitive), else it's using the JSON handler.
  - context integration. The logger is now stored and distributed through the context. The logger is added to the server's base context.
  - A context is now attached to a logger. This context is used by default for log operations that don't specify a context (`Info`, `Warn`, etc...).
  - Added missing WithGroup method.
  - skip the log earlier if log level not enabled for better performance
  - slogx.New now takes slogx.Option variadic parameter. For now it's mostly for OpenTelemetry configuration.
  - generic errwrap.Reason now always displayed as StructValue in logs (better support for rich logs in OpenTelemetry)
  - slog.Valuer is now honored for errors unwrapped errors implementing it
- server:
  - New server take a *config.Base and options. Server doesn't auto load the configuration anymore.
  - added options for MaxHeaderValueCount and DisableClientPriority
  - Config accessor removed
  - DB detached from server. Connections are managed independently from server. This was out of responsility bounds for the server
  - Context accessor added
  - Context option added (so the context can be enriched before the server is started, useful for initialization phase and tests)
  - BaseContext option now takes a parent context as parameter
  - error returned if the server is started with a canceled context now contains context.Canceled in the chain
  - Transaction mode removed. Use sqlmock instead
  - ReplaceDB removed. Use sqlmock instead
  - Logger is now an accessor function, not a field. Field unexported. Set the logger with Options instead.
  - Removed the RegisterRoutes method. Unnecessary complexity. Register routes using `server.Router()` instead. You can more easily pass your services to your controllers too
  - Router regex cache is cleared on Start.
  - Added `Router.WriteTimeout`, `Router.ReadTimeout`, `Route.WriteTimeout` and `Route.ReadTimeout`, which allow overriding the server's default read/write timeouts on a subrouter/route basis.
  - Added `config.Server.StopTimeoutMs` to define the timeout context given to `http.Server.Shutdown` when calling `Server.Stop`. Default value of 5s unchanged.
- Route and Router Meta now use struct keys instead of strings, just like `Request.Extra`. This makes for stronger typing, eliminates collision risks and allows packages to control whether the meta should be accessible outside the package or not (using exported or unexported symbols).
- websocket: New() now takes a configuration struct as parameter
- validation:
  - no more access to Config and DB
  - removed the Composable interface, dependencies are passed directly
  - removed the Logger option (retrieve from context)
  - the language is now retrieved from the validation context, not from the validator
  - for uniformity, the Language option has been renamed to Lang
  - validation.Errors now implements `error` and `slog.LogValuer` for better display in logs.
  - rulesets and validators can be re-used and used concurrently now. A ruleset doesn't need to be re-instanciated for every request unless it's a dynamic ruleset
    - route ValidateBody/ValidateQuery now take a validation.Ruler instead of RuleSet to support both use-cases.
    - except for rare and specific use-cases, rulesets are now declared as top-level variables and converted once to Rules. The resulting instance is then re-used for all requests. This is much faster since allocation, generation and conversions are now necessary only once at startup. Overall memory usage of large applications should also be significantly lowered due to this change.
  - Unique/Exist/UniqueArray/ExistArray modified to take a function as parameter (often a service method). Decoupling DB from presentation layer.
  - added context.Found which indicates if the field is present or not in the request. RequiredValidator and RequiredIfValidator have been updated to only pass if the field is found. This changes the edge case where a required nullable field isn't provided but the validation still passes. 
  - URL validator no longer accept empty host, empty scheme or "*". 
  - Same/Different validators now skip files like their documentation states.
  - Refactor `GetFieldType` to use strongly-typed kind comparison instead of kind name string comparison.
  - Fixed a bug discarding added errors (`Context.AddValidationError`, `Context.AddValidationErrors`, `Context.AddArrayElementValidationErrors`) when the validator returned false.
  - `Context.AddValidationErrors` with a `nil` `*validation.Errors` no longer panics. It's now a no-op.
  - Fixed a bug with `Context.AddArrayElementValidationErrors` in nested arrays: the message was added to the highest parent instead of the tail of the path.
  - Fixed a bug with `Context.AddArrayElementValidationErrors` in n-dimensional arrays: the lang entry had the `.element` suffix several time, resulting in incorrect message being displayed to the client.
- goyave.Registrer doesn't require implementing Composable anymore
- Composable/Component logics has been removed
- parse middleware constructor with max upload size parameter
- parse middleware doesn't parse query a second time if it's already parsed
- auth
  - jwt authenticator:
    - now takes a `JWTService` as parameter directly and JWTService is exported
    - now takes variadic options if you want to customize the signing method and token source
    - now uses `jwt.SigningMethodHS256` as a default signing method if no signing method specified
    - sources the token from the Authorization: Bearer header by default if no `TokenSource` option is specified
    - now has a generic type parameter for the claims type, supporting custom claims and custom claims validation. Claims added to the request context will be of that type and the input tokens are expected to be compatible with it, otherwise they will be rejected.
    - `ClaimName` removed in favor of `jwt.Claims.GetSubject`.
    - added a human message for when the token has been rejected because it's used before it's "issued at" (`iat`). 
  - jwt controller now takes a `*JWTService` as parameter directly and JWTService is exported
  - `JWTService`:
    - `GetKey` removed, use `GetPrivateKey` or `GetPublicKey` instead
    - `GenerateTokenWithClaims` removed and consolidated with `GenerateToken`.
    - `GenerateToken` now takes a signing method and claims parameters instead of a username. It supports custom claims type and forward-compatible JWT generation options
    - `GenerateToken` now also sets the "issued at" (`iat`) claim.
    - The JWT service now caches parsed keys instead of raw keys. This avoids having to re-parse the keys for every single request. 
    - RSA and ECDSA public and private key parsing errors are now wrapped with errwrap.
    - Added `JWTService.ParseToken`, which exposes a way to benefit from the service's key management system for token parsing as well. Because the key function is unexported, the `JWTService` was limited to token generation only.
    - Added support for RSA-PSS and Ed25519 signing methods.
  - `Authenticator` interface:
    - Encourage the use of `goyave.ClientError`. `*errwrap.Error` is now considered a system error. Don't use panic inside authenticators anymore.
    - A new type `auth.UnauthorizedError` wraps `goyave.UnauthorizedError` and holds the necessary information to build the `WWW-Authenticate` header with full RFC compliance. It is now recommended for Authenticators to return an error built with `auth.NewUnauthorizedError` when authentication failed.
    - `WWW-Authenticate` header no longer contains the `charset="UTF-8"` parameter by default. Only the `BasicAuthenticator` and `ConfigBasicAuthenticator` add it explicitly. `JWTAuthenticator` now adds the `error` and `error_description` parameters to the header.
    - `SchemeAuthenticator` removed. The scheme is now reported by the `UnauthorizedError` returned by the `Authenticator` implementation.
    - `Unauthorizer.OnUnauthorized` now takes a `ClientError` as parameter instead of `error`. Implementations should use `err.Message()` instead of `err.Error()`.
  - config basic authenticator now takes a BasicConfig parameter
  - `UserService.FindByUsername` renamed to `UserService.GetBySubject`. The method is supposed to return a single record, according to Goyave naming conventions, it is supposed to start with "Get". The subject is not always a username so the "username" param has been renamed to "subject". `GetBySubject` now only accepts a string as input instead of `any`.
  - Default realm for the WWW-Autenticate header changed from "Authorization required" to "api".
- testutil
  - NewTestServer removed. NewTestServerWithOptions renamed NewTestServer.
  - NewTestServer doesn't load configuration from files anymore. It only loads the default values `config.LoadDefault()` (but replace port with 0 for auto assignment) if no Config is provided in the options.
  - NewTestRequest now sets the language to `lang.Default`.
  - NewTestServer uses `t.Context()` by default.
  - NewTestRequest now takes a context parameter
  - test server NewTestRequest uses the server's context
  - NewTestServer takes testutil.Options instead of goyave.Options.
  - UserFromContext now returns T instead of *T, making it compatible with interfaces.
- util/walk: `Path.Clone` now creates a new pointer for the name and index instead of copying the pointer of the original path directly.
- Improved documentation by using links
- Database:
  - Paginator: fetch query isn't executed anymore if the count query returns 0.
  - Database timeout plugin now works on Scan too. It doesn't work on Row() and Rows().
  - Database `New` and `NewWithConn` (formerly `NewFromDialector`) don't take a logger as parameter anymore. Logs are defined by config `database.Config.Debug` now.
  - Database `New` takes variadic Option for OpenTelemetry configuration. This may be extended in the future. (Logic: settings that cannot be serialized use this pattern, the rest use the regular config system)
  - Added helper Close to close the db used by a GORM instance.
  - Database logs now retrieve the slogger from the context.
  - Dialects have been renamed Drivers and are now structures implementing database.Driver. This allows the database package to open the connection itself for open telemetry driver wrapping. The DSN templating system is removed in favor of explicit DSN building. They are now registered with database.RegisterDriver instead of database.Register.
  - Gorm record not found error is now automatically joined with goyave.NotFoundError (client error).
  - Gorm decoupling. Other ORMs can be used as long as they implement a correct adapter for the Goyave features (timeout, unified logging, etc). Dialects are now associated with an ORM and detached from the driver.
  - New takes an ORM adapter as first parameter and returns the ORM type thanks to generics.
  - The dialect config entry becomes "Driver" and only indicates the SQL driver, not the ORM dialect. The ORM dialect is configured with the new entry "Dialect" inside the corresponding ORM adapter config.
  - Session implementations are now located into their respective ORM package instead of inside the util/session package. `session.GORM` becomes `gorm.NewSession`. `session.DB` becomes `gorm.DB`. (package database/orm/gorm)
  - `database.NewFromDialector` removed and replaced with database.NewWithConn. For use with postgres and gorm:
  ```go
  import (
    _ "goyave.dev/goyave/v6/database/driver/postgres"
	  gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
	  _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/postgres"
  )

  db, err := database.NewFromDialector(cfg, postgres.New(postgres.Config{Conn: conn}))
  // Becomes
  db, err := database.NewWithConn(conn, &gormAdapter.Adapter{}, cfg)
  ```
  The dialect used now depends on the `cfg.ORM.Dialect`. Make sure it is blank-imported in your test file.
  - Factory.Save removed. Use Generate followed by a simple insert using the ORM of your choice. Factory.BatchSize also removed as now unused.
  - Exist/Unique added for GORM: helpers to avoid having to implement simple exist/unique queries (especially for checking slices)
  - `Paginator` moved to the GORM adapter package.
- Common/Combined log formatters
  - fix nested quotes for the URL field
  - log.Context.Length is now int64 instead of int. It sources the value from response.Size() instead of counting itself.
- typeutil:
  - Convert doesn't use an intermediary buffer anymore, slightly improving performance in most common scenarios.
  - Convert now uses json v2
  - Convert now supports json v2 marshal/unmarshal options
- services
  - service container removed in favor of compile-time and explicit wiring. If a service is unavailable or doesn't implement the interface defined by the dependent, your projet won't compile. This is as opposed to using the container with which the type assertion is done at runtime and could generate panics.
- Response:
  - Response.JSON now uses json v2 and accepts variadic json options. JSON response bodies do not end with \n anymore as a result.
  - If Response.Error receives a ClientError, it won't return 500. Instead it builds a response based on the client error details. If the client error doesn't have a message specified, only set the status and let the status handler manage it (default behavior).
  - Added Response.Size to get the number of bytes written to the body
  - Removed WriteDBError in favor of response.Error and goyave.ClientError
- added ClientError which provide a way for services to return standardized client errors without leaking into the presentation / HTTP layer.
- OpenTelemetry integration:
  - Logs via slog
  - Tracing via server Options.TracerProvider
  - Propagation and baggage
  - Metrics
  - Database tracing using otelsql
- Request
  - Request.Now is now more accurate because the time is recorded earlier in the lifecycle.
  - NewRequest now sets the Request time to 0 instead of now.
  - New BodySize method to retrieve the request body size in bytes (lazily counted)
- Added NoOpHandler
- Added preload middleware
- `fsutil.GetFileExtension` removed. Use `strings.CutLast(filename, ".")` instead.
- language:
  - Language name and variant matching is now case-insensitive.
  - The first variant language loaded is also registered without it's subtag. For example, if you load "fr-FR", it will also be registered as "fr". This allows `DetectLanguage` to return a deterministic preferred language variant when no variant is provided.
- Comprehensive docs pass. Use doc links everywhere instead of backticks, filled gaps and fixed misleading comments.
- All components that were importing encoding/json now import encoding/json/v2
- cors: `WWW-Authenticate` is now in `ExposedHeaders` in the `Default` options.

TODO docs pass with links
TODO go over all TODOs/FIXMEs
TODO document how to use database.New with sqlmock (NewWithConn)
TODO deprecation notices for v5.
TODO update copier lib
TODO preload docs page
TODO testutil: document how to test log output and how to output logs to testing.T.Output
