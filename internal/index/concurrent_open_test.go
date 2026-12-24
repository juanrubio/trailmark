package index

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Several copies start at once, as when a terminal restores its panes.
func TestCopiesStartingTogetherAllOpen(t *testing.T) {
	root := t.TempDir()
	for round := range 40 {
		path := filepath.Join(root, strings.Repeat("r", round+1), "index.db")
		var wg sync.WaitGroup
		errs := make([]error, 4)
		start := make(chan struct{})
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				ix, err := Open(path)
				if err == nil {
					err = ix.Close()
				}
				errs[i] = err
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
}

// Another copy holds the write lock for the whole upgrade.
func TestOpenWhileAnotherCopyUpgradesSaysWhatToDo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	writeOldSchema(t, path)
	other, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	if _, err := other.Exec(`BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	announced := 0
	ix, err := Open(path, BeforeUpgrade(func() { announced++ }))
	if err == nil {
		ix.Close()
		t.Fatal("opened an index that is locked")
	}
	msg := err.Error()
	if !strings.Contains(msg, "another copy of Trailmark") || !strings.Contains(msg, "start Trailmark again") || strings.Contains(msg, "delete") {
		t.Errorf("error %q", msg)
	}
	if took := time.Since(start); took > 8*time.Second || announced > 1 {
		t.Errorf("gave up after %v, announced %d times", took, announced)
	}
	// Nothing is left behind that would hold the index.
	if _, err := other.Exec(`COMMIT`); err != nil {
		t.Fatal(err)
	}
	ix, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ix.Close()
}

func TestOnlyALockedIndexIsRetried(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if ix, err := Open(path); err == nil {
		ix.Close()
		t.Fatal("opened a file that is no database")
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("retried for %v", took)
	}
}
