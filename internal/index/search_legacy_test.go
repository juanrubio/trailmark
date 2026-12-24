package index

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// legacySearch is the search as it was before snippets were fetched
// by rowid, kept as the reference for counts, ranking and hits. It was
// SearchContentScoped, which searches message text across the given
// sessions only. Counts come from an exact GROUP BY so repetitive
// sessions cannot hide others behind a global row window, and each
// group keeps its three best snippets via a window function.
// Ranking buckets bm25 scores so near-equal relevance counts as
// comparable: conversation groups then beat tool-only groups, exact
// rank orders within a bucket, and recency breaks final ties.
func (ix *Index) legacySearch(ctx context.Context, query string, paths []string, limit int) ([]ContentGroup, error) {
	match := parseQuery(query).match
	if match == "" || len(paths) == 0 {
		return nil, nil
	}
	type groupData struct {
		group     ContentGroup
		path      string
		best      float64
		hasBest   bool
		convCount int
	}
	byPath := map[string]*groupData{}
	var order []*groupData
	get := func(path string) *groupData {
		g, ok := byPath[path]
		if !ok {
			g = &groupData{path: path}
			byPath[path] = g
			order = append(order, g)
		}
		return g
	}
	for start := 0; start < len(paths); start += 400 {
		end := start + 400
		if end > len(paths) {
			end = len(paths)
		}
		chunk := paths[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		countArgs := make([]any, 0, len(chunk)+1)
		countArgs = append(countArgs, match)
		for _, pth := range chunk {
			countArgs = append(countArgs, pth)
		}
		rows, err := ix.db.QueryContext(ctx, `SELECT source_path, kind, COUNT(*) FROM messages_fts
			WHERE messages_fts MATCH ? AND source_path IN (`+placeholders+`) GROUP BY source_path, kind`, countArgs...)
		if err != nil {
			return nil, fmt.Errorf("scoped content search counts: %w", err)
		}
		for rows.Next() {
			var path, kind string
			var n int
			if err := rows.Scan(&path, &kind, &n); err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan scoped count: %w", err)
			}
			g := get(path)
			g.group.Count += n
			if kind == "message" {
				g.convCount += n
				g.group.ConvCount += n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		hitRows, err := ix.db.QueryContext(ctx, `SELECT source_path, seq, kind, bm25(messages_fts) FROM messages_fts
			WHERE messages_fts MATCH ? AND source_path IN (`+placeholders+`) ORDER BY bm25(messages_fts) LIMIT 5000`, countArgs...)
		if err != nil {
			return nil, fmt.Errorf("scoped content search hits: %w", err)
		}
		for hitRows.Next() {
			var h SearchHit
			if err := hitRows.Scan(&h.SourcePath, &h.Seq, &h.Kind, &h.Rank); err != nil {
				hitRows.Close()
				return nil, fmt.Errorf("scan scoped hit: %w", err)
			}
			g := get(h.SourcePath)
			if len(g.group.Hits) < 3 {
				g.group.Hits = append(g.group.Hits, h)
			}
			if !g.hasBest || h.Rank < g.best {
				g.best, g.hasBest = h.Rank, true
			}
		}
		hitRows.Close()
		if err := hitRows.Err(); err != nil {
			return nil, err
		}
	}
	// Attach session rows only for discovered groups.
	if len(order) > 0 {
		discovered := make([]string, 0, len(order))
		for path := range byPath {
			discovered = append(discovered, path)
		}
		rowByPath, err := ix.legacyRows(ctx, discovered)
		if err != nil {
			return nil, err
		}
		for _, g := range order {
			if len(g.group.Hits) > 0 {
				g.group.Row = rowByPath[g.group.Hits[0].SourcePath]
			}
		}
	}
	out := make([]ContentGroup, 0, len(order))
	for _, g := range order {
		out = append(out, g.group)
	}
	sort.SliceStable(out, func(i, j int) bool {
		bi, bj := bucket(bestRank(out[i])), bucket(bestRank(out[j]))
		if bi != bj {
			return bi < bj
		}
		ci, cj := hasConversation(out[i]), hasConversation(out[j])
		if ci != cj {
			return ci
		}
		ri, rj := bestRank(out[i]), bestRank(out[j])
		if ri != rj {
			return ri < rj
		}
		return after(out[i].Row.LastActivity, out[j].Row.LastActivity)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	// Retained groups get their exact top hits with snippets in
	// one query per group. Groups outside the global relevance
	// window keep their exact counts and rank after window groups.
	for gi := range out {
		path := out[gi].Row.SourcePath
		if path == "" && len(out[gi].Hits) > 0 {
			path = out[gi].Hits[0].SourcePath
		}
		if path == "" {
			continue
		}
		rows, err := ix.db.QueryContext(ctx, `SELECT seq, kind, snippet(messages_fts, 0, '`+MatchStart+`', '`+MatchEnd+`', '…', 12), bm25(messages_fts)
			FROM messages_fts WHERE messages_fts MATCH ? AND source_path = ? ORDER BY bm25(messages_fts) LIMIT 3`, match, path)
		if err != nil {
			return nil, fmt.Errorf("fetch group hits: %w", err)
		}
		var hits []SearchHit
		for rows.Next() {
			var h SearchHit
			h.SourcePath = path
			if err := rows.Scan(&h.Seq, &h.Kind, &h.Snippet, &h.Rank); err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan group hit: %w", err)
			}
			hits = append(hits, h)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if hits != nil {
			out[gi].Hits = hits
		}
	}
	return out, nil
}

func (ix *Index) legacyRows(ctx context.Context, paths []string) (map[string]SessionRow, error) {
	tx, err := ix.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return sessionRowsByPaths(ctx, tx, paths)
}
