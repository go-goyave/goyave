package sqlite

import (
	"database/sql/driver"
	"fmt"

	"github.com/mattn/go-sqlite3"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"goyave.dev/goyave/v6/database"
)

func init() {
	database.RegisterDriver("sqlite3", Driver{})
}

type Driver struct{}

func (Driver) Driver() driver.Driver {
	return &sqlite3.SQLiteDriver{}
}

func (Driver) DSN(cfg database.DSNConfig) string {
	return fmt.Sprintf(
		"file:%s?%s",
		cfg.DatabaseName,
		cfg.Options,
	)
}

func (Driver) Attributes() []attribute.KeyValue {
	return []attribute.KeyValue{
		semconv.DBSystemNameSQLite,
	}
}
