package gorm

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"goyave.dev/goyave/v6/validation"
)

func TestConfig(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		cfg := Config{}
		want := Config{
			Dialect:                                  "",
			PrepareStmtMaxSize:                       0,
			PrepareStmtTTL:                           0,
			CreateBatchSize:                          1000,
			PrepareStmt:                              true,
			DryRun:                                   false,
			SkipDefaultTransaction:                   false,
			DisableNestedTransaction:                 false,
			AllowGlobalUpdate:                        false,
			FullSaveAssociations:                     false,
			QueryFields:                              false,
			PropagateUnscoped:                        false,
			TranslateError:                           false,
			DisableAutomaticPing:                     false,
			DisableForeignKeyConstraintWhenMigrating: false,
			IgnoreRelationshipsWhenMigrating:         false,
		}
		assert.Equal(t, want, cfg.Default())
	})

	t.Run("RuleSet", func(t *testing.T) {
		cfg := Config{}

		wantPaths := []string{
			"", "Dialect", "PrepareStmtMaxSize", "PrepareStmtTTL", "CreateBatchSize",
			"PrepareStmt", "DryRun", "SkipDefaultTransaction", "DisableNestedTransaction",
			"AllowGlobalUpdate", "FullSaveAssociations", "QueryFields", "PropagateUnscoped",
			"TranslateError", "DisableAutomaticPing",
			"DisableForeignKeyConstraintWhenMigrating", "IgnoreRelationshipsWhenMigrating",
		}

		assert.Equal(t, wantPaths, lo.Map(cfg.RuleSet(), func(fr *validation.FieldRules, _ int) string { return fr.Path }))
	})
}
