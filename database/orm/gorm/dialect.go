package gorm

import (
	"sync"

	"gorm.io/gorm"
	"goyave.dev/goyave/v6/util/errwrap"
)

var (
	dialectMu sync.RWMutex

	dialects = map[string]Dialect{}
)

// Dialect function creating a [gorm.Dialector] from a raw SQL connection
// opened by the framework.
//
//	func Open(conn gorm.ConnPool) gorm.Dialector {
//		return postgres.New(postgres.Config{
//			Conn:                 conn,
//		})
//	}
type Dialect func(conn gorm.ConnPool) gorm.Dialector

// RegisterDialect register a GORM [Dialect]. Panics if a dialect with that name is already registered.
func RegisterDialect(name string, dialect Dialect) {
	dialectMu.Lock()
	defer dialectMu.Unlock()
	if _, ok := dialects[name]; ok {
		panic(errwrap.Errorf("GORM dialect %q already exists", name))
	}
	dialects[name] = dialect
}

func getDialect(name string) (Dialect, bool) {
	dialectMu.RLock()
	defer dialectMu.RUnlock()
	dialect, exists := dialects[name]
	return dialect, exists
}
