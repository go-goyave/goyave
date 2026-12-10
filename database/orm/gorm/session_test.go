package gorm

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"goyave.dev/goyave/v6/database"
	"goyave.dev/goyave/v6/util/errwrap"
)

var (
	errAlreadyCommitted  = fmt.Errorf("transaction has already been committed")
	errAlreadyRolledBack = fmt.Errorf("transaction has already been rolled back")
)

type testKey struct{}

type testConnPool struct {
	gorm.ConnPool
	beginError      error
	testTxCommitter *testTxCommitter
}

func newTestConnPool() *testConnPool {
	return &testConnPool{
		testTxCommitter: &testTxCommitter{},
	}
}

func (c *testConnPool) BeginTx(_ context.Context, _ *sql.TxOptions) (gorm.ConnPool, error) {
	return c.testTxCommitter, c.beginError
}

type testTxCommitter struct {
	gorm.ConnPool
	commitError error
	committed   bool
	rolledback  bool
}

func (c *testTxCommitter) Commit() error {
	if c.committed {
		return errAlreadyCommitted
	}
	c.committed = true
	return c.commitError
}

func (c *testTxCommitter) Rollback() error {
	if c.rolledback {
		return errAlreadyRolledBack
	}
	c.rolledback = true
	return nil
}

func TestSession(t *testing.T) {
	defaultCfg := database.Config[Config]{}.Default()
	defaultCfg.Debug = false
	defaultCfg.ORM.DisableAutomaticPing = true
	baseCfg := &defaultCfg

	t.Run("New", func(t *testing.T) {
		dialectName, _ := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)

		opts := &sql.TxOptions{
			Isolation: sql.LevelReadCommitted,
			ReadOnly:  true,
		}
		session := NewSession(db, opts)

		assert.Equal(t, Session{
			ctx:       context.Background(),
			db:        db,
			TxOptions: opts,
		}, session)
	})

	t.Run("Manual", func(t *testing.T) {
		dialectName, _ := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		opts := &sql.TxOptions{
			Isolation: sql.LevelReadCommitted,
			ReadOnly:  true,
		}
		session := NewSession(db, opts)

		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		tx, err := session.Begin(ctx)
		require.NoError(t, err)
		assert.NotEqual(t, session, tx)
		assert.Equal(t, opts, tx.(Session).TxOptions)
		assert.Equal(t, tx.(Session).ctx, tx.Context())
		assert.Equal(t, "testvalue", tx.Context().Value(testKey{}))
		assert.Equal(t, tx.(Session).db, tx.Context().Value(dbKey{}))

		require.NoError(t, tx.Commit())
		assert.True(t, committer.testTxCommitter.committed)

		require.NoError(t, tx.Rollback())
		assert.True(t, committer.testTxCommitter.rolledback)
	})

	t.Run("Begin_error", func(t *testing.T) {
		dialectName, _ := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		beginErr := fmt.Errorf("begin error")
		committer := &testConnPool{
			beginError:      beginErr,
			testTxCommitter: &testTxCommitter{},
		}
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		tx, err := session.Begin(t.Context())
		require.ErrorIs(t, err, beginErr)
		assert.Nil(t, tx)

		err = session.Transaction(t.Context(), func(_ context.Context) error {
			return nil
		})
		require.ErrorIs(t, err, beginErr)
	})

	t.Run("Nested_manual", func(t *testing.T) {
		dialectName, dialector := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		tx, err := session.Begin(ctx)
		tx.(Session).db.Statement.Clauses["testclause"] = clause.Clause{} // Use this to check the nested db is based on the parent DB
		require.NoError(t, err)
		assert.NotNil(t, tx)

		subtx, err := session.Begin(tx.Context())
		require.NoError(t, err)
		assert.NotEmpty(t, subtx.(Session).savepoint)
		assert.Equal(t, subtx.(Session).savepoint, dialector.savepoint)
		assert.Equal(t, "testvalue", subtx.(Session).db.Statement.Context.Value(testKey{})) // Parent context is kept
		assert.Contains(t, subtx.(Session).db.Statement.Clauses, "testclause")              // Parent DB is used

		// subtx commit is no-op
		assert.NoError(t, subtx.Commit())
		assert.False(t, committer.testTxCommitter.committed)
		assert.NoError(t, tx.Commit())
		assert.True(t, committer.testTxCommitter.committed)

		// subtx only rolls back to savepoint
		assert.NoError(t, subtx.Rollback())
		assert.False(t, committer.testTxCommitter.rolledback)
		assert.Equal(t, subtx.(Session).savepoint, dialector.rolledbackTo)
		assert.NoError(t, tx.Rollback())
		assert.True(t, committer.testTxCommitter.rolledback)
	})

	t.Run("Nested_manual_DisableNestedTransactions", func(t *testing.T) {
		dialectName, dialector := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		db.DisableNestedTransaction = true
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		tx, err := session.Begin(ctx)
		tx.(Session).db.Statement.Clauses["testclause"] = clause.Clause{} // Use this to check the nested db is based on the parent DB
		require.NoError(t, err)
		assert.NotNil(t, tx)

		subtx, err := session.Begin(tx.Context())
		require.NoError(t, err)
		assert.NotEmpty(t, subtx.(Session).savepoint)
		assert.Equal(t, "testvalue", subtx.(Session).db.Statement.Context.Value(testKey{})) // Parent context is kept
		assert.Contains(t, subtx.(Session).db.Statement.Clauses, "testclause")              // Parent DB is used

		// no savepoint
		assert.Empty(t, dialector.savepoint)
		assert.NoError(t, subtx.Commit())
		assert.False(t, committer.testTxCommitter.committed) // subtx commit is no-op
		assert.NoError(t, tx.Commit())
		assert.True(t, committer.testTxCommitter.committed)

		assert.NoError(t, subtx.Rollback()) // subtx rollback is no-op because nested transactions are disabled
		assert.False(t, committer.testTxCommitter.rolledback)
		assert.Empty(t, dialector.rolledbackTo)
		assert.NoError(t, tx.Rollback())
		assert.True(t, committer.testTxCommitter.rolledback)
	})

	t.Run("Nested_Begin_error", func(t *testing.T) {
		savepointErr := fmt.Errorf("savepoint error")
		dialectName, dialector := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		dialector.savepointErr = savepointErr
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		tx, err := session.Begin(t.Context())
		require.NoError(t, err)

		subtx, err := session.Begin(tx.Context())
		assert.ErrorIs(t, err, savepointErr)
		assert.Nil(t, subtx)
	})

	t.Run("Transaction", func(t *testing.T) {
		dialectName, _ := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		var ctxValue any
		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		err = session.Transaction(ctx, func(ctx context.Context) error {
			ctxValue = ctx.Value(testKey{})
			db := ctx.Value(dbKey{})
			assert.NotNil(t, db)
			_, ok := db.(*gorm.DB)
			assert.True(t, ok)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, "testvalue", ctxValue)
		assert.True(t, committer.testTxCommitter.committed)
		assert.False(t, committer.testTxCommitter.rolledback)
	})

	t.Run("Nested_Transaction", func(t *testing.T) {
		dialectName, dialector := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		tx, err := session.Begin(ctx)
		tx.(Session).db.Statement.Clauses["testclause"] = clause.Clause{} // Use this to check the nested db is based on the parent DB
		require.NoError(t, err)
		assert.NotNil(t, tx)

		var savepoint string
		f := func(ctx context.Context) error {
			db := DB(ctx, nil)
			assert.Equal(t, savepoint, dialector.savepoint)
			assert.NotNil(t, db)
			assert.Contains(t, db.Statement.Clauses, "testclause") // Parent DB is used
			return nil
		}
		savepoint = fmt.Sprintf("sp%p", f)
		err = session.Transaction(tx.Context(), f)
		require.NoError(t, err)

		f = func(_ context.Context) error {
			return fmt.Errorf("rollback")
		}
		savepoint = fmt.Sprintf("sp%p", f)
		err = session.Transaction(tx.Context(), f)
		require.Error(t, err)
		assert.Equal(t, savepoint, dialector.rolledbackTo)
	})

	t.Run("Nested_Transaction_savepoint_err", func(t *testing.T) {
		dialectName, dialector := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		dialector.savepointErr = fmt.Errorf("savepoint err")
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		tx, err := session.Begin(ctx)
		require.NoError(t, err)

		err = session.Transaction(tx.Context(), func(_ context.Context) error {
			return nil
		})
		require.ErrorIs(t, err, dialector.savepointErr)
	})

	t.Run("Nested_Transaction_DisableNestedTransaction", func(t *testing.T) {
		dialectName, dialector := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		db.DisableNestedTransaction = true
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		tx, err := session.Begin(ctx)
		tx.(Session).db.Statement.Clauses["testclause"] = clause.Clause{} // Use this to check the nested db is based on the parent DB
		require.NoError(t, err)
		assert.NotNil(t, tx)

		err = session.Transaction(tx.Context(), func(ctx context.Context) error {
			db := DB(ctx, nil)
			assert.Empty(t, dialector.savepoint)
			assert.NotNil(t, db)
			assert.Contains(t, db.Statement.Clauses, "testclause") // Parent DB is used
			return nil
		})
		require.NoError(t, err)

		err = session.Transaction(tx.Context(), func(_ context.Context) error {
			return fmt.Errorf("rollback")
		})
		require.Error(t, err)
		assert.Empty(t, dialector.rolledbackTo)
	})

	t.Run("TransactionError", func(t *testing.T) {
		dialectName, _ := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		committer := newTestConnPool()
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		var ctxValue any
		ctx := context.WithValue(t.Context(), testKey{}, "testvalue")
		err = session.Transaction(ctx, func(ctx context.Context) error {
			ctxValue = ctx.Value(testKey{})
			return fmt.Errorf("test err")
		})
		require.Error(t, err)
		assert.Equal(t, errwrap.New(fmt.Errorf("test err")).Error(), err.Error())
		assert.Equal(t, "testvalue", ctxValue)
		assert.True(t, committer.testTxCommitter.rolledback)
		assert.False(t, committer.testTxCommitter.committed)
	})

	t.Run("Transaction_Commit_error", func(t *testing.T) {
		dialectName, _ := registerDummyDialect(t)
		cfg := *baseCfg
		cfg.ORM.Dialect = dialectName
		db, err := database.NewWithConn(nil, &Adapter{}, &cfg)
		require.NoError(t, err)
		commitErr := fmt.Errorf("commit error")
		committer := newTestConnPool()
		committer.testTxCommitter.commitError = commitErr
		db.Statement.ConnPool = committer
		session := NewSession(db, nil)

		err = session.Transaction(t.Context(), func(_ context.Context) error {
			return nil
		})
		require.ErrorIs(t, err, commitErr)
	})

	t.Run("DB", func(t *testing.T) {
		db := &gorm.DB{Statement: &gorm.Statement{}}
		fallback := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
		fallback.Set("fallback_identifier", true)

		valueCtx := context.WithValue(t.Context(), testKey{}, "testvalue")
		cases := []struct {
			ctx    context.Context
			expect func(t *testing.T, result *gorm.DB)
			desc   string
		}{
			{
				desc: "missing_from_context",
				ctx:  t.Context(),
				expect: func(t *testing.T, result *gorm.DB) {
					v, _ := result.Get("fallback_identifier")
					assert.True(t, v.(bool))
				},
			},
			{
				desc: "fallback",
				ctx:  valueCtx,
				expect: func(t *testing.T, result *gorm.DB) {
					v, _ := result.Get("fallback_identifier")
					assert.True(t, v.(bool))
					assert.Equal(t, "testvalue", result.Statement.Context.Value(testKey{}))
				},
			},
			{
				desc: "found",
				ctx:  context.WithValue(t.Context(), dbKey{}, db),
				expect: func(t *testing.T, result *gorm.DB) {
					_, isFallback := result.Get("fallback_identifier")
					assert.False(t, isFallback)
					assert.Same(t, db, result)
				},
			},
		}

		for _, c := range cases {
			t.Run(c.desc, func(t *testing.T) {
				db := DB(c.ctx, fallback)
				c.expect(t, db)
			})
		}
	})
}
