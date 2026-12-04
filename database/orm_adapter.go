package database

import (
	"database/sql"

	"go.opentelemetry.io/otel/metric"
)

// TODO docs
// Constraints to respect: timeout plugin, close metric.Registration, Close impl, unified logger, error translation
type ORMAdapter[T any, CfgType ORMConfig[CfgType]] interface {
	Open(conn *sql.DB, cfg *Config[CfgType], reg metric.Registration) (T, error)
	// Close the underlying [*sql.DB] and associated resources.
	// This method is also responsible for cleanup and calling [metric.Registration.Unregister].
	Close(db T) error
}
