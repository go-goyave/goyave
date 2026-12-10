package database

import (
	"database/sql"
	"time"

	"go.opentelemetry.io/otel/metric"

	"goyave.dev/goyave/v6/util/errwrap"

	"github.com/XSAM/otelsql"
)

// OTelRegistrationKey key that can be used (depending on the ORM) to store the [metric.Registration]
// for later unregister on database close.
const OTelRegistrationKey = "goyave.otel.meter_registration"

// New create a new connection pool using the settings defined in the given configuration.
//
// In order to use a specific driver ("mysql", "sqlite3", ...), you must not
// forget to blank-import it in your main file.
//
//	import _ "goyave.dev/goyave/v6/database/driver/mysql"
//	import _ "goyave.dev/goyave/v6/database/driver/postgres"
//	import _ "goyave.dev/goyave/v6/database/driver/sqlite"
//	import _ "goyave.dev/goyave/v6/database/driver/mssql"
//	import _ "goyave.dev/goyave/v6/database/driver/clickhouse"
//	import _ "goyave.dev/goyave/v6/database/driver/bigquery"
func New[ORMType any, ORMCfg ORMConfig[ORMCfg]](adapter ORMAdapter[ORMType, ORMCfg], cfg *Config[ORMCfg], opts ...Option) (ORMType, error) {
	var zero ORMType
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	driver, ok := getDriver(cfg.Driver)
	if !ok {
		return zero, errwrap.Errorf("DB dialect %q not supported, forgotten import? (import goyave.dev/goyave/v6/database/driver/<name>)", cfg.Driver)
	}

	connector := connector{
		driver: driver.Driver(),
		dsn:    driver.DSN(cfg.DSNConfig),
	}

	if o.otelTraceProvier != nil {
		connector.driver = otelsql.WrapDriver(connector.driver, o.getOTelOptions(driver)...)
	}

	sqlDB := sql.OpenDB(connector)
	if err := initSQLDB(sqlDB, cfg); err != nil {
		_ = sqlDB.Close()
		return zero, errwrap.New(err)
	}

	var reg metric.Registration
	if o != nil && o.otelMeterProvider != nil {
		var err error
		reg, err = otelsql.RegisterDBStatsMetrics(sqlDB, o.getOTelOptions(driver)...)
		if err != nil {
			_ = sqlDB.Close()
			return zero, errwrap.New(err)
		}
	}

	db, err := adapter.Open(sqlDB, cfg, reg)
	if err != nil {
		_ = sqlDB.Close()
		return zero, errwrap.New(err)
	}

	return db, nil
}

// NewWithConn create a new ORM using the provided [*sql.DB] connection.
// This is mainly meant to be used in tests in order to use a mock database.
//
// OpenTelemetry options are ignored and no metrics are registered since the connection and driver are managed by the caller.
func NewWithConn[ORMType any, ORMCfg ORMConfig[ORMCfg]](conn *sql.DB, adapter ORMAdapter[ORMType, ORMCfg], cfg *Config[ORMCfg], opts ...Option) (ORMType, error) { // TODO test NewWithConn
	var zero ORMType
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	if err := initSQLDB(conn, cfg); err != nil {
		return zero, errwrap.New(err)
	}

	db, err := adapter.Open(conn, cfg, nil)
	if err != nil {
		return zero, errwrap.New(err)
	}

	return db, nil
}

func initSQLDB[T ORMConfig[T]](sqlDB *sql.DB, cfg *Config[T]) error {
	if sqlDB == nil {
		return nil
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConnections)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConnections)
	sqlDB.SetConnMaxLifetime(time.Duration(cfg.MaxLifetime) * time.Second)
	sqlDB.SetConnMaxIdleTime(time.Duration(cfg.MaxIdleTime) * time.Second)
	return nil
}
