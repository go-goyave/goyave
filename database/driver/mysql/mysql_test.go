package mysql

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
		Port:         3306,
		DatabaseName: "test_db",
		Username:     "johndoe",
		Password:     "secret",
		Options:      "ssl_mode=disable",
	}
	assert.Equal(t, "johndoe:secret@(127.0.0.1:3306)/test_db?ssl_mode=disable", dialect.DSN(cfg))

	assert.Equal(t, []attribute.KeyValue{semconv.DBSystemNameMySQL}, dialect.Attributes())
}
