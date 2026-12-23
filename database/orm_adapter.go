package database

import (
	"database/sql"

	"go.opentelemetry.io/otel/metric"
)

// ORMAdapter is an abstraction for [New] and [NewWithConn] ORM-wrapped connections.
// The adapter is responsible for configuring the ORM according to Goyave's requirements:
//   - Providing all possible configuration for the ORM via the `CfgType` and applying them on [ORMAdapter.Open].
//   - Hooking the ORM's internal logger to the unified slogger using the [goyave.dev/goyave/v6/slogx] package.
//   - Honoring the [Config.Debug] flag. If the flag is true, all executed queries should be logged in the unified slogger.
//   - Honoring the [Config.DefaultReadQueryTimeoutMs] and [Config.DefaultWriteQueryTimeoutMs].
//   - Translating "not found" errors into [goyave.dev/goyave/v6.NotFound] errors. The original error should be preserved using [errors.Join].
//   - Closing and cleaning up both the ORM resources and the [*sql.DB].
//   - Unregistering the OpenTelemetry [metric.Registration] on close.
//
// For complete ORM support, the ORM adapter package should also provide implementation of:
//   - the [goyave.dev/goyave/v6/util/session.Session] interface
//   - a paginator
//   - an "exist" and "unique" database helpers for checking the existence of records, supporting single check and slice checks
type ORMAdapter[T any, CfgType ORMConfig[CfgType]] interface {
	// Open create a new pre-configured instance of the ORM.
	Open(conn *sql.DB, cfg *Config[CfgType], reg metric.Registration) (T, error)
	// Close the underlying [*sql.DB] and associated resources.
	// This method is also responsible for cleanup and calling [metric.Registration.Unregister].
	Close(db T) error
}
