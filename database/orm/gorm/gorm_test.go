package gorm

import (
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/embedded"
	"gorm.io/gorm"
	"goyave.dev/goyave/v6/database"
)

type mockRegistration struct {
	embedded.Registration
	called bool
}

func (m *mockRegistration) Unregister() error {
	m.called = true
	return nil
}

var testConfig = &Config{
	Dialect:                                  testDialectName,
	SkipDefaultTransaction:                   true,
	PrepareStmtMaxSize:                       123,
	PrepareStmtTTL:                           123,
	CreateBatchSize:                          123,
	PrepareStmt:                              false,
	DryRun:                                   true,
	DisableNestedTransaction:                 true,
	AllowGlobalUpdate:                        true,
	DisableAutomaticPing:                     true,
	FullSaveAssociations:                     true,
	QueryFields:                              true,
	PropagateUnscoped:                        true,
	TranslateError:                           true,
	DisableForeignKeyConstraintWhenMigrating: true,
	IgnoreRelationshipsWhenMigrating:         true,
}

func TestAdapter(t *testing.T) {
	registerTestDialect(t)

	t.Run("OpenClose", func(t *testing.T) {
		baseCfg := database.Config[Config]{}.Default()
		baseCfg.DefaultReadQueryTimeoutMs = 123
		baseCfg.DefaultWriteQueryTimeoutMs = 123
		baseCfg.ORM = *testConfig

		adapter := &Adapter{}
		mockDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
		require.NoError(t, err)

		registration := &mockRegistration{}

		db, err := adapter.Open(mockDB, &baseCfg, registration)
		assert.NoError(t, err)

		// Requirement: configuration
		// Can't check log level (gorm logger unexported)
		assert.Equal(t, testConfig.SkipDefaultTransaction, db.SkipDefaultTransaction)
		assert.Equal(t, testConfig.AllowGlobalUpdate, db.AllowGlobalUpdate)
		assert.Equal(t, testConfig.CreateBatchSize, db.CreateBatchSize)
		assert.Equal(t, testConfig.DisableAutomaticPing, db.DisableAutomaticPing)
		assert.Equal(t, testConfig.DisableForeignKeyConstraintWhenMigrating, db.DisableForeignKeyConstraintWhenMigrating)
		assert.Equal(t, testConfig.DisableNestedTransaction, db.DisableNestedTransaction)
		assert.Equal(t, testConfig.DryRun, db.DryRun)
		assert.Equal(t, testConfig.FullSaveAssociations, db.FullSaveAssociations)
		assert.Equal(t, testConfig.IgnoreRelationshipsWhenMigrating, db.IgnoreRelationshipsWhenMigrating)
		assert.Equal(t, testConfig.PrepareStmt, db.PrepareStmt)
		assert.Equal(t, testConfig.PrepareStmtMaxSize, db.PrepareStmtMaxSize)
		assert.Equal(t, time.Duration(testConfig.PrepareStmtTTL)*time.Second, db.PrepareStmtTTL)
		assert.Equal(t, testConfig.PropagateUnscoped, db.PropagateUnscoped)
		assert.Equal(t, testConfig.QueryFields, db.QueryFields)
		assert.Equal(t, testConfig.TranslateError, db.TranslateError)

		// Cannot check the max open conns, idle conns and lifetime

		assert.Equal(t, testDialectName, db.Name())

		// Requirement: OpenTelemetry registration and unregistration
		regInDB, _ := db.Get(database.OTelRegistrationKey)
		assert.Same(t, registration, regInDB)

		// Requirement: timeout timeoutPlugin
		timeoutPlugin, ok := db.Plugins[(&TimeoutPlugin{}).Name()]
		if assert.True(t, ok) {
			timeoutPlugin, ok := timeoutPlugin.(*TimeoutPlugin)
			if assert.True(t, ok) {
				assert.Equal(t, 123*time.Millisecond, timeoutPlugin.ReadTimeout)
				assert.Equal(t, 123*time.Millisecond, timeoutPlugin.WriteTimeout)
			}
		}

		// Requirement: unified logger
		if assert.NotNil(t, db.Logger) {
			assert.IsType(t, &Logger{}, db.Logger)
		}

		// Requirement: error translation
		errorPlugin, ok := db.Plugins[(&ErrorTranslationPlugin{}).Name()]
		if assert.True(t, ok) {
			_, ok := errorPlugin.(*ErrorTranslationPlugin)
			assert.True(t, ok)
		}

		// Requirement: a simple query can be executed
		// DryRun mode needs to be disabled for this to work
		db.DryRun = false
		mock.ExpectQuery(regexp.QuoteMeta("SELECT 2*3 AS mult")).WillReturnRows(sqlmock.NewRows([]string{"mult"}).AddRow(6))
		var result int64
		err = db.Raw("SELECT 2*3 AS mult").Scan(&result).Error
		assert.NoError(t, err)
		assert.Equal(t, int64(6), result)

		// Requirement: close underlying DB
		mock.ExpectClose()
		assert.NoError(t, adapter.Close(db))
		assert.NoError(t, mock.ExpectationsWereMet())

		assert.True(t, registration.called)
	})

	t.Run("silent_logger", func(t *testing.T) {
		baseCfg := database.Config[Config]{}.Default()
		baseCfg.Debug = false
		baseCfg.ORM = *testConfig

		adapter := &Adapter{}
		mockDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
		require.NoError(t, err)

		db, err := adapter.Open(mockDB, &baseCfg, nil)
		assert.NoError(t, err)

		if assert.NotNil(t, db.Logger) {
			assert.IsType(t, &DiscardLogger{}, db.Logger)
		}

		mock.ExpectClose()
		assert.NoError(t, adapter.Close(db))
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("opentelemetry_disabled", func(t *testing.T) {
		baseCfg := database.Config[Config]{}.Default()
		baseCfg.Debug = false
		baseCfg.ORM = *testConfig

		adapter := &Adapter{}
		mockDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
		require.NoError(t, err)

		db, err := adapter.Open(mockDB, &baseCfg, nil)
		assert.NoError(t, err)

		_, ok := db.Get(database.OTelRegistrationKey)
		assert.False(t, ok)

		mock.ExpectClose()
		assert.NoError(t, adapter.Close(db))
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("unknown_dialect", func(t *testing.T) {
		baseCfg := database.Config[Config]{}.Default()
		baseCfg.ORM = *testConfig
		baseCfg.ORM.Dialect = "unknown"

		db, err := (&Adapter{}).Open(nil, &baseCfg, nil)
		require.Error(t, err)
		assert.ErrorContains(t, err, "GORM dialect \"unknown\" not supported, forgotten import? (import goyave.dev/goyave/v6/database/orm/gorm/dialect/<name>)")
		assert.Nil(t, db)
	})

	t.Run("close_nil_db", func(t *testing.T) {
		adapter := &Adapter{}
		assert.NoError(t, adapter.Close(nil))
	})
	t.Run("close_nil_db_statement", func(t *testing.T) {
		adapter := &Adapter{}
		assert.NoError(t, adapter.Close(&gorm.DB{Config: &gorm.Config{}}))
	})
	t.Run("close_nil_db_config", func(t *testing.T) {
		adapter := &Adapter{}
		assert.NoError(t, adapter.Close(&gorm.DB{Statement: &gorm.Statement{}}))
	})
	t.Run("close_invalid_db", func(t *testing.T) {
		adapter := &Adapter{}
		assert.NoError(t, adapter.Close(&gorm.DB{Statement: &gorm.Statement{}, Config: &gorm.Config{}}))
	})
}
