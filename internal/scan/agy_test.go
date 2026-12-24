package scan_test

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

const agyLogs = "brain/conv-a/.system_generated/logs/"

func (f *fixture) writeAgy(rel string) {
	f.t.Helper()
	f.write(rel, "") // creates the folders
	body := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-10-15T09:00:00Z","content":"<USER_REQUEST>\nSynthetic request\n</USER_REQUEST>"}` + "\n"
	if err := os.WriteFile(f.path(rel), []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func agyFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, nil)
	f.sc.Config.Roots = []config.Root{{Provider: model.ProviderAgy, Path: f.path("brain")}}
	return f
}

func TestFullTranscriptReplacesTheUnchangedCompactOne(t *testing.T) {
	for name, days := range map[string]int{"all history": 0, "cached beyond the indexing scope": 7} {
		t.Run(name, func(t *testing.T) {
			f := agyFixture(t)
			f.writeAgy(agyLogs + "transcript.jsonl")
			f.scan()
			if days != 0 {
				f.sc.Config.IndexingDays = &days
				f.sc.Now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
			}
			f.writeAgy(agyLogs + "transcript_full.jsonl")
			stats := f.scan()
			f.indexed("full appeared", agyLogs+"transcript_full.jsonl")
			if stats.Pruned != 1 || stats.Deferred != 0 {
				t.Errorf("stats = %+v, want the compact row replaced", stats)
			}
		})
	}
}

// summaries replaces the conversation summary database with one row
// per conversation given as id, title, workspace.
func (f *fixture) summaries(rows ...[3]string) {
	f.t.Helper()
	path := f.path("conversation_summaries.db")
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY, title TEXT, workspace_uris TEXT,
		parent_conversation_id TEXT, nesting_depth INTEGER)`); err != nil {
		f.t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?, ?, ?, '', 0)`, r[0], r[1], `["file://`+r[2]+`"]`); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) conversations(step string, want ...string) {
	f.t.Helper()
	rows, err := f.ix.ListSessions(context.Background(), 10)
	if err != nil {
		f.t.Fatal(err)
	}
	got := []string{}
	for _, r := range rows {
		got = append(got, r.ID+"|"+r.Title+"|"+r.CWD)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		f.t.Errorf("%s: rows = %q, want %q", step, got, want)
	}
}

func (f *fixture) transcript(conv string) {
	f.t.Helper()
	f.writeAgy("brain/" + conv + "/.system_generated/logs/transcript_full.jsonl")
}

func TestSummaryChangesReachUnchangedTranscripts(t *testing.T) {
	f := agyFixture(t)
	f.transcript("a")
	f.scan()
	f.conversations("no database yet", "a||")

	f.summaries([3]string{"a", "First title", "/work/open"})
	f.scan()
	f.conversations("late summary", "a|First title|/work/open")
	if stats := f.scan(); stats.Indexed != 0 {
		t.Errorf("unchanged summary reparsed %d logs", stats.Indexed)
	}

	f.summaries([3]string{"a", "Renamed", "/work/open"})
	f.scan()
	f.conversations("renamed", "a|Renamed|/work/open")

	f.sc.Config.Exclusions = []string{"/work/private"}
	f.summaries([3]string{"a", "Renamed", "/work/private"})
	if stats := f.scan(); stats.Excluded != 1 {
		t.Errorf("Excluded = %d, want the late workspace excluded", stats.Excluded)
	}
	f.conversations("late workspace")
}

func TestUnreadableSummariesKeepWhatIsKnown(t *testing.T) {
	damage := map[string]func(f *fixture){
		"damaged": func(f *fixture) {
			if err := os.WriteFile(f.path("conversation_summaries.db"), []byte("not a database"), 0o600); err != nil {
				f.t.Fatal(err)
			}
		},
		"vanished": func(f *fixture) { f.remove("conversation_summaries.db") },
	}
	for name, breakIt := range damage {
		t.Run(name, func(t *testing.T) {
			f := agyFixture(t)
			f.sc.Config.Exclusions = []string{"/work/private"}
			f.transcript("a")
			f.transcript("secret")
			rows := [][3]string{{"a", "Title", "/work/open"}, {"secret", "Hidden", "/work/private"}}
			f.summaries(rows...)
			f.scan()
			f.conversations("readable", "a|Title|/work/open")

			breakIt(f)
			f.transcript("a") // changed, so it is parsed again
			stats := f.scan()
			f.conversations("unreadable", "a|Title|/work/open")
			if !slices.Contains(stats.FailedRoots, f.path("conversation_summaries.db")) {
				t.Errorf("FailedRoots = %v, want the database reported", stats.FailedRoots)
			}

			f.summaries(rows...)
			f.scan()
			f.conversations("readable again", "a|Title|/work/open")
		})
	}
}

func TestUnreadableSummariesDoNotHoldBackWithoutExclusions(t *testing.T) {
	f := agyFixture(t)
	f.transcript("a")
	if err := os.WriteFile(f.path("conversation_summaries.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.scan()
	f.conversations("indexed without metadata", "a||")
}
