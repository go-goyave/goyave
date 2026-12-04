package sqlite

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
)

func init() {
	gormAdapter.RegisterDialect("sqlite3", Open)
}

func Open(conn gorm.ConnPool) gorm.Dialector {
	return sqlite.New(sqlite.Config{
		Conn: conn,
	})
}
