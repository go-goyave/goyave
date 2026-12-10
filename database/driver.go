package database

import (
	"context"
	"database/sql/driver"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"goyave.dev/goyave/v6/util/errwrap"
)

var (
	driverMu sync.RWMutex

	drivers = map[string]Driver{}
)

// Driver provides information and implementations needed to open a database connection pool.
//
// Thanks to this interface, [New] can automatically setup OpenTelemetry for the SQL driver if
// trace/meter providers are given as [Option].
type Driver interface {
	Driver() driver.Driver
	// DSN generate a connection string from the provided configuration.
	DSN(cfg DSNConfig) string
	// Attributes return the OpenTelemtry attributes the tracer/meters will be initialized with.
	// It MUST include the "db.system.name" attribute.
	Attributes() []attribute.KeyValue
}

// RegisterDriver register a [Driver]. Panics if a driver with that name is already registered.
func RegisterDriver(name string, dialect Driver) {
	driverMu.Lock()
	defer driverMu.Unlock()
	if _, ok := drivers[name]; ok {
		panic(errwrap.Errorf("driver %q already exists", name))
	}
	drivers[name] = dialect
}

func getDriver(name string) (Driver, bool) {
	driverMu.RLock()
	defer driverMu.RUnlock()
	dialect, exists := drivers[name]
	return dialect, exists
}

type connector struct {
	driver driver.Driver
	dsn    string
}

func (c connector) Connect(_ context.Context) (driver.Conn, error) {
	conn, err := c.driver.Open(c.dsn)
	if err != nil {
		return nil, errwrap.New(err)
	}
	return conn, nil
}

func (c connector) Driver() driver.Driver {
	return c.driver
}
