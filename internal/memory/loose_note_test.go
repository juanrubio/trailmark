package memory_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

// looseRoot is a Claude projects root with a loose note and no project
// memory folder, which is read as a notes directory of its own.
func looseRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(linkedTemp(t), "projects")
	for path, content := range map[string]string{
		"loose.md":                       "# Loose\n",
		"topic/idea.md":                  "# Idea\n",
		"topic/-dashed/deeper.md":        "# Deeper\n",
		"-work-secret/s.jsonl":           "{\"cwd\":\"/work/secret\"}\n",
		"-work-secret/MEMORY.md":         "# Secret index\n",
		"-work-secret/notes.md":          "# Secret notes\n",
		"-work-secret/sub/agent/deep.md": "# Secret deep\n",
		"-no-logs/plan.md":               "# Encoded name only\n",
		"renamed/s.jsonl":                "{\"cwd\":\"/work/secret\"}\n",
		"renamed/plan.md":                "# Logs only\n",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(path)), content)
	}
	return root
}

func titles(cat *memory.Catalog) string {
	var out []string
	for _, e := range cat.Entries {
		out = append(out, e.Title)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func TestLooseNotesRootLeavesProjectFoldersAlone(t *testing.T) {
	root := looseRoot(t)
	// Neither a file link nor a folder link leads back into one.
	symlink(t, filepath.Join(root, "-work-secret"), filepath.Join(root, "topic", "shortcut"))
	symlink(t, filepath.Join(root, "-work-secret", "notes.md"), filepath.Join(root, "alias.md"))
	roots := []memory.Root{{Provider: model.ProviderClaudeCode, Path: root}}
	for name, excluded := range map[string]func(string) bool{
		"project excluded": func(p string) bool { return p == "/work/secret" },
		"no exclusion":     nil,
	} {
		cat := load(t, memory.Options{Roots: roots, Excluded: excluded})
		if got, want := titles(cat), "Deeper, Idea, Loose"; got != want {
			t.Errorf("%s: read %q, want %q", name, got, want)
		}
		if got := skippedText(cat); strings.Contains(got, "-work-secret") {
			t.Errorf("%s: project folder named: %q", name, got)
		}
	}
}

func TestLooseNotesRootKeepsANestedRootInAProjectFolder(t *testing.T) {
	root := looseRoot(t)
	nested := filepath.Join(root, "-work-secret", "sub", "agent")
	if _, err := os.Stat(nested); err != nil {
		t.Fatal(err)
	}
	// Added as a root of its own, it is no longer covered by the parent.
	cat := load(t, memory.Options{Roots: []memory.Root{
		{Provider: model.ProviderClaudeCode, Path: root},
		{Provider: model.ProviderClaudeCode, Path: nested},
	}})
	if len(byTitle(cat, "Secret deep")) != 1 {
		t.Errorf("explicitly added folder not read: %q", titles(cat))
	}
}

func TestLooseNotesRootCannotListAProjectFolder(t *testing.T) {
	root := looseRoot(t)
	dir := filepath.Join(root, "-work-secret")
	symlink(t, filepath.Join(dir, "notes.md"), filepath.Join(root, "alias.md"))
	// Traversable, so a link through it still opens, but not listable.
	if err := os.Chmod(dir, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	cat := load(t, memory.Options{Roots: []memory.Root{{Provider: model.ProviderClaudeCode, Path: root}}})
	if got := titles(cat); strings.Contains(got, "Secret") {
		t.Errorf("read %q", got)
	}
}
