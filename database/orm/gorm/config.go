package gorm

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"goyave.dev/goyave/v6/database"
	v "goyave.dev/goyave/v6/validation"
)

// Config the settings for GORM, matching [gorm.Config].
//
// Modifying these settings from code after the connection is open won't have any effect.
// If you want to update them programmatically, update from the [*gorm.DB] directly.
type Config struct {
	// Dialect the name of the GORM dialect (e.g.: "postgres")
	Dialect string
	// PrepareStmtMaxSize the max size for the prepared statement cache
	PrepareStmtMaxSize int
	// PrepareStmtTTL the prepared statement cache TTL (in seconds)
	PrepareStmtTTL                           int
	CreateBatchSize                          int
	PrepareStmt                              bool
	DryRun                                   bool
	SkipDefaultTransaction                   bool
	DisableNestedTransaction                 bool
	AllowGlobalUpdate                        bool
	FullSaveAssociations                     bool
	QueryFields                              bool
	PropagateUnscoped                        bool
	TranslateError                           bool
	DisableAutomaticPing                     bool
	DisableForeignKeyConstraintWhenMigrating bool
	IgnoreRelationshipsWhenMigrating         bool
}

var _ database.ORMConfig[Config] = (*Config)(nil)

func (Config) RuleSet() v.RuleSet {
	return v.RuleSet{
		{Path: v.CurrentElement, Rules: v.List{v.Required(), v.Object()}},
		{Path: "Dialect", Rules: v.List{v.Required(), v.String()}},
		{Path: "PrepareStmtMaxSize", Rules: v.List{v.Int(), v.Min(0)}},
		{Path: "PrepareStmtTTL", Rules: v.List{v.Int(), v.Min(0)}},
		{Path: "CreateBatchSize", Rules: v.List{v.Int(), v.Min(0)}},
		{Path: "PrepareStmt", Rules: v.List{v.Bool()}},
		{Path: "DryRun", Rules: v.List{v.Bool()}},
		{Path: "SkipDefaultTransaction", Rules: v.List{v.Bool()}},
		{Path: "DisableNestedTransaction", Rules: v.List{v.Bool()}},
		{Path: "AllowGlobalUpdate", Rules: v.List{v.Bool()}},
		{Path: "FullSaveAssociations", Rules: v.List{v.Bool()}},
		{Path: "QueryFields", Rules: v.List{v.Bool()}},
		{Path: "PropagateUnscoped", Rules: v.List{v.Bool()}},
		{Path: "TranslateError", Rules: v.List{v.Bool()}},
		{Path: "DisableAutomaticPing", Rules: v.List{v.Bool()}},
		{Path: "DisableForeignKeyConstraintWhenMigrating", Rules: v.List{v.Bool()}},
		{Path: "IgnoreRelationshipsWhenMigrating", Rules: v.List{v.Bool()}},
	}
}

func (Config) Default() Config {
	return Config{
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
}

func (Config) Convert(cfg *database.Config[Config]) (*gorm.Config, error) {
	var logger logger.Interface
	if cfg.Debug {
		logger = NewLogger()
	} else {
		logger = NewDiscardLogger()
	}
	return &gorm.Config{
		Logger:                                   logger,
		SkipDefaultTransaction:                   cfg.ORM.SkipDefaultTransaction,
		DryRun:                                   cfg.ORM.DryRun,
		PrepareStmt:                              cfg.ORM.PrepareStmt,
		PrepareStmtMaxSize:                       cfg.ORM.PrepareStmtMaxSize,
		PrepareStmtTTL:                           time.Duration(cfg.ORM.PrepareStmtTTL) * time.Second,
		DisableNestedTransaction:                 cfg.ORM.DisableNestedTransaction,
		AllowGlobalUpdate:                        cfg.ORM.AllowGlobalUpdate,
		DisableAutomaticPing:                     cfg.ORM.DisableAutomaticPing,
		DisableForeignKeyConstraintWhenMigrating: cfg.ORM.DisableForeignKeyConstraintWhenMigrating,
		IgnoreRelationshipsWhenMigrating:         cfg.ORM.IgnoreRelationshipsWhenMigrating,
		// DefaultContextTimeout: 0, // Handled by the timeout plugin
		// DefaultTransactionTimeout: 0, // Newly added option but also suffering from context leak
		FullSaveAssociations: cfg.ORM.FullSaveAssociations,
		QueryFields:          cfg.ORM.QueryFields,
		CreateBatchSize:      cfg.ORM.CreateBatchSize,
		TranslateError:       cfg.ORM.TranslateError,
		PropagateUnscoped:    cfg.ORM.PropagateUnscoped,
	}, nil
}
