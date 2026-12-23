package index

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// openCounting reports how often Open announced an upgrade, and the
// stored version at that moment.
func openCounting(t *testing.T, path string) (calls int, versionThen string) {
	t.Helper()
	ix, err := Open(path, BeforeUpgrade(func() {
		calls++
		db, err := sql.Open("sqlite", "file:"+path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		versionThen = dump(t, &Index{db: db}, `PRAGMA user_version`)
	}))
	if err != nil {
		t.Fatal(err)
	}
	ix.Close()
	return calls, versionThen
}

func TestUpgradeIsAnnouncedOnlyWhenThereIsDataToUpgrade(t *testing.T) {
	old := filepath.Join(t.TempDir(), "index.db")
	writeOldSchema(t, old)
	if calls, version := openCounting(t, old); calls != 1 || version != "0" {
		t.Errorf("old database: %d calls at version %q, want 1 before the upgrade", calls, version)
	}
	if calls, _ := openCounting(t, old); calls != 0 {
		t.Errorf("upgraded database announced again")
	}
	if calls, _ := openCounting(t, filepath.Join(t.TempDir(), "index.db")); calls != 0 {
		t.Errorf("new database announced an upgrade")
	}
	empty := filepath.Join(t.TempDir(), "index.db")
	writeOldSchema(t, empty)
	db, err := sql.Open("sqlite", "file:"+empty)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DELETE FROM messages`, `DELETE FROM messages_fts`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	if calls, _ := openCounting(t, empty); calls != 0 {
		t.Errorf("empty old database announced an upgrade")
	}
}

func TestFailedUpgradeSaysHowToRecover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	writeOldSchema(t, path)
	cause := errors.New("database or disk is full")
	beforeMigrationCommit = func() error { return cause }
	t.Cleanup(func() { beforeMigrationCommit = nil })
	_, err := Open(path)
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want the cause kept", err)
	}
	for _, want := range []string{"source logs are untouched", "start Trailmark again", "delete " + path} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestNewerDatabaseIsRefusedUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	ix, err := Open(path)
	if err == nil {
		ix.Close()
		t.Fatal("a newer database must not be opened")
	}
	for _, want := range []string{"newer version of Trailmark", "99", "Update Trailmark", path} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if got := dump(t, &Index{db: db}, `SELECT COUNT(*) FROM sqlite_master`); got != "0" {
		t.Errorf("refused database was written to: %s schema objects", got)
	}
}
