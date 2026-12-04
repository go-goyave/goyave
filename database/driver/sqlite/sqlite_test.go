package sqlite

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"goyave.dev/goyave/v6/database"
)

func TestDriver(t *testing.T) {
	dialect := &Dialect{}

	cfg := database.DSNConfig{
		DatabaseName: "test_db",
		Options:      "mode=memory",
		// Below options should be ignored, not relevant for SQLite
		Host:     "127.0.0.1",
		Port:     5431,
		Username: "johndoe",
		Password: "secret",
	}
	assert.Equal(t, "file:test_db?mode=memory", dialect.DSN(cfg))

	assert.Equal(t, []attribute.KeyValue{semconv.DBSystemNameSQLite}, dialect.Attributes())
}
