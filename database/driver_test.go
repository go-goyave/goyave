package database

import (
	"database/sql/driver"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

type dummyDriver struct {
	name   string
	driver driver.Driver
}

func (d dummyDriver) Attributes() []attribute.KeyValue {
	return []attribute.KeyValue{semconv.DBSystemNameOtherSQL}
}

func (d dummyDriver) DSN(_ DSNConfig) string {
	return d.name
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
