package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/model"
)

func openInternal(t *testing.T, path string) *Index {
	t.Helper()
	ix, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	return ix
}

func textSession(path string, texts ...string) *model.Session {
	s := &model.Session{Provider: model.ProviderCodex, ID: path, SourcePath: path, Store: "/logs"}
	for i, text := range texts {
		s.Messages = append(s.Messages, model.Message{Seq: i + 1, Role: "user", Kind: "message", Text: text})
	}
	return s
}

// dump returns one "source#seq=text" line per row of a query.
func dump(t *testing.T, ix *Index, query string) string {
	t.Helper()
	rows, err := ix.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

// assertAligned checks that every non-empty message has exactly one
// search row, stored under the message's own rowid.
func assertAligned(t *testing.T, ix *Index) {
	t.Helper()
	want := dump(t, ix, `SELECT rowid || ':' || source_path || '#' || seq || '=' || text FROM messages WHERE text <> '' ORDER BY rowid`)
	got := dump(t, ix, `SELECT rowid || ':' || source_path || '#' || seq || '=' || text FROM messages_fts ORDER BY rowid`)
	if got != want {
		t.Fatalf("search rows do not line up with messages\n--- messages\n%s\n--- messages_fts\n%s", want, got)
	}
}

// Save and remove must not depend on index size. An FTS5 table can
// only be narrowed by rowid or MATCH, so any other delete reads every
// row: the plan's virtual table index string is then empty.
func TestDeleteByPathDoesNotScanTheIndex(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	for _, stmt := range deleteTranscriptStmts {
		rows, err := ix.db.Query(`EXPLAIN QUERY PLAN `+stmt, "/logs/a.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		for _, line := range plan {
			fullFTS := strings.Contains(line, "VIRTUAL TABLE INDEX") && strings.HasSuffix(line, ":")
			fullTable := strings.HasPrefix(line, "SCAN") && !strings.Contains(line, "VIRTUAL TABLE")
			if fullFTS || fullTable {
				t.Errorf("%s\nreads the whole table: %v", stmt, plan)
			}
		}
	}
}

func TestSearchRowsFollowMessagesThroughRewrites(t *testing.T) {
	ctx := context.Background()
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	save := func(s *model.Session) {
		t.Helper()
		if err := ix.Upsert(ctx, s, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		assertAligned(t, ix)
	}
	save(textSession("/logs/a", "alpha one", "", "alpha three"))
	save(textSession("/logs/b", "", "beta two"))
	// The newest rows go away and their rowids are handed out again.
	save(textSession("/logs/b", "beta shorter"))
	save(textSession("/logs/a", "alpha rewritten", "alpha added", "", "alpha four"))
	if err := ix.Remove(ctx, "/logs/a"); err != nil {
		t.Fatal(err)
	}
	assertAligned(t, ix)
	save(textSession("/logs/c", "gamma", ""))
	save(textSession("/logs/a", "alpha back"))
	for query, want := range map[string]int{"alpha": 1, "beta": 1, "gamma": 1} {
		hits, err := ix.SearchContent(ctx, query, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != want {
			t.Errorf("%s: %d hits, want %d", query, len(hits), want)
		}
	}
}

// writeOldSchema builds a database as released before search rows
// shared their message's rowid, including rowids that do not line up.
func writeOldSchema(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`CREATE TABLE sessions (source_path TEXT PRIMARY KEY, provider TEXT NOT NULL, native_id TEXT NOT NULL DEFAULT '', store TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', purpose TEXT NOT NULL DEFAULT '', purpose_origin TEXT NOT NULL DEFAULT 'unavailable', cwd TEXT NOT NULL DEFAULT '', parent_id TEXT NOT NULL DEFAULT '', forked_from TEXT NOT NULL DEFAULT '', sidechain INTEGER NOT NULL DEFAULT 0, started_at INTEGER, last_activity INTEGER, partial INTEGER NOT NULL DEFAULT 0, parse_errors INTEGER NOT NULL DEFAULT 0, file_size INTEGER NOT NULL DEFAULT 0, file_mtime INTEGER NOT NULL DEFAULT 0, parser_version INTEGER NOT NULL DEFAULT 0, metadata_json TEXT NOT NULL DEFAULT '{}')`)
	exec(`CREATE TABLE messages (source_path TEXT NOT NULL, seq INTEGER NOT NULL, role TEXT NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL, ts INTEGER, line INTEGER NOT NULL, record_id TEXT NOT NULL DEFAULT '', PRIMARY KEY (source_path, seq))`)
	exec(`CREATE VIRTUAL TABLE messages_fts USING fts5(text, source_path UNINDEXED, seq UNINDEXED, kind UNINDEXED)`)
	for _, p := range []string{"/logs/a", "/logs/b"} {
		exec(`INSERT INTO sessions (source_path, provider, file_size, parser_version) VALUES (?, 'codex', 7, 3)`, p)
		// An empty message has no search row, so rowids drift.
		for seq, text := range []string{"", "shared needle " + p, "tail " + p} {
			exec(`INSERT INTO messages VALUES (?, ?, 'user', 'message', ?, 1700000000, ?, ?)`, p, seq+1, text, seq+10, fmt.Sprint("r", seq))
			if text != "" {
				exec(`INSERT INTO messages_fts (text, source_path, seq, kind) VALUES (?, ?, ?, 'message')`, text, p, seq+1)
			}
		}
	}
}

const allMessages = `SELECT source_path || '|' || seq || '|' || role || '|' || kind || '|' || text || '|' || ts || '|' || line || '|' || record_id FROM messages ORDER BY source_path, seq`

func TestOldDatabaseIsMigratedOnceWithoutReparsing(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "index.db")
	writeOldSchema(t, path)

	ix := openInternal(t, path)
	assertAligned(t, ix)
	if got := dump(t, ix, `PRAGMA user_version`); got != "1" {
		t.Fatalf("user_version = %s, want 1", got)
	}
	if got := dump(t, ix, allMessages); strings.Count(got, "\n") != 5 || !strings.Contains(got, "/logs/b|3|user|message|tail /logs/b|1700000000|12|r2") {
		t.Fatalf("messages changed by migration:\n%s", got)
	}
	// Stored fingerprints survive, so no log has to be parsed again.
	if size, _, _, parser, ok, err := ix.FileState(ctx, "/logs/a"); err != nil || !ok || size != 7 || parser != 3 {
		t.Fatalf("file state = %d %d %v %v", size, parser, ok, err)
	}
	if err := ix.Remove(ctx, "/logs/a"); err != nil {
		t.Fatal(err)
	}
	assertAligned(t, ix)
	hits, err := ix.SearchContent(ctx, "needle", 10)
	if err != nil || len(hits) != 1 || hits[0].SourcePath != "/logs/b" {
		t.Fatalf("hits after remove = %+v, %v", hits, err)
	}
	before := dump(t, ix, `SELECT rowid FROM messages ORDER BY rowid`)
	ix.Close()
	again := openInternal(t, path)
	if after := dump(t, again, `SELECT rowid FROM messages ORDER BY rowid`); after != before {
		t.Fatalf("second open rewrote messages: %q -> %q", before, after)
	}
}

func TestInterruptedMigrationLeavesTheOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	writeOldSchema(t, path)

	beforeMigrationCommit = func() error { return errors.New("interrupted") }
	t.Cleanup(func() { beforeMigrationCommit = nil })
	if ix, err := Open(path); err == nil {
		ix.Close()
		t.Fatal("Open must report the interrupted migration")
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old := &Index{db: db}
	if got := dump(t, old, `PRAGMA user_version`); got != "0" {
		t.Errorf("user_version = %s after interruption", got)
	}
	if got := dump(t, old, `SELECT COUNT(*) FROM messages_fts`); got != "4" {
		t.Errorf("search rows = %s after interruption, want the original 4", got)
	}
	if got := dump(t, old, `SELECT COUNT(*) FROM pragma_table_info('messages') WHERE name = 'id'`); got != "0" {
		t.Error("messages table was changed by an interrupted migration")
	}
	db.Close()

	beforeMigrationCommit = nil
	assertAligned(t, openInternal(t, path))
}

func TestNewDatabaseStartsAtCurrentSchema(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	if got := dump(t, ix, `PRAGMA user_version`); got != "1" {
		t.Fatalf("user_version = %s, want 1", got)
	}
	assertAligned(t, ix)
}
