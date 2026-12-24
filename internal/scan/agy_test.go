package scan_test

import (
	"os"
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
