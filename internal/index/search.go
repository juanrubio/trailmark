package index

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/termtext"
)

func modelProvider(s string) model.Provider           { return model.Provider(s) }
func modelPurposeOrigin(s string) model.PurposeOrigin { return model.PurposeOrigin(s) }
func timeUnix(sec int64) *time.Time {
	t := time.Unix(sec, 0)
	return &t
}

// TranscriptMessage is one indexed message for transcript rendering.
type TranscriptMessage struct {
	Seq       int
	Role      string
	Kind      string
	Text      string
	Timestamp *time.Time
	Line      int
	RecordID  string
}

// TranscriptPage returns up to limit messages starting at offset,
// plus the session's total message count. Paging keeps large
// transcripts bounded in memory.
func (ix *Index) TranscriptPage(ctx context.Context, sourcePath string, offset, limit int) ([]TranscriptMessage, int, error) {
	var total int
	if err := ix.reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE source_path = ?`, sourcePath).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count transcript %s: %w", sourcePath, err)
	}
	rows, err := ix.reader.QueryContext(ctx, `SELECT seq, role, kind, text, ts, line, record_id FROM messages
		WHERE source_path = ? ORDER BY seq ASC LIMIT ? OFFSET ?`, sourcePath, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("read transcript %s: %w", sourcePath, err)
	}
	defer rows.Close()
	var out []TranscriptMessage
	for rows.Next() {
		var m TranscriptMessage
		var ts *int64
		if err := rows.Scan(&m.Seq, &m.Role, &m.Kind, &m.Text, &ts, &m.Line, &m.RecordID); err != nil {
			return nil, 0, fmt.Errorf("scan transcript message: %w", err)
		}
		if ts != nil {
			t := time.Unix(*ts, 0)
			m.Timestamp = &t
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// TranscriptAround returns a window of messages centered on seq,
// plus the offset of the first returned message and the total.
func (ix *Index) TranscriptAround(ctx context.Context, sourcePath string, seq, before, after int) ([]TranscriptMessage, int, int, error) {
	var offset int
	err := ix.reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE source_path = ? AND seq < ?`,
		sourcePath, seq-before).Scan(&offset)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("locate transcript window %s: %w", sourcePath, err)
	}
	msgs, total, err := ix.TranscriptPage(ctx, sourcePath, offset, before+after+1)
	if err != nil {
		return nil, 0, 0, err
	}
	return msgs, offset, total, nil
}

// MatchStart and MatchEnd surround matched text in snippets and
// marked messages. They are noncharacters, so log text does not
// carry them.
const (
	MatchStart = "\uFDD0"
	MatchEnd   = "\uFDD1"
)

// MarkMatches returns, for the messages of one session between two
// seq numbers that match the query, their text with every match
// marked. SQLite marks the terms it searched, so highlighting agrees
// with the search. clean turns stored text into the text on display,
// which is what gets marked. Only those messages are tokenized again,
// in a throwaway table: highlighting against the whole index costs
// seconds for a short prefix.
func (ix *Index) MarkMatches(ctx context.Context, sourcePath, query string, from, to int, clean func(string) string) (map[int]string, error) {
	q := parseQuery(query)
	if q.empty() {
		return nil, nil
	}
	messages, err := ix.messageTexts(ctx, sourcePath, from, to)
	if err != nil {
		return nil, err
	}
	for seq, text := range messages {
		messages[seq] = clean(text)
	}
	out, err := markTexts(ctx, q, messages)
	if err != nil {
		return nil, fmt.Errorf("mark matches: %w", err)
	}
	return out, nil
}

func (ix *Index) messageTexts(ctx context.Context, sourcePath string, from, to int) (map[int]string, error) {
	rows, err := ix.reader.QueryContext(ctx,
		`SELECT seq, text FROM messages WHERE source_path = ? AND seq BETWEEN ? AND ?`, sourcePath, from, to)
	if err != nil {
		return nil, fmt.Errorf("load messages to mark: %w", err)
	}
	return scanTexts(rows)
}

func scanTexts(rows *sql.Rows) (map[int]string, error) {
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var seq int
		var text string
		if err := rows.Scan(&seq, &text); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out[seq] = text
	}
	return out, rows.Err()
}

// markTexts returns the texts, keyed by seq, that match the query,
// with their matches marked.
func markTexts(ctx context.Context, q searchQuery, texts map[int]string) (map[int]string, error) {
	out := map[int]string{}
	for seq, text := range texts {
		if holdsTerms(text, q.literals) {
			out[seq] = text
		}
	}
	if q.match != "" && len(out) > 0 {
		var err error
		if out, err = markIndexed(ctx, q.match, out); err != nil {
			return nil, err
		}
	}
	if len(q.literals) > 0 {
		for seq, text := range out {
			out[seq] = addMarks(text, q.literals)
		}
	}
	return out, nil
}

// markIndexed is markTexts for the terms the search table answers. It
// uses a private in-memory table with the same tokenizer.
func markIndexed(ctx context.Context, match string, texts map[int]string) (map[int]string, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // each connection has its own memory database
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, ftsTable); err != nil {
		return nil, err
	}
	for seq, text := range texts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages_fts(rowid, text) VALUES(?, ?)`, seq, text); err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT rowid, highlight(messages_fts, 0, '`+MatchStart+`', '`+MatchEnd+`')
		FROM messages_fts WHERE messages_fts MATCH ?`, match)
	if err != nil {
		return nil, err
	}
	return scanTexts(rows)
}

// SearchInSession returns the seq numbers of messages in one session
// matching the query, in transcript order.
func (ix *Index) SearchInSession(ctx context.Context, sourcePath, query string) ([]int, error) {
	q := parseQuery(query)
	if q.empty() {
		return nil, nil
	}
	holds, literals := q.condition("m.text")
	statement := `SELECT m.seq FROM messages m WHERE m.source_path = ?` + holds + ` ORDER BY m.seq ASC`
	args := append([]any{sourcePath}, literals...)
	if q.match != "" {
		// Filtering on the search table's source_path would read the
		// text of every match in the index, so narrow by rowid and take
		// the rest from messages. MATERIALIZED runs the match once; a
		// lookup per message would rebuild a prefix term each time.
		const ids = ` FROM messages WHERE source_path = ?)`
		statement = `WITH hits AS MATERIALIZED (
				SELECT rowid AS id FROM messages_fts WHERE messages_fts MATCH ?
				AND rowid BETWEEN (SELECT min(id)` + ids + ` AND (SELECT max(id)` + ids + `)
			SELECT m.seq FROM hits JOIN messages m ON m.id = hits.id
			WHERE m.source_path = ?` + holds + ` ORDER BY m.seq ASC`
		args = append([]any{q.match, sourcePath, sourcePath}, args...)
	}
	rows, err := ix.reader.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("search in session: %w", err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var seq int
		if err := rows.Scan(&seq); err != nil {
			return nil, fmt.Errorf("scan session match: %w", err)
		}
		out = append(out, seq)
	}
	return out, rows.Err()
}

// ContentGroup is one session's grouped content-search results.
type ContentGroup struct {
	Row       SessionRow
	Hits      []SearchHit
	Count     int
	ConvCount int // conversation-kind matches, counted exactly
}

// maxSearchPaths keeps one statement within SQLite's limit of 32766
// bound values; each extra chunk repeats the full match.
const maxSearchPaths = 30000

// scoredHit is a hit plus the rowid its snippet is matched to.
type scoredHit struct {
	SearchHit
	id int64
}

type foundGroup struct {
	group ContentGroup
	hits  []scoredHit // best three, best first
}

// ContentResult is one content search.
type ContentResult struct {
	Groups []ContentGroup
	Cut    []string // source paths of matching sessions beyond the limit
}

// SearchContentScoped is SearchContentRanked without the sessions the
// limit cut.
func (ix *Index) SearchContentScoped(ctx context.Context, query string, paths []string, limit int) ([]ContentGroup, error) {
	result, err := ix.SearchContentRanked(ctx, query, paths, limit)
	return result.Groups, err
}

// SearchContentRanked searches message text across the given
// sessions only. One pass over the matches gives each session its
// exact count and three best hits, so repetitive sessions cannot
// hide others; a second pass then adds the snippets of the groups
// returned. Ranking buckets bm25 scores so near-equal relevance
// counts as comparable: conversation groups then beat tool-only
// groups, exact rank orders within a bucket, and recency breaks
// final ties. A query without an indexed term has no relevance score,
// so those two order all of it. Cancelling ctx stops the search.
func (ix *Index) SearchContentRanked(ctx context.Context, query string, paths []string, limit int) (ContentResult, error) {
	var none ContentResult
	q := parseQuery(query)
	if q.empty() || len(paths) == 0 {
		return none, nil
	}
	// One read transaction: a scan saving between the two queries
	// must not change what a rowid points to.
	tx, err := ix.reader.BeginTx(ctx, nil)
	if err != nil {
		return none, fmt.Errorf("begin content search: %w", err)
	}
	defer tx.Rollback()

	var found []*foundGroup
	for start := 0; start < len(paths); start += maxSearchPaths {
		chunk := paths[start:min(start+maxSearchPaths, len(paths))]
		groups, err := matchGroups(ctx, tx, q, chunk)
		if err != nil {
			return none, err
		}
		found = append(found, groups...)
	}
	discovered := make([]string, 0, len(found))
	for _, g := range found {
		discovered = append(discovered, g.hits[0].SourcePath)
	}
	rowByPath, err := sessionRowsByPaths(ctx, tx, discovered)
	if err != nil {
		return none, err
	}
	for _, g := range found {
		g.group.Row = rowByPath[g.hits[0].SourcePath]
		for _, h := range g.hits {
			g.group.Hits = append(g.group.Hits, h.SearchHit)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return ranksBefore(found[i].group, found[j].group) })
	var cut []string
	if limit > 0 && len(found) > limit {
		for _, g := range found[limit:] {
			cut = append(cut, g.hits[0].SourcePath)
		}
		found = found[:limit]
	}
	if len(q.literals) > 0 {
		err = addCutSnippets(ctx, tx, q, found)
	} else {
		err = addSnippets(ctx, tx, q.match, found)
	}
	if err != nil {
		return none, err
	}
	out := make([]ContentGroup, 0, len(found))
	for _, g := range found {
		out = append(out, g.group)
	}
	return ContentResult{Groups: out, Cut: cut}, nil
}

// matchGroups returns, per matching session in path order, its match
// counts and three best hits without snippets.
func matchGroups(ctx context.Context, tx *sql.Tx, q searchQuery, paths []string) ([]*foundGroup, error) {
	// tool puts a session's conversation first where no score orders
	// its matches.
	from := `SELECT id, source_path, seq, kind, 0.0 AS score, kind <> 'message' AS tool FROM messages WHERE `
	var args []any
	if q.match != "" {
		from = `SELECT rowid AS id, source_path, seq, kind, bm25(messages_fts) AS score, 0 AS tool FROM messages_fts WHERE messages_fts MATCH ? AND `
		args = append(args, q.match)
	}
	for _, p := range paths {
		args = append(args, p)
	}
	holds, literals := q.condition("text")
	args = append(args, literals...)
	rows, err := tx.QueryContext(ctx, `WITH found AS MATERIALIZED (
			`+from+`source_path IN (`+placeholders(len(paths))+`)`+holds+`
		), ranked AS (
			SELECT *, row_number() OVER (PARTITION BY source_path ORDER BY score, tool, id) AS place,
				count(*) OVER (PARTITION BY source_path) AS total,
				sum(kind = 'message') OVER (PARTITION BY source_path) AS conversation
			FROM found
		)
		SELECT id, source_path, seq, kind, score, total, conversation FROM ranked
		WHERE place <= 3 ORDER BY source_path, place`, args...)
	if err != nil {
		return nil, fmt.Errorf("scoped content search: %w", err)
	}
	defer rows.Close()
	var out []*foundGroup
	for rows.Next() {
		var h scoredHit
		var total, conversation int
		if err := rows.Scan(&h.id, &h.SourcePath, &h.Seq, &h.Kind, &h.Rank, &total, &conversation); err != nil {
			return nil, fmt.Errorf("scan scoped hit: %w", err)
		}
		if len(out) == 0 || out[len(out)-1].hits[0].SourcePath != h.SourcePath {
			out = append(out, &foundGroup{group: ContentGroup{Count: total, ConvCount: conversation}})
		}
		g := out[len(out)-1]
		g.hits = append(g.hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scoped content search: %w", err)
	}
	return out, nil
}

// snippetQuery takes the match followed by n rowids. The unary plus
// keeps the rowids from FTS5, which would otherwise be positioned
// once per id; for a prefix term that is far slower than one pass.
func snippetQuery(n int) string {
	return `SELECT rowid, snippet(messages_fts, 0, '` + MatchStart + `', '` + MatchEnd + `', '…', 12)
		FROM messages_fts WHERE messages_fts MATCH ? AND +rowid IN (` + placeholders(n) + `)`
}

// addSnippets fills in the snippets of the returned groups' hits.
func addSnippets(ctx context.Context, tx *sql.Tx, match string, groups []*foundGroup) error {
	args := []any{match}
	target := map[int64]*SearchHit{}
	for _, g := range groups {
		for i, h := range g.hits {
			args = append(args, h.id)
			target[h.id] = &g.group.Hits[i]
		}
		// Without a limit there can be more hits than one statement
		// binds, so fetch in batches.
		if len(args) > maxSearchPaths {
			if err := scanSnippets(ctx, tx, args, target); err != nil {
				return err
			}
			args = args[:1]
		}
	}
	if len(args) == 1 {
		return nil
	}
	return scanSnippets(ctx, tx, args, target)
}

func scanSnippets(ctx context.Context, tx *sql.Tx, args []any, target map[int64]*SearchHit) error {
	rows, err := tx.QueryContext(ctx, snippetQuery(len(args)-1), args...)
	if err != nil {
		return fmt.Errorf("fetch snippets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var snippet string
		if err := rows.Scan(&id, &snippet); err != nil {
			return fmt.Errorf("scan snippet: %w", err)
		}
		if h := target[id]; h != nil {
			h.Snippet = snippet
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("fetch snippets: %w", err)
	}
	return nil
}

// addCutSnippets is addSnippets for a query with literal terms, which
// FTS5 cannot show: it cuts the snippets from the marked messages, as
// they are displayed.
func addCutSnippets(ctx context.Context, tx *sql.Tx, q searchQuery, groups []*foundGroup) error {
	for _, g := range groups {
		var ids []any
		for _, h := range g.hits {
			ids = append(ids, h.id)
		}
		rows, err := tx.QueryContext(ctx, `SELECT seq, text FROM messages WHERE id IN (`+placeholders(len(ids))+`)`, ids...)
		if err != nil {
			return fmt.Errorf("fetch matching messages: %w", err)
		}
		texts, err := scanTexts(rows)
		if err != nil {
			return err
		}
		for seq, text := range texts {
			texts[seq] = termtext.Sanitize(text)
		}
		marked, err := markTexts(ctx, q, texts)
		if err != nil {
			return fmt.Errorf("mark snippets: %w", err)
		}
		for i := range g.group.Hits {
			hit := &g.group.Hits[i]
			text, ok := marked[hit.Seq]
			if !ok { // an indexed term matched only what is not displayed
				text = addMarks(texts[hit.Seq], q.literals)
			}
			hit.Snippet = cutSnippet(text, q.literals[0])
		}
	}
	return nil
}

func ranksBefore(a, b ContentGroup) bool {
	if ba, bb := bucket(bestRank(a)), bucket(bestRank(b)); ba != bb {
		return ba < bb
	}
	if ca, cb := hasConversation(a), hasConversation(b); ca != cb {
		return ca
	}
	if ra, rb := bestRank(a), bestRank(b); ra != rb {
		return ra < rb
	}
	return after(a.Row.LastActivity, b.Row.LastActivity)
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// bucket coarsens a bm25 score so near-equal relevance compares equal.
func bucket(rank float64) float64 {
	return float64(int(rank*2)) / 2
}

// sessionRowsByPaths loads session rows for the given source paths.
func sessionRowsByPaths(ctx context.Context, tx *sql.Tx, paths []string) (map[string]SessionRow, error) {
	out := map[string]SessionRow{}
	for start := 0; start < len(paths); start += 400 {
		end := start + 400
		if end > len(paths) {
			end = len(paths)
		}
		chunk := paths[start:end]
		args := make([]any, 0, len(chunk))
		for _, p := range chunk {
			args = append(args, p)
		}
		rows, err := tx.QueryContext(ctx, `SELECT source_path, provider, native_id, title, purpose, purpose_origin, cwd, store, parent_id, forked_from, sidechain, last_activity, partial
			FROM sessions WHERE source_path IN (`+placeholders(len(chunk))+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("load search session rows: %w", err)
		}
		for rows.Next() {
			var r SessionRow
			var provider, origin string
			var last *int64
			var partial, sidechain int
			if err := rows.Scan(&r.SourcePath, &provider, &r.ID, &r.Title, &r.Purpose, &origin, &r.CWD, &r.Store, &r.ParentID, &r.ForkedFrom, &sidechain, &last, &partial); err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan search session row: %w", err)
			}
			r.Provider = modelProvider(provider)
			r.PurposeOrigin = modelPurposeOrigin(origin)
			r.Partial = partial != 0
			r.Sidechain = sidechain != 0
			if last != nil {
				t := timeUnix(*last)
				r.LastActivity = t
			}
			out[r.SourcePath] = r
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func bestRank(g ContentGroup) float64 {
	best := 0.0
	for i, h := range g.Hits {
		if i == 0 || h.Rank < best {
			best = h.Rank
		}
	}
	return best
}

func hasConversation(g ContentGroup) bool {
	if g.ConvCount > 0 {
		return true
	}
	for _, h := range g.Hits {
		if h.Kind == "message" {
			return true
		}
	}
	return false
}

func after(a, b *time.Time) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	return a.After(*b)
}
