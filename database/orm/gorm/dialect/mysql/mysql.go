package mysql

import (
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
)

func init() {
	gormAdapter.RegisterDialect("mysql", Open)
}

func Open(conn gorm.ConnPool) gorm.Dialector {
	return gormmysql.New(gormmysql.Config{
		Conn: conn,
	})
}
