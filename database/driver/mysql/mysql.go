package mysql

import (
	"database/sql/driver"
	"fmt"

	"github.com/go-sql-driver/mysql"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"goyave.dev/goyave/v6/database"
)

func init() {
	database.RegisterDriver("mysql", Driver{})
}

type Driver struct{}

func (Driver) Driver() driver.Driver {
	return &mysql.MySQLDriver{}
}

func (Driver) DSN(cfg database.DSNConfig) string {
	return fmt.Sprintf(
		"%s:%s@(%s:%d)/%s?%s",
		cfg.Username,
		cfg.Password,
		cfg.Host,
		cfg.Port,
		cfg.DatabaseName,
		cfg.Options,
	)
}

func (Driver) Attributes() []attribute.KeyValue {
	return []attribute.KeyValue{
		semconv.DBSystemNameMySQL,
	}
}
