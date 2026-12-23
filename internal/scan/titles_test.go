package scan_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestCodexThreadNamesReloadOnEveryScan(t *testing.T) {
	ctx := context.Background()
	codexHome := filepath.Join(t.TempDir(), "codex-home")
	day := filepath.Join(codexHome, "sessions", "2026", "12", "20")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rollout := func(id string) string {
		return fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":"/work/names"}}`+"\n"+
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Request %s"}]}}`+"\n", id, id)
	}
	named := filepath.Join(day, "rollout-named.jsonl")
	write(named, rollout("named"))
	write(filepath.Join(day, "rollout-other.jsonl"), rollout("other"))
	namesPath := filepath.Join(codexHome, "session_index.jsonl")

	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	sc := newScanner(ix, &config.Config{DisableDefaultRoots: true, Roots: []config.Root{{Provider: model.ProviderCodex, Path: filepath.Join(codexHome, "sessions")}}})

	check := func(step, title string, indexed int, reported bool) {
		t.Helper()
		stats, err := sc.Scan(ctx)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if stats.Indexed != indexed {
			t.Errorf("%s: Indexed = %d, want %d", step, stats.Indexed, indexed)
		}
		if got := slices.Contains(stats.FailedRoots, namesPath); got != reported {
			t.Errorf("%s: FailedRoots = %v, want names file reported = %v", step, stats.FailedRoots, reported)
		}
		rows, err := ix.ListSessions(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			want := ""
			if row.ID == "named" {
				want = title
			}
			purpose := want
			if purpose == "" {
				purpose = "Request " + row.ID
			}
			if row.Title != want || row.Purpose != purpose {
				t.Errorf("%s: %s title=%q purpose=%q, want %q %q", step, row.ID, row.Title, row.Purpose, want, purpose)
			}
		}
	}

	check("no names file", "", 2, false)
	write(namesPath, `{"id":"named","thread_name":"First name"}`+"\n")
	check("named", "First name", 1, false)
	check("unchanged", "First name", 0, false)
	write(namesPath, `{"id":"named","thread_name":"First name"}`+"\n"+`{"id":"named","thread_name":"Renamed"}`+"\n")
	check("renamed", "Renamed", 1, false)

	write(namesPath, "{damaged\n")
	check("damaged names file", "Renamed", 0, true)
	write(named, rollout("named")+"\n")
	check("log changed while damaged", "Renamed", 1, true)

	if err := os.Remove(namesPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(namesPath, 0o755); err != nil {
		t.Fatal(err)
	}
	check("unreadable names file", "Renamed", 0, true)

	if err := os.Remove(namesPath); err != nil {
		t.Fatal(err)
	}
	check("name removed", "", 1, false)
}
