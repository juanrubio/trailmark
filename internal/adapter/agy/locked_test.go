package agy_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter/agy"
)

// An immutable read ignores the write-ahead log, so it must not stand
// in for a database that is locked with rows still in that log.
func TestLockedSummariesAreReportedNotReadStale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conversation_summaries.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode=WAL`,
		`CREATE TABLE conversation_summaries (conversation_id TEXT, title TEXT, workspace_uris TEXT, parent_conversation_id TEXT, nesting_depth INTEGER)`,
		`PRAGMA wal_checkpoint(TRUNCATE)`,
		`PRAGMA locking_mode=EXCLUSIVE`,
		`INSERT INTO conversation_summaries VALUES ('a', 'Title', '["file:///work/private"]', '', 0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	got, err := agy.LoadSummaries(path)
	if err == nil {
		t.Fatalf("LoadSummaries = %+v with no error, want the lock reported", got)
	}
}
