package postgres

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
)

func init() {
	gormAdapter.RegisterDialect("postgres", Open)
}

func Open(conn gorm.ConnPool) gorm.Dialector {
	return postgres.New(postgres.Config{
		PreferSimpleProtocol: false,
		WithoutQuotingCheck:  false,
		WithoutReturning:     false,
		Conn:                 conn,
	})
}
