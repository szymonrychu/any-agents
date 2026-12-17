package store_test

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestAMigrationWithALowerNumberThanTheNewestIsStillApplied(t *testing.T) {
	url := storetest.EmptyURL(t)
	if err := store.Migrate(t.Context(), url); err != nil {
		t.Fatal(err)
	}
	pool, err := store.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(t.Context(), "DROP TABLE first_start; ALTER TABLE schedule_fires DROP COLUMN reason; DELETE FROM goose_db_version WHERE version_id = 13"); err != nil {
		t.Fatal(err)
	}
	if store.Ready(t.Context(), pool) == nil {
		t.Fatal("ready without a migration")
	}
	if err := store.Migrate(t.Context(), url); err != nil {
		t.Fatal(err)
	}
	if err := store.Ready(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
}
