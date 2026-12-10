package gorm

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/utils/tests"
)

const (
	testDialectName  = "postgres"
	dummyDialectName = "dummy"
)

func registerTestDialect(t *testing.T) {
	t.Helper()

	if _, ok := dialects[testDialectName]; ok {
		return
	}

	RegisterDialect(testDialectName, func(conn gorm.ConnPool) gorm.Dialector {
		return postgres.New(postgres.Config{
			PreferSimpleProtocol: false,
			WithoutQuotingCheck:  false,
			WithoutReturning:     false,
			Conn:                 conn,
		})
	})
}

type dummyDialector struct {
	tests.DummyDialector
	savepointErr error
	rollbackErr  error

	savepoint    string
	rolledbackTo string
}

func (d *dummyDialector) SavePoint(_ *gorm.DB, name string) error {
	d.savepoint = name
	return d.savepointErr
}

func (d *dummyDialector) RollbackTo(_ *gorm.DB, name string) error {
	d.rolledbackTo = name
	return d.rollbackErr
}

func registerDummyDialect(t *testing.T) (string, *dummyDialector) {
	t.Helper()

	name := testDialectName + "_" + t.Name()

	dialector := &dummyDialector{}
	RegisterDialect(name, func(_ gorm.ConnPool) gorm.Dialector {
		return dialector
	})
	t.Cleanup(func() { removeDialect(t, name) })
	return name, dialector
}

func removeDialect(t *testing.T, name string) {
	t.Helper()
	dialectMu.Lock()
	defer dialectMu.Unlock()
	delete(dialects, name)
}

func TestRegisterDialect(t *testing.T) {
	t.Cleanup(func() {
		removeDialect(t, "dialectName")
	})

	dialector := &tests.DummyDialector{}
	dialect := func(_ gorm.ConnPool) gorm.Dialector {
		return dialector
	}
	RegisterDialect("dialectName", dialect)
	registered, exists := getDialect("dialectName")
	assert.True(t, exists)
	assert.Same(t, dialect(nil), registered(nil))

	assert.Panics(t, func() {
		RegisterDialect("dialectName", dialect)
	})
}
