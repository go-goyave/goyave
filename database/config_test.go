package database

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"goyave.dev/goyave/v6/validation"
)

func TestConfig(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		cfg := Config[mockORMConfig]{}
		want := Config[mockORMConfig]{
			Driver:                     "",
			Host:                       "",
			DatabaseName:               "",
			Username:                   "",
			Password:                   "",
			Options:                    "",
			Port:                       0,
			MaxOpenConnections:         20,
			MaxIdleConnections:         20,
			MaxLifetime:                300,
			MaxIdleTime:                0,
			DefaultReadQueryTimeoutMs:  20000, // 20s
			DefaultWriteQueryTimeoutMs: 40000, // 40s
			Debug:                      true,
			ORM:                        mockORMConfig{},
		}
		assert.Equal(t, want, cfg.Default())
	})

	t.Run("RuleSet", func(t *testing.T) {
		cfg := Config[mockORMConfig]{}

		wantPaths := []string{
			"", "Driver", "Host", "Port", "DatabaseName",
			"Username", "Password", "Options",
			"MaxOpenConnections", "MaxIdleConnections", "MaxLifetime", "MaxIdleTime",
			"DefaultReadQueryTimeoutMs", "DefaultWriteQueryTimeoutMs", "Debug", "ORM",
		}

		assert.Equal(t, wantPaths, lo.Map(cfg.RuleSet(), func(fr *validation.FieldRules, _ int) string { return fr.Path }))
	})
}
