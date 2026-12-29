// Package index stores Trailmark's derived session index in SQLite.
// The database is a rebuildable cache of read-only source logs; it
// holds sensitive transcript excerpts and must stay user-private.
package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite" // CGo-free SQLite driver with FTS5
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/model"
)

// ParserVersion identifies the extraction logic that produced the
// indexed rows. Bumping it forces a reindex of unchanged files.
const ParserVersion = 7

// Every search row is stored under its message's id, because an FTS5
// table can only be narrowed by rowid without reading all of it.
// deleteTranscriptStmts drop one source's rows, search rows first
// while the ids are still known. Each takes the source path.
var deleteTranscriptStmts = []string{
	`DELETE FROM messages_fts WHERE rowid IN (SELECT id FROM messages WHERE source_path = ?)`,
	`DELETE FROM messages WHERE source_path = ?`,
}

// The id is declared so VACUUM cannot renumber it away from the
// search rows. Both statements take the table name.
const (
	messagesTable = `CREATE TABLE IF NOT EXISTS %s (
		id INTEGER PRIMARY KEY,
		source_path TEXT NOT NULL,
		seq INTEGER NOT NULL,
		role TEXT NOT NULL,
		kind TEXT NOT NULL,
		text TEXT NOT NULL,
		ts INTEGER,
		line INTEGER NOT NULL,
		record_id TEXT NOT NULL DEFAULT '',
		UNIQUE (source_path, seq)
	)`
	ftsTable = `CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(text, source_path UNINDEXED, seq UNINDEXED, kind UNINDEXED)`
)

// schemaVersion is stored in PRAGMA user_version.
const schemaVersion = 1

// beforeMigrationCommit lets tests interrupt a migration.
var beforeMigrationCommit func() error

// Index is the derived-data store.
type Index struct {
	path string
	db   *sql.DB // the single writing connection
	// reader serves searches and UI reads, so they never queue
	// behind a scan's writes or behind each other.
	reader *sql.DB
}

// Option adjusts Open.
type Option func(*options)

type options struct{ beforeUpgrade func() }

// BeforeUpgrade calls fn before Open rewrites stored data for a newer
// schema, which can take a while on a large index.
func BeforeUpgrade(fn func()) Option { return func(o *options) { o.beforeUpgrade = fn } }

// Open creates or opens the index at path with user-only permissions.
// It refuses an index written by a newer schema.
func Open(path string, opts ...Option) (*Index, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	// The DSN below is a URI, which takes only an absolute path.
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve index path: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir %s: %w", dir, err)
	}
	if err := restrictFiles(path); err != nil {
		return nil, err
	}
	dsnURL := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	dsnURL.RawQuery = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsnURL.String())
	if err != nil {
		return nil, fmt.Errorf("open index %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	ix := &Index{db: db, path: path}
	if err := ix.migrateWhenFree(context.Background(), o); err != nil {
		db.Close()
		return nil, err
	}
	dsnURL.RawQuery += "&_pragma=query_only(1)"
	if ix.reader, err = sql.Open("sqlite", dsnURL.String()); err != nil {
		db.Close()
		return nil, fmt.Errorf("open index %s for reading: %w", path, err)
	}
	ix.reader.SetMaxOpenConns(4)
	return ix, nil
}

// restrictFiles makes the database and its sidecars user-only before
// SQLite opens them: a missing database is created so, SQLite gives
// -wal and -shm the database's mode, and files that earlier versions
// left wider are corrected. An existing database is not opened here,
// as closing a file drops the locks SQLite holds on it.
func restrictFiles(path string) error {
	// SQLite follows a link, and names the sidecars after its target.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	} else if link, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		path = link // the target does not exist yet
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	switch {
	case err == nil:
		if err := f.Close(); err != nil {
			return fmt.Errorf("create index %s: %w", path, err)
		}
	case !errors.Is(err, fs.ErrExist):
		return fmt.Errorf("create index %s: %w", path, err)
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(name, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("restrict index permissions %s: %w", name, err)
		}
	}
	return nil
}

// Path returns the opened database file path.
func (ix *Index) Path() string { return ix.path }

// Close releases the database handle.
func (ix *Index) Close() error { return errors.Join(ix.reader.Close(), ix.db.Close()) }

// lockWait bounds how long Open tries an index that another copy of
// Trailmark holds.
const lockWait = 5 * time.Second

// migrateWhenFree runs migrate again while the index is locked.
// busy_timeout does not cover every step: copies starting together on
// a new index collide where it is switched to WAL mode, and SQLite
// reports that at once. Every step of migrate can be run again.
func (ix *Index) migrateWhenFree(ctx context.Context, o options) error {
	if announce := o.beforeUpgrade; announce != nil {
		o.beforeUpgrade = sync.OnceFunc(announce)
	}
	start := time.Now()
	for pause := time.Millisecond; ; pause = min(2*pause, 100*time.Millisecond) {
		err := ix.migrate(ctx, o)
		var failure *sqlite.Error
		// The low byte is the primary result code.
		if !errors.As(err, &failure) || failure.Code()&0xff != sqlite3.SQLITE_BUSY {
			return err
		}
		if time.Since(start) >= lockWait {
			return fmt.Errorf("index %s is locked by another copy of Trailmark, which may be upgrading it; that can take a while on a large history. Wait until that copy has opened, then start Trailmark again: %w", ix.path, failure)
		}
		time.Sleep(pause)
	}
}

func (ix *Index) migrate(ctx context.Context, o options) error {
	// Before anything is written: a newer layout must stay as it is.
	version, err := userVersion(ctx, ix.db)
	if err != nil {
		return fmt.Errorf("read index version %s: %w", ix.path, err)
	}
	if version > schemaVersion {
		return fmt.Errorf("index %s was written by a newer version of Trailmark (schema %d, this build reads %d). Update Trailmark, or delete the index file to rebuild it from your source logs, which are untouched", ix.path, version, schemaVersion)
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS sessions (
			source_path TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			native_id TEXT NOT NULL DEFAULT '',
			store TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			purpose TEXT NOT NULL DEFAULT '',
			purpose_origin TEXT NOT NULL DEFAULT 'unavailable',
			cwd TEXT NOT NULL DEFAULT '',
			parent_id TEXT NOT NULL DEFAULT '',
			forked_from TEXT NOT NULL DEFAULT '',
			sidechain INTEGER NOT NULL DEFAULT 0,
			started_at INTEGER,
			last_activity INTEGER,
			partial INTEGER NOT NULL DEFAULT 0,
			parse_errors INTEGER NOT NULL DEFAULT 0,
			file_size INTEGER NOT NULL DEFAULT 0,
			file_mtime INTEGER NOT NULL DEFAULT 0,
			parser_version INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS sessions_by_activity ON sessions(last_activity DESC)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS sessions_identity ON sessions(provider, native_id, source_path)`,
		fmt.Sprintf(messagesTable, "messages"),
		ftsTable,
	}
	for _, stmt := range stmts {
		if _, err := ix.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate index: %w", err)
		}
	}
	// Databases created before parser_version existed gain the column
	// with default 0, which never matches ParserVersion and so forces
	// a one-time reindex.
	if _, err := ix.db.ExecContext(ctx, `ALTER TABLE sessions ADD COLUMN parser_version INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return fmt.Errorf("migrate parser_version: %w", err)
	}
	if _, err := ix.db.ExecContext(ctx, `ALTER TABLE sessions ADD COLUMN metadata_json TEXT NOT NULL DEFAULT '{}'`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return fmt.Errorf("migrate metadata: %w", err)
	}
	if version < schemaVersion {
		if err := ix.upgrade(ctx, o); err != nil {
			return fmt.Errorf("upgrade the search index %[1]s: %[2]w. Your source logs are untouched. Free disk space or close other copies of Trailmark and start Trailmark again, or delete %[1]s (with its -wal and -shm files) to rebuild the index from your logs", ix.path, err)
		}
	}
	return nil
}

func userVersion(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (version int, err error) {
	err = q.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version)
	return version, err
}

// upgrade brings an older database to schemaVersion, announcing it
// first when there is stored data to rewrite.
func (ix *Index) upgrade(ctx context.Context, o options) error {
	var hasData bool
	if err := ix.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages)`).Scan(&hasData); err != nil {
		return err
	}
	if hasData && o.beforeUpgrade != nil {
		o.beforeUpgrade()
	}
	return ix.linkSearchRows(ctx)
}

// linkSearchRows upgrades a database whose search rows do not share
// their message's id. It copies the stored messages, so no source log
// is read again, and commits everything or nothing.
func (ix *Index) linkSearchRows(ctx context.Context) error {
	tx, err := ix.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Writing first takes the write lock, so a second process waits
	// here and then sees the new version.
	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = value WHERE 0`); err != nil {
		return err
	}
	if version, err := userVersion(ctx, tx); err != nil || version >= schemaVersion {
		return err
	}
	const columns = `source_path, seq, role, kind, text, ts, line, record_id`
	for _, stmt := range []string{
		fmt.Sprintf(messagesTable, "messages_linked"),
		`INSERT INTO messages_linked (` + columns + `) SELECT ` + columns + ` FROM messages ORDER BY source_path, seq`,
		`DROP TABLE messages`,
		`ALTER TABLE messages_linked RENAME TO messages`,
		`DROP TABLE messages_fts`,
		ftsTable,
		`INSERT INTO messages_fts (rowid, text, source_path, seq, kind)
			SELECT id, text, source_path, seq, kind FROM messages WHERE text <> ''`,
		fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion),
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if beforeMigrationCommit != nil {
		if err := beforeMigrationCommit(); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetMeta reads one metadata value; ok is false when unset.
func (ix *Index) GetMeta(ctx context.Context, key string) (value string, ok bool, err error) {
	row := ix.reader.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key)
	if err := row.Scan(&value); err != nil {
		if err == sql.ErrNoRows {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read meta %s: %w", key, err)
	}
	return value, true, nil
}

// SetMeta writes one metadata value.
func (ix *Index) SetMeta(ctx context.Context, key, value string) error {
	if _, err := ix.db.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return fmt.Errorf("write meta %s: %w", key, err)
	}
	return nil
}

// FileState returns the stored fingerprint for an indexed source:
// file size, mtime in Unix nanoseconds, recorded cwd, and the parser
// version that produced the row. ok is false when not indexed.
func (ix *Index) FileState(ctx context.Context, sourcePath string) (size int64, mtimeNanos int64, cwd string, parserVersion int, ok bool, err error) {
	row := ix.db.QueryRowContext(ctx, `SELECT file_size, file_mtime, cwd, parser_version FROM sessions WHERE source_path = ?`, sourcePath)
	if err := row.Scan(&size, &mtimeNanos, &cwd, &parserVersion); err != nil {
		if err == sql.ErrNoRows {
			return 0, 0, "", 0, false, nil
		}
		return 0, 0, "", 0, false, fmt.Errorf("read file state %s: %w", sourcePath, err)
	}
	return size, mtimeNanos, cwd, parserVersion, true, nil
}

// Upsert replaces the indexed copy of one parsed session atomically.
func (ix *Index) Upsert(ctx context.Context, s *model.Session, size int64, mtime time.Time) error {
	metadata, err := json.Marshal(s.Metadata)
	if err != nil {
		return fmt.Errorf("encode metadata: %w", err)
	}
	tx, err := ix.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upsert %s: %w", s.SourcePath, err)
	}
	defer tx.Rollback()

	if err := deleteTranscript(ctx, tx, s.SourcePath); err != nil {
		return fmt.Errorf("clear transcript %s: %w", s.SourcePath, err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions
		(source_path, provider, native_id, store, title, purpose, purpose_origin, cwd, parent_id, forked_from, sidechain, started_at, last_activity, partial, parse_errors, file_size, file_mtime, parser_version,metadata_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,?)
		ON CONFLICT(source_path) DO UPDATE SET
			provider=excluded.provider, native_id=excluded.native_id, store=excluded.store,
			title=excluded.title, purpose=excluded.purpose, purpose_origin=excluded.purpose_origin,
			cwd=excluded.cwd, parent_id=excluded.parent_id, forked_from=excluded.forked_from,
			sidechain=excluded.sidechain, started_at=excluded.started_at, last_activity=excluded.last_activity,
			partial=excluded.partial, parse_errors=excluded.parse_errors,
			file_size=excluded.file_size, file_mtime=excluded.file_mtime, parser_version=excluded.parser_version,metadata_json=excluded.metadata_json`,
		s.SourcePath, string(s.Provider), s.ID, s.Store, s.Title, s.Purpose, string(s.PurposeOrigin),
		s.CWD, s.ParentID, s.ForkedFromID, boolInt(s.Sidechain), unixOrNil(s.StartedAt), unixOrNil(s.LastActivityAt),
		boolInt(s.Partial), s.ParseErrors, size, mtime.UnixNano(), ParserVersion, string(metadata))
	if err != nil {
		return fmt.Errorf("upsert session %s: %w", s.SourcePath, err)
	}
	msgStmt, err := tx.PrepareContext(ctx, `INSERT INTO messages (source_path, seq, role, kind, text, ts, line, record_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare messages: %w", err)
	}
	defer msgStmt.Close()
	ftsStmt, err := tx.PrepareContext(ctx, `INSERT INTO messages_fts (rowid, text, source_path, seq, kind) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare fts: %w", err)
	}
	defer ftsStmt.Close()
	for _, m := range s.Messages {
		res, err := msgStmt.ExecContext(ctx, s.SourcePath, m.Seq, m.Role, m.Kind, m.Text, unixOrNil(m.Timestamp), m.Locator.Line, m.Locator.RecordID)
		if err != nil {
			return fmt.Errorf("insert message %s#%d: %w", s.SourcePath, m.Seq, err)
		}
		if m.Text != "" {
			id, err := res.LastInsertId()
			if err != nil {
				return fmt.Errorf("message id %s#%d: %w", s.SourcePath, m.Seq, err)
			}
			if _, err := ftsStmt.ExecContext(ctx, id, m.Text, s.SourcePath, m.Seq, m.Kind); err != nil {
				return fmt.Errorf("insert fts %s#%d: %w", s.SourcePath, m.Seq, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit upsert %s: %w", s.SourcePath, err)
	}
	return nil
}

func deleteTranscript(ctx context.Context, tx *sql.Tx, sourcePath string) error {
	for _, q := range deleteTranscriptStmts {
		if _, err := tx.ExecContext(ctx, q, sourcePath); err != nil {
			return err
		}
	}
	return nil
}

// Remove deletes the derived data for one source path.
func (ix *Index) Remove(ctx context.Context, sourcePath string) error {
	tx, err := ix.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin remove %s: %w", sourcePath, err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE source_path = ?`, sourcePath); err != nil {
		return fmt.Errorf("remove %s: %w", sourcePath, err)
	}
	if err := deleteTranscript(ctx, tx, sourcePath); err != nil {
		return fmt.Errorf("remove %s: %w", sourcePath, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit remove %s: %w", sourcePath, err)
	}
	return nil
}

// SourcePaths lists every indexed source path.
func (ix *Index) SourcePaths(ctx context.Context) ([]string, error) {
	rows, err := ix.reader.QueryContext(ctx, `SELECT source_path FROM sessions`)
	if err != nil {
		return nil, fmt.Errorf("list source paths: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("scan source path: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SessionRow is the list-facing projection of a session.
type SessionRow struct {
	SourcePath    string
	Provider      model.Provider
	ID            string
	Title         string
	Purpose       string
	PurposeOrigin model.PurposeOrigin
	CWD           string
	Store         string
	ParentID      string
	ForkedFrom    string
	Sidechain     bool
	LastActivity  *time.Time
	Partial       bool
}

// ListSessions returns sessions newest-activity first.
func (ix *Index) ListSessions(ctx context.Context, limit int) ([]SessionRow, error) {
	return listSessions(ctx, ix.reader, limit)
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func listSessions(ctx context.Context, q querier, limit int) ([]SessionRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT source_path, provider, native_id, title, purpose, purpose_origin, cwd, store, parent_id, forked_from, sidechain, last_activity, partial
		FROM sessions ORDER BY COALESCE(last_activity, 0) DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	var out []SessionRow
	for rows.Next() {
		var r SessionRow
		var provider, origin string
		var last sql.NullInt64
		var partial, sidechain int
		if err := rows.Scan(&r.SourcePath, &provider, &r.ID, &r.Title, &r.Purpose, &origin, &r.CWD, &r.Store, &r.ParentID, &r.ForkedFrom, &sidechain, &last, &partial); err != nil {
			return nil, fmt.Errorf("scan session row: %w", err)
		}
		r.Provider = model.Provider(provider)
		r.PurposeOrigin = model.PurposeOrigin(origin)
		r.Partial = partial != 0
		r.Sidechain = sidechain != 0
		if last.Valid {
			t := time.Unix(last.Int64, 0)
			r.LastActivity = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Excerpt is one indexed message shown in an overview, with the
// source locator needed for provenance when copying.
type Excerpt struct {
	Text      string
	Seq       int
	Line      int
	RecordID  string
	Timestamp *time.Time
}

// Overview carries the selected-session detail shown beside the list.
type Overview struct {
	Metadata        model.SessionMetadata
	Session         SessionRow
	InitialRequest  string
	LatestUser      string
	LatestAssistant string
	Initial         Excerpt
	LatestUserEx    Excerpt
	LatestAsstEx    Excerpt
}

// Overview loads one session's row plus its initial request and
// latest substantive exchange from the index.
func (ix *Index) Overview(ctx context.Context, sourcePath string) (*Overview, error) {
	row := ix.reader.QueryRowContext(ctx, `SELECT source_path, provider, native_id, title, purpose, purpose_origin, cwd, store, parent_id, forked_from, sidechain, last_activity, partial,metadata_json
		FROM sessions WHERE source_path = ?`, sourcePath)
	var o Overview
	var metadata string
	var provider, origin string
	var last sql.NullInt64
	var partial, sidechain int
	r := &o.Session
	if err := row.Scan(&r.SourcePath, &provider, &r.ID, &r.Title, &r.Purpose, &origin, &r.CWD, &r.Store, &r.ParentID, &r.ForkedFrom, &sidechain, &last, &partial, &metadata); err != nil {
		return nil, fmt.Errorf("load overview %s: %w", sourcePath, err)
	}
	if err := json.Unmarshal([]byte(metadata), &o.Metadata); err != nil {
		return nil, fmt.Errorf("decode overview metadata: %w", err)
	}
	r.Provider = model.Provider(provider)
	r.PurposeOrigin = model.PurposeOrigin(origin)
	r.Partial = partial != 0
	r.Sidechain = sidechain != 0
	if last.Valid {
		t := time.Unix(last.Int64, 0)
		r.LastActivity = &t
	}
	// Excerpts must skip injected setup text exactly as purpose
	// derivation does, and the latest exchange must pair the latest
	// substantive user message with the final assistant reply that
	// follows it — never with an answer from an earlier exchange.
	type userMsg struct {
		seq  int64
		text string
		line int
		rec  string
		ts   sql.NullInt64
	}
	rows, err := ix.reader.QueryContext(ctx, `SELECT seq, text, line, record_id, ts FROM messages WHERE source_path = ? AND role = 'user' AND kind = 'message' ORDER BY seq ASC`, sourcePath)
	if err != nil {
		return nil, fmt.Errorf("load overview messages %s: %w", sourcePath, err)
	}
	var users []userMsg
	for rows.Next() {
		var u userMsg
		if err := rows.Scan(&u.seq, &u.text, &u.line, &u.rec, &u.ts); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan overview message: %w", err)
		}
		users = append(users, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load overview messages %s: %w", sourcePath, err)
	}
	excerpt := func(u userMsg) Excerpt {
		e := Excerpt{Text: u.text, Seq: int(u.seq), Line: u.line, RecordID: u.rec}
		if u.ts.Valid {
			t := time.Unix(u.ts.Int64, 0)
			e.Timestamp = &t
		}
		return e
	}
	var latestUser *userMsg
	for i := range users {
		if !adapter.Substantive(users[i].text) {
			continue
		}
		if o.InitialRequest == "" {
			o.InitialRequest = users[i].text
			o.Initial = excerpt(users[i])
		}
		latestUser = &users[i]
	}
	asst := func(query string, args ...any) Excerpt {
		var e Excerpt
		var ts sql.NullInt64
		if err := ix.reader.QueryRowContext(ctx, query, args...).Scan(&e.Text, &e.Seq, &e.Line, &e.RecordID, &ts); err != nil {
			return Excerpt{}
		}
		if ts.Valid {
			t := time.Unix(ts.Int64, 0)
			e.Timestamp = &t
		}
		return e
	}
	if latestUser != nil {
		o.LatestUser = latestUser.text
		o.LatestUserEx = excerpt(*latestUser)
		o.LatestAsstEx = asst(`SELECT text, seq, line, record_id, ts FROM messages WHERE source_path = ? AND role = 'assistant' AND kind = 'message' AND seq > ? ORDER BY seq DESC LIMIT 1`, sourcePath, latestUser.seq)
		o.LatestAssistant = o.LatestAsstEx.Text
	} else {
		o.LatestAsstEx = asst(`SELECT text, seq, line, record_id, ts FROM messages WHERE source_path = ? AND role = 'assistant' AND kind = 'message' ORDER BY seq DESC LIMIT 1`, sourcePath)
		o.LatestAssistant = o.LatestAsstEx.Text
	}
	return &o, nil
}

// SearchHit is one FTS5 content match.
type SearchHit struct {
	SourcePath string
	Seq        int
	Kind       string
	Snippet    string
	Rank       float64
}

// SearchContent runs a literal phrase search over indexed message
// text. The phrase is quoted so user input cannot alter FTS syntax.
func (ix *Index) SearchContent(ctx context.Context, phrase string, limit int) ([]SearchHit, error) {
	match := `"` + strings.ReplaceAll(phrase, `"`, `""`) + `"`
	rows, err := ix.reader.QueryContext(ctx, `SELECT source_path, seq, kind, snippet(messages_fts, 0, '[', ']', '…', 12), bm25(messages_fts)
		FROM messages_fts WHERE messages_fts MATCH ? ORDER BY bm25(messages_fts) LIMIT ?`, match, limit)
	if err != nil {
		return nil, fmt.Errorf("search content: %w", err)
	}
	defer rows.Close()
	var out []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.SourcePath, &h.Seq, &h.Kind, &h.Snippet, &h.Rank); err != nil {
			return nil, fmt.Errorf("scan search hit: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Counts summarizes index coverage.
type Counts struct {
	Sessions   int
	Messages   int
	Partial    int
	ByProvider map[model.Provider]int
}

// Stats returns coverage counts for status reporting.
func (ix *Index) Stats(ctx context.Context) (Counts, error) {
	c := Counts{ByProvider: map[model.Provider]int{}}
	if err := ix.reader.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(partial),0) FROM sessions`).Scan(&c.Sessions, &c.Partial); err != nil {
		return c, fmt.Errorf("count sessions: %w", err)
	}
	if err := ix.reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages`).Scan(&c.Messages); err != nil {
		return c, fmt.Errorf("count messages: %w", err)
	}
	rows, err := ix.reader.QueryContext(ctx, `SELECT provider, COUNT(*) FROM sessions GROUP BY provider`)
	if err != nil {
		return c, fmt.Errorf("count providers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return c, fmt.Errorf("scan provider count: %w", err)
		}
		c.ByProvider[model.Provider(p)] = n
	}
	return c, rows.Err()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func unixOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

// Clear removes all derived index data (sessions, messages, search
// text, and scan metadata) in one transaction. Configuration and
// exclusions live outside the index and are untouched.
func (ix *Index) Clear(ctx context.Context) error {
	tx, err := ix.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin clear: %w", err)
	}
	defer tx.Rollback()
	// Recreating the search table also discards the index segments
	// that deleting its rows would leave behind.
	for _, q := range []string{
		`DROP TABLE messages_fts`,
		ftsTable,
		`DELETE FROM messages`,
		`DELETE FROM sessions`,
		`DELETE FROM meta`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("clear index: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit clear: %w", err)
	}
	return nil
}

// Compact returns the space freed by deleted rows to the file system:
// VACUUM rewrites the database and the checkpoint empties the log.
func (ix *Index) Compact(ctx context.Context) error {
	if _, err := ix.db.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("vacuum index: %w", err)
	}
	var busy, logPages, moved int
	if err := ix.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logPages, &moved); err != nil {
		return fmt.Errorf("checkpoint index: %w", err)
	}
	if busy != 0 {
		return errors.New("checkpoint index: database is in use")
	}
	return nil
}
