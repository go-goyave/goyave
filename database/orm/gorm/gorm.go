package gorm

import (
	"database/sql"
	"errors"
	"time"

	"go.opentelemetry.io/otel/metric"
	"gorm.io/gorm"
	"goyave.dev/goyave/v6/database"
	"goyave.dev/goyave/v6/util/errwrap"
)

// TODO almost always forced to use an alias for this package because the gorm.io/gorm package needs to be imported as well.

// Adapter for the GORM ORM, implementation of [database.ORMAdapter].
//
// In order to use a specific dialect ("mysql", "sqlite3", ...), you must not
// forget to blank-import it in your main file.
//
//	import _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/mysql"
//	import _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/postgres"
//	import _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/sqlite"
//	import _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/mssql"
//	import _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/clickhouse"
//	import _ "goyave.dev/goyave/v6/database/orm/gorm/dialect/bigquery"
type Adapter struct{}

var _ database.ORMAdapter[*gorm.DB, Config] = (*Adapter)(nil)

func (a Adapter) Open(conn *sql.DB, cfg *database.Config[Config], reg metric.Registration) (*gorm.DB, error) {
	gormCfg, err := cfg.ORM.Convert(cfg)
	if err != nil {
		return nil, errwrap.New(err)
	}

	open, ok := getDialect(cfg.ORM.Dialect)
	if !ok {
		return nil, errwrap.Errorf("GORM dialect %q not supported, forgotten import? (import goyave.dev/goyave/v6/database/orm/gorm/dialect/<name>)", cfg.ORM.Dialect)
	}

	db, err := gorm.Open(open(conn), gormCfg)
	if err != nil {
		return nil, errwrap.New(err)
	}

	// Store the registration in the GORM store so we can unregister on Close.
	if reg != nil {
		db.Statement.Settings.Store(database.OTelRegistrationKey, reg)
	}

	if err := a.initPlugins(db, cfg); err != nil {
		return db, errwrap.New(err)
	}

	return db, nil
}

func (Adapter) initPlugins(db *gorm.DB, cfg *database.Config[Config]) error {
	timeoutPlugin := &TimeoutPlugin{
		ReadTimeout:  time.Duration(cfg.DefaultReadQueryTimeoutMs) * time.Millisecond,
		WriteTimeout: time.Duration(cfg.DefaultWriteQueryTimeoutMs) * time.Millisecond,
	}
	if err := db.Use(timeoutPlugin); err != nil {
		return errwrap.New(err)
	}

	if err := db.Use(&ErrorTranslationPlugin{}); err != nil {
		return errwrap.New(err)
	}
	return nil
}

func (Adapter) Close(db *gorm.DB) error {
	if db == nil || db.Statement == nil || db.Config == nil {
		return nil
	}
	reg, ok := db.Get(database.OTelRegistrationKey)
	if ok {
		_ = reg.(metric.Registration).Unregister()
	}

	sqlDB, err := db.DB()
	if err != nil {
		if errors.Is(err, gorm.ErrInvalidDB) {
			return nil
		}
		return errwrap.New(err)
	}
	return errwrap.New(sqlDB.Close())
}
