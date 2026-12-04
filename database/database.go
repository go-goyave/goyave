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

	dialect, ok := drivers[cfg.Dialect]
	if !ok {
		return zero, errwrap.Errorf("DB dialect %q not supported, forgotten import?", cfg.Dialect)
	}

	connector := connector{
		driver: dialect.Driver(),
		dsn:    dialect.DSN(cfg.DSNConfig),
	}

	if o.otelTraceProvier != nil {
		connector.driver = otelsql.WrapDriver(connector.driver, o.getOTelOptions(dialect)...)
	}

	sqlDB := sql.OpenDB(connector)
	if err := initSQLDB(sqlDB, cfg); err != nil {
		_ = sqlDB.Close()
		return zero, errwrap.New(err)
	}

	var reg metric.Registration
	if o != nil && o.otelMeterProvider != nil {
		var err error
		reg, err = otelsql.RegisterDBStatsMetrics(sqlDB, o.getOTelOptions(dialect)...)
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

// TODO NewFromDialector create a new connection pool from a [gorm.Dialector] and using the settings
// defined in the given configuration.
//
// This can be used in tests to create a mock connection pool.
//
// Note that connections opened using this function cannot use OpenTelemetry unless you open the
// underlying [gorm.ConnPool] manually with [otelsql.Open] or [otelsql.WrapDriver].
// func NewFromDialector(cfg *Config[GORMConfig], dialector gorm.Dialector) (*gorm.DB, error) {
// 	ormCfg, err := cfg.ORM.Convert(cfg)
// 	if err != nil {
// 		return nil, errwrap.New(err)
// 	}
// 	db, err := gorm.Open(dialector, ormCfg)
// 	if err != nil {
// 		return nil, errwrap.New(err)
// 	}

// 	if err := initPlugins(cfg, db); err != nil {
// 		return db, errwrap.New(err)
// 	}

// 	return db, initSQLDB(cfg, db, nil, nil)
// }

func initSQLDB[T ORMConfig[T]](sqlDB *sql.DB, cfg *Config[T]) error {
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConnections)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConnections)
	sqlDB.SetConnMaxLifetime(time.Duration(cfg.MaxLifetime) * time.Second)
	sqlDB.SetConnMaxIdleTime(time.Duration(cfg.MaxIdleTime) * time.Second)
	return nil
}
