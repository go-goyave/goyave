package postgres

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
		Host:         "127.0.0.1",
		Port:         5431,
		DatabaseName: "test_db",
		Username:     "johndoe",
		Password:     "secret",
		Options:      "ssl_mode=disable",
	}
	assert.Equal(t, "host=127.0.0.1 port=5431 user=johndoe dbname=test_db password=secret ssl_mode=disable", dialect.DSN(cfg))

	assert.Equal(t, []attribute.KeyValue{semconv.DBSystemNamePostgreSQL}, dialect.Attributes())
}
