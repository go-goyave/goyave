package gorm

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/database"
)

func prepareErrorTranslationTest(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	registerTestDialect(t)
	cfg := &database.Config[Config]{
		Dialect:                    testDialectName,
		DatabaseName:               fmt.Sprintf("errtranslate_test_%s", t.Name()),
		DefaultReadQueryTimeoutMs:  0, // Disable timeout for this test
		DefaultWriteQueryTimeoutMs: 0,
		MaxIdleConnections:         1,
		Debug:                      false,
		ORM:                        Config{}, // Disabling PrepareStmt is important to avoid errors caused by mock
	}

	adapter := &Adapter{}
	mockDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	require.NoError(t, err)

	db, err := database.NewWithConn(mockDB, adapter, cfg)
	if err != nil {
		_ = mockDB.Close()
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, adapter.Close(db))
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	return db, mock
}

func TestErrorTransaltionPlugin(t *testing.T) {
	t.Run("Callbacks", func(t *testing.T) {
		db, _ := prepareErrorTranslationTest(t)

		callbacks := db.Callback()

		assert.NotNil(t, callbacks.Create().Get(errorTranslationCallbackAfterName))
		assert.NotNil(t, callbacks.Query().Get(errorTranslationCallbackAfterName))
		assert.NotNil(t, callbacks.Delete().Get(errorTranslationCallbackAfterName))
		assert.NotNil(t, callbacks.Update().Get(errorTranslationCallbackAfterName))
		assert.NotNil(t, callbacks.Row().Get(errorTranslationCallbackAfterName))
		assert.NotNil(t, callbacks.Raw().Get(errorTranslationCallbackAfterName))
	})

	t.Run("not_found_error_translated", func(t *testing.T) {
		db, mock := prepareErrorTranslationTest(t)
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT "id" FROM "test_users" WHERE "email" = $1 ORDER BY "test_users"."id" LIMIT $2`)).
			WithArgs("johndoe@example.org", 1).
			WillReturnError(gorm.ErrRecordNotFound)

		user := &TestUser{}
		err := db.Select("id").Where("email", "johndoe@example.org").First(&user).Error
		assert.ErrorIs(t, err, goyave.ErrNotFound)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	})
}
