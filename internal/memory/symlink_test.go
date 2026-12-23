package memory_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
}

// linkedTemp is a temporary directory with its own symlinks resolved,
// so that reported targets can be compared literally.
func linkedTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func skippedText(cat *memory.Catalog) string {
	var all []string
	for _, s := range cat.Sources {
		all = append(all, s.Skipped...)
	}
	return strings.Join(all, "\n")
}

func TestSymlinkedClaudeMemoryFolderIsReportedAndAddable(t *testing.T) {
	dir := linkedTemp(t)
	projects, target := filepath.Join(dir, "projects"), filepath.Join(dir, "dotfiles", "notes")
	writeFile(t, filepath.Join(target, "MEMORY.md"), "# Linked note\n\nlinkedbody\n")
	link := filepath.Join(projects, "-work-a", "memory")
	symlink(t, target, link)
	cat := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderClaudeCode, Path: projects}}})
	if len(cat.Entries) != 0 {
		t.Fatal("a linked folder must not be followed")
	}
	got := skippedText(cat)
	for _, want := range []string{link, target, "claude-code memory root"} {
		if !strings.Contains(got, want) {
			t.Errorf("report %q missing %q", got, want)
		}
	}
	// The advice must work.
	added := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderClaudeCode, Path: target}}})
	if len(byTitle(added, "Linked note")) != 1 {
		t.Errorf("adding the target as a root did not read it: %+v", added.Entries)
	}
}

func TestSymlinkedRolloutSummariesAreReportedWithoutBadAdvice(t *testing.T) {
	dir := linkedTemp(t)
	mem, target := filepath.Join(dir, "memories"), filepath.Join(dir, "dotfiles", "summaries")
	writeFile(t, filepath.Join(mem, "MEMORY.md"), "# Consolidated\n")
	writeFile(t, filepath.Join(target, "one.md"), "cwd: /work/a\n\n# One\n")
	symlink(t, target, filepath.Join(mem, "rollout_summaries"))
	cat := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderCodex, Path: mem}}})
	got := skippedText(cat)
	if !strings.Contains(got, target) || cat.Sources[0].State != "ok" {
		t.Errorf("state %q report %q", cat.Sources[0].State, got)
	}
	// Added as a root, summaries would lose their recorded project,
	// which project exclusions depend on. So it is not suggested.
	if strings.Contains(got, "add it") {
		t.Errorf("must not suggest adding rollout summaries: %q", got)
	}
}

func TestSymlinkedDirectoriesMetWhileCollectingAreReported(t *testing.T) {
	dir := linkedTemp(t)
	mem := filepath.Join(dir, "p", "memory")
	writeFile(t, filepath.Join(mem, "note.md"), "# Own\n")
	writeFile(t, filepath.Join(mem, "sub", "inner.md"), "# Inner\n")
	target := filepath.Join(dir, "topics")
	writeFile(t, filepath.Join(target, "topic.md"), "# Topic\n")
	symlink(t, target, filepath.Join(mem, "topics"))
	symlink(t, filepath.Join(mem, "sub"), filepath.Join(mem, "alias"))
	symlink(t, filepath.Join(dir, "gone"), filepath.Join(mem, "broken"))
	symlink(t, filepath.Join(mem, "loop"), filepath.Join(mem, "loop"))
	symlink(t, filepath.Join(mem, "note.md"), filepath.Join(mem, "plain-file-link"))
	cat := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderClaudeCode, Path: mem}}})
	if src := cat.Sources[0]; src.State != "ok" || src.Entries != 2 {
		t.Fatalf("source = %+v", src)
	}
	lines := map[string]string{}
	for _, l := range cat.Sources[0].Skipped {
		name, _, _ := strings.Cut(strings.TrimPrefix(l, mem+string(filepath.Separator)), ":")
		lines[name] = l
	}
	if len(lines) != 4 {
		t.Fatalf("skipped = %q", cat.Sources[0].Skipped)
	}
	for name, want := range map[string]string{"topics": target, "alias": "already part of this source", "broken": "broken", "loop": "loop"} {
		if !strings.Contains(lines[name], want) {
			t.Errorf("%s: %q missing %q", name, lines[name], want)
		}
	}
}

func TestExcludedSymlinkTargetIsNotNamed(t *testing.T) {
	dir := linkedTemp(t)
	projects, target := filepath.Join(dir, "projects"), filepath.Join(dir, "private-stuff")
	writeFile(t, filepath.Join(target, "MEMORY.md"), "# Private\n")
	symlink(t, target, filepath.Join(projects, "-work-a", "memory"))
	mem := filepath.Join(dir, "memories")
	writeFile(t, filepath.Join(mem, "MEMORY.md"), "# Consolidated\n")
	symlink(t, target, filepath.Join(mem, "rollout_summaries"))
	symlink(t, filepath.Join(target, "gone"), filepath.Join(mem, "extensions"))
	cat := load(t, memory.Options{
		Roots: []memory.Root{
			{Provider: model.ProviderClaudeCode, Path: projects},
			{Provider: model.ProviderCodex, Path: mem},
		},
		Excluded: func(p string) bool {
			resolved, err := filepath.EvalSymlinks(p)
			if err != nil {
				resolved = p
			}
			return strings.HasPrefix(resolved, target)
		},
	})
	if got := skippedText(cat); strings.Contains(got, "private-stuff") {
		t.Errorf("excluded target named: %q", got)
	}
}

func TestSymlinkedWholeCodexMemoriesFolder(t *testing.T) {
	dir := linkedTemp(t)
	home, target := filepath.Join(dir, "home"), filepath.Join(dir, "dotfiles", "mem")
	writeFile(t, filepath.Join(target, "MEMORY.md"), "# Linked consolidated\n")
	symlink(t, target, filepath.Join(home, "memories"))
	cat := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderCodex, Path: home}}})
	if got := skippedText(cat); !strings.Contains(got, target) || !strings.Contains(got, "codex memory root") {
		t.Errorf("report = %q", got)
	}
	added := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderCodex, Path: target}}})
	if len(byTitle(added, "Linked consolidated")) != 1 {
		t.Errorf("adding the target as a root did not read it: %+v", added.Entries)
	}
}

func TestSymlinkedClaudeProjectFolderIsReported(t *testing.T) {
	dir := linkedTemp(t)
	projects, target := filepath.Join(dir, "projects"), filepath.Join(dir, "elsewhere")
	writeFile(t, filepath.Join(projects, "-work-a", "memory", "note.md"), "# Own\n")
	writeFile(t, filepath.Join(target, "memory", "linked.md"), "# Linked\n")
	link := filepath.Join(projects, "-work-b")
	symlink(t, target, link)
	roots := []memory.Root{{Provider: model.ProviderClaudeCode, Path: projects}}
	cat := load(t, memory.Options{Roots: roots})
	if got := skippedText(cat); !strings.Contains(got, link) || !strings.Contains(got, "memory subfolder") || len(cat.Entries) != 1 {
		t.Errorf("entries=%d report=%q", len(cat.Entries), got)
	}
	// A project known from the sessions to be excluded is not named.
	cat = load(t, memory.Options{
		Roots:              roots,
		ClaudeProjectByDir: map[string]string{link: "/work/b"},
		Excluded:           func(p string) bool { return p == "/work/b" },
	})
	if got := skippedText(cat); got != "" {
		t.Errorf("excluded project's link reported: %q", got)
	}
}

func TestSymlinksOfExcludedClaudeProjectsAreNotNamed(t *testing.T) {
	dir := linkedTemp(t)
	projects, target := filepath.Join(dir, "projects"), filepath.Join(dir, "hidden-target")
	writeFile(t, filepath.Join(target, "a.md"), "# A\n")
	// A loose note makes the root itself a store, walked a second time.
	writeFile(t, filepath.Join(projects, "loose.md"), "# Loose\n")
	writeFile(t, filepath.Join(projects, "-work-secret", "s.jsonl"), "{\"cwd\":\"/work/secret\"}\n")
	symlink(t, target, filepath.Join(projects, "-work-secret", "memory"))
	excluded := func(p string) bool { return p == "/work/secret" }
	roots := []memory.Root{{Provider: model.ProviderClaudeCode, Path: projects}}
	if got := skippedText(load(t, memory.Options{Roots: roots, Excluded: excluded})); got != "" {
		t.Errorf("excluded project's link reported: %q", got)
	}
	// Another project linking into an excluded project's folder.
	writeFile(t, filepath.Join(projects, "-work-hidden", "s.jsonl"), "{\"cwd\":\"/work/secret\"}\n")
	writeFile(t, filepath.Join(projects, "-work-hidden", "memory", "h.md"), "# H\n")
	symlink(t, filepath.Join(projects, "-work-hidden", "memory"), filepath.Join(projects, "-work-pub", "memory"))
	if got := skippedText(load(t, memory.Options{Roots: roots, Excluded: excluded})); strings.Contains(got, "-work-hidden") {
		t.Errorf("excluded project named as a target: %q", got)
	}
}

func TestSymlinkedSubfolderOfExtensionNotesIsReported(t *testing.T) {
	dir := linkedTemp(t)
	mem := filepath.Join(dir, "memories")
	writeFile(t, filepath.Join(mem, "extensions", "x", "notes", "own.md"), "# Own\n")
	link := filepath.Join(mem, "extensions", "x", "notes", "sub")
	symlink(t, filepath.Join(dir, "elsewhere"), link)
	if err := os.MkdirAll(filepath.Join(dir, "elsewhere"), 0o755); err != nil {
		t.Fatal(err)
	}
	cat := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderCodex, Path: mem}}})
	if got := skippedText(cat); !strings.Contains(got, link) {
		t.Errorf("report = %q", got)
	}
}
