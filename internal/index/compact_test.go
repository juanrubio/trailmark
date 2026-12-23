package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func diskBytes(t *testing.T, path string) int64 {
	t.Helper()
	var total int64
	for _, suffix := range []string{"", "-wal"} {
		info, err := os.Stat(path + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	return total
}

func bulkIndex(t *testing.T) (*Index, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "index.db")
	ix := openInternal(t, path)
	text := strings.Repeat("synthetic transcript filler ", 2000)
	for _, p := range []string{"/logs/a", "/logs/b", "/logs/c", "/logs/d"} {
		if err := ix.Upsert(context.Background(), textSession(p, text, text, text, text), 1, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return ix, path
}

func TestClearThenCompactReturnsDiskSpace(t *testing.T) {
	ctx := context.Background()
	ix, path := bulkIndex(t)
	full := diskBytes(t, path)
	if err := ix.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ix.Compact(ctx); err != nil {
		t.Fatal(err)
	}
	if got := diskBytes(t, path); got > 128<<10 || got >= full/4 {
		t.Fatalf("database holds %d bytes after clearing, was %d", got, full)
	}
	// The cleared index is still usable.
	if err := ix.Upsert(ctx, textSession("/logs/e", "fresh needle"), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	assertAligned(t, ix)
	if hits, err := ix.SearchContent(ctx, "needle", 5); err != nil || len(hits) != 1 {
		t.Fatalf("hits = %v, %v", hits, err)
	}
}

// A reader still holding the old pages stops the log being truncated;
// that must not pass for success.
func TestCompactReportsThatItCouldNotFinish(t *testing.T) {
	ctx := context.Background()
	ix, _ := bulkIndex(t)
	tx, err := ix.reader.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if err := ix.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ix.Compact(ctx); err == nil {
		t.Fatal("Compact must report that it did not finish")
	}
}
