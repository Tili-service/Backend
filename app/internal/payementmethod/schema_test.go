package payementmethod

import (
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Repository tests mock the database, so they cannot catch a model that
// drifts from the real schema. This test compares the bun model with the
// table created by the migrations.
func TestModelMatchesMigrationSchema(t *testing.T) {
	migration, err := os.ReadFile("../../database/migrations/000001_init_schema.up.sql")
	require.NoError(t, err)

	block := regexp.MustCompile(`(?s)CREATE TABLE payementmethod \((.*?)\);`).FindSubmatch(migration)
	require.NotNil(t, block, "payementmethod table not found in migration")

	var dbColumns []string
	for _, line := range strings.Split(string(block[1]), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) > 0 {
			dbColumns = append(dbColumns, fields[0])
		}
	}

	db, _ := setupMockDB(t)
	defer db.Close()
	table := db.Table(reflect.TypeOf((*PayementMethod)(nil)).Elem())
	var modelColumns []string
	for _, f := range table.Fields {
		modelColumns = append(modelColumns, f.Name)
	}

	sort.Strings(dbColumns)
	sort.Strings(modelColumns)
	assert.Equal(t, dbColumns, modelColumns)
	assert.Equal(t, "payment_method_id", table.PKs[0].Name)

	rename, err := os.ReadFile("../../database/migrations/000008_rename_paymentmethod_table.up.sql")
	require.NoError(t, err)
	assert.Contains(t, string(rename), "RENAME TO "+table.Name)
}
