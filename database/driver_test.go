package database

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

type mockSQLDriver struct {
	dsn string
}

func (d *mockSQLDriver) Open(dsn string) (driver.Conn, error) {
	d.dsn = dsn
	return &mockConn{}, nil
}

type mockConn struct {
	closed bool
}

func (c *mockConn) Prepare(_ string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}
func (c *mockConn) Close() error {
	c.closed = true
	return nil
}
func (c *mockConn) Begin() (driver.Tx, error) {
	return nil, errors.New("not supported")
}

type dummyDriver struct {
	driver      driver.Driver
	dsnOverride string
}

func (d dummyDriver) Attributes() []attribute.KeyValue {
	return []attribute.KeyValue{semconv.DBSystemNameOtherSQL}
}

func (d dummyDriver) DSN(cfg DSNConfig) string {
	if d.dsnOverride != "" {
		return d.dsnOverride
	}
	return fmt.Sprintf("host=%s port=%d name=%s username=%s password=%s %s", cfg.Host, cfg.Port, cfg.DatabaseName, cfg.Username, cfg.Password, cfg.Options)
}

func (d dummyDriver) Driver() driver.Driver {
	return d.driver
}

func TestRegisterDriver(t *testing.T) {
	t.Cleanup(func() {
		removeDriver(t, "driverName")
	})

	driver := &dummyDriver{}
	RegisterDriver("driverName", driver)
	registered, exists := getDriver("driverName")
	assert.True(t, exists)
	assert.Same(t, driver, registered)

	assert.Panics(t, func() {
		RegisterDriver("driverName", driver)
	})
}

func removeDriver(t *testing.T, name string) {
	t.Helper()
	driverMu.Lock()
	defer driverMu.Unlock()
	delete(drivers, name)
}
