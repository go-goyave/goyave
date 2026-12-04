package bigquery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/attribute"
	"goyave.dev/goyave/v6/database"
)

func TestDriver(t *testing.T) {
	dialect := &Dialect{}

	cfg := database.DSNConfig{
		DatabaseName: "projectID/eu-west1/dataset",
		Options:      "ssl_mode=disable",
		// Below options should be disabled
		Host:     "127.0.0.1",
		Port:     5431,
		Username: "johndoe",
		Password: "secret",
	}
	assert.Equal(t, "bigquery://projectID/eu-west1/dataset?ssl_mode=disable", dialect.DSN(cfg))

	assert.Equal(t, []attribute.KeyValue{dbSystemNameBigquery}, dialect.Attributes())
}
