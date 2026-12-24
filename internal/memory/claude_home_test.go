package memory_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

// claudeHome is a whole Claude home: a projects folder beside the
// home's own notes.
func claudeHome(t *testing.T, homeNotes bool) string {
	t.Helper()
	home := filepath.Join(linkedTemp(t), ".claude")
	files := map[string]string{
		"projects/-work-secret/s1.jsonl":       "{\"cwd\":\"/work/secret\"}\n",
		"projects/-work-secret/memory/plan.md": "# Secret plan\n",
		"projects/-work-secret/notes.md":       "# Secret notes\n",
		"projects/-work-open/s1.jsonl":         "{\"cwd\":\"/work/open\"}\n",
		"projects/-work-open/memory/todo.md":   "# Open todo\n",
		"projects/-work-open/scratch.md":       "# Open scratch\n",
		"projects/stray.md":                    "# Stray\n",
	}
	if homeNotes {
		files["CLAUDE.md"] = "# Home notes\n"
		files["topic/idea.md"] = "# Idea\n"
		files["topic/backup/-work-secret/old.md"] = "# Copied by name\n"
		files["topic/backup/renamed/s.jsonl"] = "{}\n"
		files["topic/backup/renamed/old.md"] = "# Copied with logs\n"
	}
	for path, content := range files {
		writeFile(t, filepath.Join(home, filepath.FromSlash(path)), content)
	}
	return home
}

func claudeRoots(paths ...string) []memory.Root {
	var roots []memory.Root
	for _, p := range paths {
		roots = append(roots, memory.Root{Provider: model.ProviderClaudeCode, Path: p})
	}
	return roots
}

func notSecret(p string) bool { return p == "/work/secret" }

func checkProject(t *testing.T, cat *memory.Catalog, title, cwd string) {
	t.Helper()
	found := byTitle(cat, title)
	if len(found) != 1 || found[0].ProjectCWD != cwd {
		t.Errorf("%q: got %d entries, want one in %q (read %q)", title, len(found), cwd, titles(cat))
	}
}

func TestClaudeHomeReadsProjectsAsProjectStores(t *testing.T) {
	for _, homeNotes := range []bool{true, false} {
		home := claudeHome(t, homeNotes)
		// Links in the home do not lead back into projects.
		if homeNotes {
			symlink(t, filepath.Join(home, "projects", "-work-secret", "notes.md"), filepath.Join(home, "alias.md"))
			symlink(t, filepath.Join(home, "projects", "-work-secret"), filepath.Join(home, "topic", "shortcut"))
		}
		cat := load(t, memory.Options{Roots: claudeRoots(home), Excluded: notSecret})
		want := "Open todo"
		if homeNotes {
			want = "Home notes, Idea, Open todo"
		}
		if got := titles(cat); got != want {
			t.Errorf("home notes %v: read %q, want %q", homeNotes, got, want)
		}
		checkProject(t, cat, "Open todo", "/work/open")
		if got := skippedText(cat); strings.Contains(got, "-work-secret") {
			t.Errorf("excluded project named: %q", got)
		}
	}
}

func TestClaudeHomeBesideItsProjectsRoot(t *testing.T) {
	for _, homeNotes := range []bool{true, false} {
		home := claudeHome(t, homeNotes)
		projects := filepath.Join(home, "projects")
		outside := filepath.Join(filepath.Dir(home), "elsewhere")
		writeFile(t, filepath.Join(outside, "n.md"), "# Elsewhere\n")
		symlink(t, outside, filepath.Join(projects, "-work-linked", "memory"))
		symlink(t, filepath.Join(outside, "n.md"), filepath.Join(projects, "-work-open", "memory", "out.md"))
		for _, roots := range [][]memory.Root{claudeRoots(home, projects), claudeRoots(projects, home)} {
			cat := load(t, memory.Options{Roots: roots, Excluded: notSecret})
			checkProject(t, cat, "Open todo", "/work/open")
			if len(cat.Sources) != 2 {
				t.Fatalf("home notes %v: the default root was dropped: %+v", homeNotes, cat.Sources)
			}
			seen := map[string]int{}
			for _, d := range cat.Documents {
				seen[d.Path]++
			}
			for _, s := range cat.Sources {
				for _, msg := range s.Skipped {
					seen[msg]++
				}
			}
			for what, n := range seen {
				if n != 1 {
					t.Errorf("home notes %v: listed %d times: %s", homeNotes, n, what)
				}
			}
			if !strings.Contains(skippedText(cat), "-work-linked") {
				t.Errorf("home notes %v: linked memory folder not reported", homeNotes)
			}
		}
		// Alone, the home reports it as the projects root does.
		cat := load(t, memory.Options{Roots: claudeRoots(home)})
		if !strings.Contains(skippedText(cat), "-work-linked") {
			t.Errorf("home notes %v: linked memory folder not reported by the home", homeNotes)
		}
	}
}

func TestClaudeHomeKeepsARootAddedInsideAProject(t *testing.T) {
	home := claudeHome(t, true)
	inside := filepath.Join(home, "projects", "-work-open", "docs")
	writeFile(t, filepath.Join(inside, "guide.md"), "# Guide\n")
	cat := load(t, memory.Options{Roots: claudeRoots(home, inside)})
	if len(byTitle(cat, "Guide")) != 1 {
		t.Errorf("explicitly added folder not read: %q", titles(cat))
	}
}
