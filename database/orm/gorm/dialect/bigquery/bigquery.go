package bigquery

import (
	"database/sql"

	"gorm.io/driver/bigquery"
	"gorm.io/gorm"
	gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
)

func init() {
	gormAdapter.RegisterDialect("bigquery", Open)
}

type Dialect struct{}

func Open(conn gorm.ConnPool) gorm.Dialector {
	return &bigquery.Dialector{
		Config: &bigquery.Config{
			PreferSimpleProtocol: false,
			Conn:                 conn.(*sql.DB),
		},
	}
}
