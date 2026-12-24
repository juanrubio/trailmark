package index

import (
	"context"
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/model"
)

// variedCorpus builds sessions whose match counts, kinds, lengths and
// recency differ, including repeated texts that tie on score.
func variedCorpus(t *testing.T, ix *Index) []string {
	t.Helper()
	r := rand.New(rand.NewSource(7))
	words := []string{"upload", "retry", "worker", "deploy", "cache", "index", "review", "server", "client", "timeout"}
	kinds := []string{"message", "message", "tool_output", "tool_call"}
	var paths []string
	for s := 0; s < 90; s++ {
		path := fmt.Sprintf("/logs/%03d.jsonl", s)
		session := &model.Session{Provider: model.ProviderCodex, ID: path, SourcePath: path, Store: "/logs", Purpose: "Session " + path}
		if s%7 != 0 {
			at := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.Intn(500)) * time.Hour)
			session.LastActivityAt = &at
		}
		for seq := 1; seq <= 1+r.Intn(25); seq++ {
			var text []string
			for range 2 + r.Intn(40) {
				text = append(text, words[r.Intn(len(words))])
			}
			line := strings.Join(text, " ")
			switch r.Intn(10) {
			case 0:
				line = ""
			case 1:
				line = "upload retry worker" // identical across sessions
			}
			session.Messages = append(session.Messages, model.Message{Seq: seq, Role: "user", Kind: kinds[r.Intn(len(kinds))], Text: line})
		}
		if err := ix.Upsert(context.Background(), session, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return paths
}

func TestSearchMatchesPreviousResults(t *testing.T) {
	ctx := context.Background()
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	paths := variedCorpus(t, ix)
	half := []string{}
	for i := 0; i < len(paths); i += 2 {
		half = append(half, paths[i])
	}
	groups := 0
	for _, query := range []string{"upload", "retry worker", `"upload retry"`, "upload retry worker", "timeout deploy cache", "absent", `"cache index" server`} {
		for _, scope := range [][]string{paths, half, paths[:1]} {
			for _, limit := range []int{1, 5, 50, 0} {
				want, err := ix.legacySearch(ctx, query, scope, limit)
				if err != nil {
					t.Fatal(err)
				}
				got, err := ix.SearchContentScoped(ctx, query, scope, limit)
				if err != nil {
					t.Fatal(err)
				}
				groups += len(got)
				if len(got) != len(want) {
					t.Fatalf("%q limit %d: %d groups, want %d", query, limit, len(got), len(want))
				}
				for i := range want {
					if !reflect.DeepEqual(got[i], want[i]) {
						t.Fatalf("%q scope %d limit %d group %d:\n got %+v\nwant %+v", query, len(scope), limit, i, got[i], want[i])
					}
				}
			}
		}
	}
	if groups == 0 {
		t.Fatal("corpus produced no results to compare")
	}
}

// One very repetitive session used to fill the hit window, leaving
// the other groups without a session row or snippets.
func TestSearchDescribesEveryGroupBesideARepetitiveSession(t *testing.T) {
	ctx := context.Background()
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	loud := textSession("/logs/loud")
	for seq := 1; seq <= 5100; seq++ {
		loud.Messages = append(loud.Messages, model.Message{Seq: seq, Role: "tool", Kind: "tool_output", Text: "needle"})
	}
	quiet := textSession("/logs/quiet", "a long message that mentions the needle only once among many other words")
	for _, s := range []*model.Session{loud, quiet} {
		if err := ix.Upsert(ctx, s, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	groups, err := ix.SearchContentScoped(ctx, "needle", []string{loud.SourcePath, quiet.SourcePath}, 50)
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups = %d, %v", len(groups), err)
	}
	// The conversation match leads; both scores share a bucket.
	if g := groups[1]; g.Count != 5100 || len(g.Hits) != 3 {
		t.Errorf("loud group: count %d, %d hits", g.Count, len(g.Hits))
	}
	if g := groups[0]; g.Row.SourcePath != quiet.SourcePath || g.Count != 1 || len(g.Hits) != 1 || !strings.Contains(g.Hits[0].Snippet, MatchStart+"needle"+MatchEnd) {
		t.Errorf("quiet group lost its row or snippet: %+v", g)
	}
}

// The snippets of all returned hits come from one pass over the
// match. Handing FTS5 the rowids would position it once per hit, and
// each positioning of a prefix term rebuilds its whole posting list.
// The plan's virtual table index string shows a rowid constraint as
// "=".
func TestSnippetsAreFetchedInOnePass(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	rows, err := ix.db.Query(`EXPLAIN QUERY PLAN `+snippetQuery(3), `"needle"`, 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if !strings.Contains(plan, "VIRTUAL TABLE INDEX") || strings.Contains(plan, "=") {
		t.Errorf("snippets are not fetched in one pass:\n%s", plan)
	}
}

// The UI reads and searches while a scan holds the writing connection.
func TestReadsDoNotWaitForAWriter(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	if err := ix.Upsert(context.Background(), textSession("/logs/a", "needle"), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	tx, err := ix.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM messages_fts`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	groups, err := ix.SearchContentScoped(ctx, "needle", []string{"/logs/a"}, 50)
	if err != nil || len(groups) != 1 {
		t.Fatalf("search during a write = %d groups, %v", len(groups), err)
	}
	if _, err := ix.Overview(ctx, "/logs/a"); err != nil {
		t.Fatalf("overview during a write: %v", err)
	}
}

func TestSearchStopsWhenCancelled(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	paths := variedCorpus(t, ix)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ix.SearchContentScoped(ctx, "upload", paths, 50); err == nil {
		t.Fatal("a cancelled search must return an error")
	}
}
