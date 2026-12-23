package memory_test

import (
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func rawStore(t *testing.T) string {
	t.Helper()
	mem := filepath.Join(t.TempDir(), "memories")
	writeFile(t, filepath.Join(mem, "raw_memories.md"), "# Raw\n\n"+
		"## Thread `t-1`\n\nrawsecret\n\n## Thread `t-2`\n\nconflicted\n\n## Thread `t-3`\n\nunmatched\n\n## Thread `t-10`\n\nother id\n")
	for name, header := range map[string]string{
		"one":   "thread_id: t-1\ncwd: /work/secret",
		"again": "thread_id: t-1\ncwd: /work/secret",
		"bare":  "thread_id: t-1",
		"two-a": "thread_id: t-2\ncwd: /work/a",
		"two-b": "thread_id: t-2\ncwd: /work/b",
	} {
		writeFile(t, filepath.Join(mem, "rollout_summaries", name+".md"), header+"\n\n# "+name+"\n")
	}
	return mem
}

func rawByThread(cat *memory.Catalog) map[string]memory.Entry {
	out := map[string]memory.Entry{}
	for _, e := range cat.Entries {
		if e.Category == memory.CategoryRaw {
			out[e.ThreadID] = e
		}
	}
	return out
}

func TestRawThreadsTakeTheirRolloutProject(t *testing.T) {
	mem := rawStore(t)
	// Another store's summary for the same thread is not evidence.
	other := filepath.Join(t.TempDir(), "memories")
	writeFile(t, filepath.Join(other, "rollout_summaries", "x.md"), "thread_id: t-3\ncwd: /work/elsewhere\n\n# x\n")
	got := rawByThread(load(t, memory.Options{Roots: []memory.Root{
		{Provider: model.ProviderCodex, Path: mem}, {Provider: model.ProviderCodex, Path: other},
	}}))
	if e := got["t-1"]; e.ProjectCWD != "/work/secret" || e.ProjectEvidence != "rollout-header" {
		t.Errorf("t-1 = %q (%s), want the rollout project", e.ProjectCWD, e.ProjectEvidence)
	}
	for _, id := range []string{"t-2", "t-3", "t-10"} {
		if e := got[id]; e.ProjectCWD != "" || e.ProjectEvidence != "unknown" {
			t.Errorf("%s = %q (%s), want Unknown", id, e.ProjectCWD, e.ProjectEvidence)
		}
	}
}

func TestExcludingAProjectHidesItsRawThread(t *testing.T) {
	cat := load(t, memory.Options{
		Roots:    []memory.Root{{Provider: model.ProviderCodex, Path: rawStore(t)}},
		Excluded: func(p string) bool { return p == "/work/secret" },
	})
	if got := memory.Search(cat, "rawsecret", memory.Filter{}); len(got) != 0 {
		t.Error("raw thread of an excluded project is still visible")
	}
	if len(rawByThread(cat)) != 3 {
		t.Errorf("other threads must stay: %v", rawByThread(cat))
	}
}
