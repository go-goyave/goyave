package sqlite

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
)

func TestDialect(t *testing.T) {
	mockDB := &sql.DB{}
	dialector := Open(mockDB)
	require.NotNil(t, dialector)
	implDialector, ok := dialector.(*sqlite.Dialector)
	require.True(t, ok)
	assert.Same(t, mockDB, implDialector.Conn)
}
