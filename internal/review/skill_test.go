package review

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review/reviewtest"
	"github.com/juanrubio/trailmark/skills"
)

func skillFile(t *testing.T, name string) string {
	t.Helper()
	data, err := fs.ReadFile(skills.Review(), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheSkillHasAHeader(t *testing.T) {
	header, _, ok := strings.Cut(strings.TrimPrefix(skillFile(t, "SKILL.md"), "---\n"), "\n---\n")
	if !ok || !regexp.MustCompile(`^name: trailmark-review\ndescription: [^:\n]{50,1000}$`).MatchString(header) {
		t.Errorf("header:\n%s", header)
	}
}

// An agent that cannot find a file guesses what is in it.
func TestTheSkillNamesOnlyFilesOfTheFolder(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Go"), call("ls"), result("a"), answer("Yes."))
	w.scan()
	folder, err := w.store.Write(t.Context(), w.ix, w.planOf(dir, Options{}), Start{Agent: model.ProviderCodex, Skill: skills.Review(), Now: w.now})
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile("`([a-zA-Z0-9_./-]+(?:\\.md|/))`")
	project := []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", "findings.md"}
	seen := 0
	for _, file := range []string{"SKILL.md", "format.md"} {
		for _, m := range named.FindAllStringSubmatch(read(t, folder, file), -1) {
			seen++
			if _, err := os.Stat(filepath.Join(folder, m[1])); err != nil && !slices.Contains(project, m[1]) {
				t.Errorf("%s names %s", file, m[1])
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d names seen", seen)
	}
}

// The example of the format is what Trailmark reads.
func TestTheFormatIsUnderstood(t *testing.T) {
	_, example, _ := strings.Cut(skillFile(t, "format.md"), "```markdown\n")
	example, _, ok := strings.Cut(example, "```")
	if !ok {
		t.Fatal("no example")
	}
	f := parseFindings(example)
	if f.finished || !slices.Equal(f.read, []string{"sessions/01-1.md", "sessions/01-2.md"}) || len(f.list) != 1 || len(f.sources) != 2 {
		t.Fatalf("read %+v", f)
	}
	one := f.list[0]
	if one.Title != "You ask for no push in every session" || !one.useful() || len(one.Text) != 4 {
		t.Errorf("finding %+v", one)
	}
	if s := f.sources[1]; s.session != 3 || s.message != 2 || s.quote != "don't push" {
		t.Errorf("source %+v", s)
	}
	if !parseFindings(strings.Replace(example, "Status: open", "Status: finished", 1)).finished {
		t.Error("the finished status is not read")
	}
	// Every word that Trailmark reads is explained.
	for _, word := range []string{"Status", "Read", "Mark", "Source"} {
		if !strings.Contains(skillFile(t, "format.md"), "- **"+word+"**") {
			t.Errorf("format.md does not explain %s", word)
		}
	}
}

func TestTheMadeUpProject(t *testing.T) {
	w := newWorld(t)
	made := reviewtest.In(filepath.Join(w.base, "trial"))
	if err := made.Make(); err != nil {
		t.Fatal(err)
	}
	w.cfg = made.Config
	plan := w.plan(made.Dir)
	if len(plan.Parts) != 6 || plan.Subagents != 0 {
		t.Fatalf("%d sessions", len(plan.Parts))
	}
	folder := w.start(plan)
	push, port := 0, 0
	for _, file := range conversationFiles(t, folder) {
		text := read(t, folder, file)
		if strings.Contains(text, "push") {
			push++
		}
		if strings.Contains(text, "47123") {
			port++
		}
		for _, no := range []string{reviewtest.Token, "linter"} {
			if strings.Contains(text, no) {
				t.Errorf("%s has %q", file, no)
			}
		}
	}
	if push != 4 || port != 4 {
		t.Errorf("no push in %d sessions, the port in %d", push, port)
	}
	if text := read(t, folder, "sessions", "04-1.md"); !strings.Contains(text, "BRIDGE_TOKEN="+hidden) {
		t.Errorf("the token is not hidden in\n%s", text)
	}
}

func TestHowTheAgentsAreStarted(t *testing.T) {
	message := "Do the Trailmark review in /a b/it's. Read SKILL.md there first."
	for agent, want := range map[model.Provider][]string{
		model.ProviderClaudeCode: {"claude", message, "--add-dir", "/a b/it's"},
		model.ProviderCodex:      {"codex", message, "--add-dir", "/a b/it's"},
		model.ProviderAgy:        {"agy", "-i", message, "--add-dir", "/a b/it's"},
	} {
		if got, err := Command(agent, "/a b/it's"); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q, %v", agent, got, err)
		}
	}
	if _, err := Command("other", "/a"); err == nil {
		t.Error("an unknown harness can be started")
	}
}
