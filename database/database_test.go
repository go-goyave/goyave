package database

import (
	"database/sql"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/XSAM/otelsql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"goyave.dev/goyave/v6/validation"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

type mockORMConfig struct{}

func (m mockORMConfig) Default() mockORMConfig {
	return mockORMConfig{}
}

func (m mockORMConfig) RuleSet() validation.RuleSet {
	return validation.RuleSet{
		{Path: validation.CurrentElement, Rules: validation.List{validation.Object()}},
	}
}

type mockORMAdapter struct {
	reg metric.Registration
	cfg *Config[mockORMConfig]
}

func (m *mockORMAdapter) Close(db *sql.DB) error {
	if m.reg != nil {
		_ = m.reg.Unregister()
	}
	return db.Close()
}

func (m *mockORMAdapter) Open(conn *sql.DB, cfg *Config[mockORMConfig], reg metric.Registration) (*sql.DB, error) {
	m.reg = reg
	m.cfg = cfg
	// We return the conn as-is because in this test we don't need an actual ORM instance.
	return conn, nil
}

var testConnectionConfig = &Config[mockORMConfig]{
	Driver:                     "dummy",
	Host:                       "localhost",
	Port:                       5432,
	DatabaseName:               "dbname",
	Username:                   "user",
	Password:                   "secret",
	Options:                    "option=value",
	MaxOpenConnections:         123,
	MaxIdleConnections:         123,
	MaxLifetime:                123,
	MaxIdleTime:                123,
	DefaultReadQueryTimeoutMs:  123,
	DefaultWriteQueryTimeoutMs: 123,
	Debug:                      true,
	ORM:                        mockORMConfig{},
}

func TestDatabase(t *testing.T) {
	t.Run("New", func(t *testing.T) {
		sqlDriver := &mockSQLDriver{}
		RegisterDriver("dummy", &dummyDriver{driver: sqlDriver})
		t.Cleanup(func() { removeDriver(t, "dummy") })

		adapter := &mockORMAdapter{}
		db, err := New(adapter, testConnectionConfig) // Options currently only matter for OpenTelemetry so we don't test them here.
		require.NoError(t, err)
		assert.NotNil(t, db)

		// At this point the connector hasn't been called
		// Ping to force calling Open
		require.NoError(t, db.Ping())

		// Now that the mock connection is "open", we can check the DSN that was used matches the given config.
		assert.Equal(t, "host=localhost port=5432 name=dbname username=user password=secret option=value", sqlDriver.dsn)
		assert.Equal(t, testConnectionConfig, adapter.cfg)

		assert.Equal(t, 123, db.Stats().MaxOpenConnections)
		// Cannot check the max idle conns and lifetime
		// We assume they've been set too since max open conn was set

		require.NoError(t, adapter.Close(db))
	})

	t.Run("NewWithConn", func(t *testing.T) {
		sqlDriver := &mockSQLDriver{}
		conn := sql.OpenDB(connector{driver: sqlDriver, dsn: t.Name()})

		adapter := &mockORMAdapter{}
		db, err := NewWithConn(conn, adapter, testConnectionConfig) // Options currently only matter for OpenTelemetry so we don't test them here.
		require.NoError(t, err)
		assert.NotNil(t, db)
		assert.Same(t, conn, db) // The mockORMAdapter returns the conn as-is.

		// At this point the connector hasn't been called
		// Ping to force calling Open
		require.NoError(t, db.Ping())

		// Now that the mock connection is "open", we can check the DSN that was used matches the given config.
		assert.Equal(t, t.Name(), sqlDriver.dsn)
		assert.Equal(t, testConnectionConfig, adapter.cfg)

		assert.Equal(t, 123, db.Stats().MaxOpenConnections)
		// Cannot check the max idle conns and lifetime
		// We assume they've been set too since max open conn was set

		require.NoError(t, adapter.Close(db))
	})

	t.Run("New_unknown_driver", func(t *testing.T) {
		cfg := &Config[mockORMConfig]{
			Driver: "notadriver",
			Debug:  false,
		}
		db, err := New(&mockORMAdapter{}, cfg)
		assert.Nil(t, db)
		require.Error(t, err)
		assert.ErrorContains(t, err, "DB driver \"notadriver\" not supported, forgotten import? (import goyave.dev/goyave/v6/database/driver/<name>)")
	})

	t.Run("OpenTelemetry", func(t *testing.T) {
		meterReader := sdkmetric.NewManualReader()
		meterProvider := sdkmetric.NewMeterProvider(
			sdkmetric.WithReader(meterReader),
		)

		spanRecorder := tracetest.NewSpanRecorder()
		traceProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSpanProcessor(spanRecorder),
		)

		t.Cleanup(func() {
			_ = meterProvider.Shutdown(t.Context())
			_ = traceProvider.Shutdown(t.Context())
		})

		// We use t.Name() as DSN / identifier for the mock
		// When New opens the database using dummyDialect, it will use this DSN, connecting the dots
		// between the mock and the newly created *sql.DB.
		// The *sql.DB returned when opening with New should be mockDB.
		mockDB, mock, err := sqlmock.NewWithDSN(t.Name(), sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
		require.NoError(t, err)

		RegisterDriver("dummy", &dummyDriver{dsnOverride: t.Name(), driver: mockDB.Driver()})
		t.Cleanup(func() {
			removeDriver(t, "dummy")
		})
		t.Cleanup(func() {
			assert.NoError(t, mock.ExpectationsWereMet())
		})

		mock.ExpectQuery(regexp.QuoteMeta("SELECT 1")).WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))

		cfg := &Config[mockORMConfig]{
			Driver:             "dummy",
			DatabaseName:       "database_test.db",
			MaxIdleConnections: 1,
			Debug:              false,
			ORM:                mockORMConfig{},
		}

		adapter := &mockORMAdapter{}
		db, err := New(
			adapter,
			cfg,
			WithTraceProvider(traceProvider),
			WithMeterProvider(meterProvider),
			WithOpenTelemetryOptions(otelsql.WithAttributes(attribute.Bool("test", true))),
		)
		require.NoError(t, err)
		require.NotNil(t, db)

		dst := int64(0)
		rows, err := db.QueryContext(t.Context(), "SELECT 1")
		require.NoError(t, err)
		rows.Next()
		require.NoError(t, rows.Scan(&dst))
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close()) //nolint:sqlclosecheck // We want to close rows before asserting the spans. The sql.rows span is finished when rows are closed.
		assert.Equal(t, int64(1), dst)

		spans := spanRecorder.Ended()
		if assert.Len(t, spans, 2) { // sql.conn.query + sql.rows
			querySpan := spans[0]

			assert.Equal(t, string(otelsql.MethodConnQuery), querySpan.Name())

			attrs := querySpan.Attributes()
			assert.Contains(t, attrs, semconv.DBSystemNameOtherSQL)
			assert.Contains(t, attrs, attribute.Bool("test", true))

			rowsSpan := spans[1]
			assert.Equal(t, string(otelsql.MethodRows), rowsSpan.Name())

			attrs = rowsSpan.Attributes()
			assert.Contains(t, attrs, semconv.DBSystemNameOtherSQL)
			assert.Contains(t, attrs, attribute.Bool("test", true))

			// No need for more assertions on the span, it would be like re-testing the entire otelsql instrumentation.
		}

		var metrics metricdata.ResourceMetrics
		require.NoError(t, meterReader.Collect(t.Context(), &metrics))
		assert.NotEmpty(t, metrics.ScopeMetrics)
		// No need for more assertions on the metrics, it would be like re-testing the entire otelsql instrumentation.

		mock.ExpectClose()
		assert.NoError(t, adapter.Close(db)) // Should unregister the meter
	})
}
