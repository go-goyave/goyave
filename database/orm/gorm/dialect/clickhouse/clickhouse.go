package clickhouse

import (
	gormclickhouse "gorm.io/driver/clickhouse"
	"gorm.io/gorm"
	gormAdapter "goyave.dev/goyave/v6/database/orm/gorm"
)

func init() {
	gormAdapter.RegisterDialect("clickhouse", Open)
}

func Open(conn gorm.ConnPool) gorm.Dialector {
	return gormclickhouse.New(gormclickhouse.Config{
		Conn: conn,
	})
}
