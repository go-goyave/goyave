package mssql

import (
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
	gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
)

func init() {
	gormAdapter.RegisterDialect("mssql", Open)
}

func Open(conn gorm.ConnPool) gorm.Dialector {
	return sqlserver.New(sqlserver.Config{
		Conn: conn,
	})
}
