package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

// configFile points the config directory at a temporary one holding
// body, and returns the file.
func configFile(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TRAILMARK_CONFIG_DIR", dir)
	path := filepath.Join(dir, "config.json")
	writeConfig(t, path, body)
	return path
}

func writeConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func window(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

type saved struct {
	Theme      string        `json:"theme"`
	Days       *int          `json:"indexing_days"`
	Roots      []config.Root `json:"roots"`
	Exclusions []string      `json:"exclusions"`
	Future     string        `json:"future_setting"`
}

func readSaved(t *testing.T, path string) saved {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s saved
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return s
}

func save(t *testing.T, cfg *config.Config) {
	t.Helper()
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveKeepsChangesMadeInAnotherWindow(t *testing.T) {
	path := configFile(t, `{"exclusions":["/work/old","/work/drop"],"theme":"green","future_setting":"kept"}`)
	a, b := window(t), window(t)
	b.AddExclusion("/work/from-b")
	b.RemoveExclusion("/work/old")
	save(t, b)
	a.Theme = "blue"
	a.RemoveExclusion("/work/drop")
	save(t, a)
	got := readSaved(t, path)
	if !slices.Equal(got.Exclusions, []string{"/work/from-b"}) || got.Theme != "blue" || got.Future != "kept" {
		t.Errorf("file: %+v", got)
	}
	// The live settings take the merged result.
	if !a.Excluded("/work/from-b") || a.Excluded("/work/old") || a.Excluded("/work/drop") {
		t.Errorf("live exclusions: %v", a.Exclusions)
	}
}

func TestSaveWritesSingleValuesOnlyWhenChanged(t *testing.T) {
	path := configFile(t, `{"theme":"green","indexing_days":7}`)
	a, b := window(t), window(t)
	b.Theme = "amber"
	save(t, b)
	if err := b.SetIndexingScope(30); err != nil {
		t.Fatal(err)
	}
	a.AddRoot(config.Root{Provider: model.ProviderCodex, Path: "/extra"})
	save(t, a)
	got := readSaved(t, path)
	if got.Theme != "amber" || got.Days == nil || *got.Days != 30 || len(got.Roots) != 1 {
		t.Errorf("file: %+v", got)
	}
	if a.Theme != "amber" {
		t.Errorf("live theme %q", a.Theme)
	}
}

func TestSaveKeepsAHandEdit(t *testing.T) {
	path := configFile(t, `{}`)
	a := window(t)
	writeConfig(t, path, `{"exclusions":["/work/by-hand"]}`)
	a.Theme = "blue"
	save(t, a)
	if got := readSaved(t, path); !slices.Equal(got.Exclusions, []string{"/work/by-hand"}) {
		t.Errorf("file: %+v", got)
	}
}

func TestSaveDoesNotReplaceAnInvalidFile(t *testing.T) {
	for _, broken := range []string{`{"exclusions":["/work/a"],`, `{"roots":[{"provider":"nope","path":"/x"}]}`} {
		path := configFile(t, `{}`)
		a := window(t)
		writeConfig(t, path, broken)
		a.Theme = "blue"
		if err := a.Save(); err == nil || !strings.Contains(err.Error(), "config.json") {
			t.Errorf("error %v", err)
		}
		if got, _ := os.ReadFile(path); string(got) != broken {
			t.Errorf("file replaced by %s", got)
		}
	}
}

func TestSaveUpdatesASymlinkedConfig(t *testing.T) {
	path := configFile(t, `{}`)
	target := filepath.Join(t.TempDir(), "dotfiles.json")
	writeConfig(t, target, `{"exclusions":["/work/a"]}`)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	a := window(t)
	a.Theme = "blue"
	save(t, a)
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink replaced: %v %v", info, err)
	}
	if got := readSaved(t, target); got.Theme != "blue" || len(got.Exclusions) != 1 {
		t.Errorf("target: %+v", got)
	}
	for _, dir := range []string{filepath.Dir(path), filepath.Dir(target)} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Errorf("temporary file left in %s: %v %v", dir, entries, err)
		}
	}
}

func TestSettingsChangesBesideReaders(t *testing.T) {
	configFile(t, `{"exclusions":["/work/a"]}`)
	a := window(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			a.Excluded("/work/a/x")
			a.EffectiveRoots()
			a.IndexingScope()
		}
	}()
	for range 20 {
		a.AddExclusion("/work/b")
		a.AddRoot(config.Root{Provider: model.ProviderCodex, Path: "/extra"})
		save(t, a)
		a.RemoveExclusion("/work/b")
		a.RemoveConfiguredRoot(model.ProviderCodex, "/extra")
		save(t, a)
	}
	<-done
}

func TestReloadPicksUpTheFileOrKeepsMemory(t *testing.T) {
	path := configFile(t, `{"exclusions":["/work/a"]}`)
	a := window(t)
	a.AddExclusion("/work/unsaved")
	writeConfig(t, path, `{"exclusions":["/work/b"],"disable_default_roots":true}`)
	if err := a.Reload(); err != nil {
		t.Fatal(err)
	}
	if a.Excluded("/work/a") || !a.Excluded("/work/b") || !a.Excluded("/work/unsaved") {
		t.Errorf("exclusions %v", a.Exclusions)
	}
	for _, broken := range []string{`{`, `{"indexing_days":3}`} {
		writeConfig(t, path, broken)
		if err := a.Reload(); err == nil || !a.Excluded("/work/b") {
			t.Errorf("error %v, exclusions %v", err, a.Exclusions)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.Reload(); err != nil || !a.Excluded("/work/b") {
		t.Errorf("removed file: %v %v", err, a.Exclusions)
	}
	// Saving then writes everything back.
	save(t, a)
	if got := readSaved(t, path); !slices.Equal(got.Exclusions, []string{"/work/b", "/work/unsaved"}) {
		t.Errorf("file: %+v", got)
	}
}

func TestReloadLeavesALiteralConfigAlone(t *testing.T) {
	configFile(t, `{"exclusions":["/work/a"]}`)
	cfg := &config.Config{}
	if err := cfg.Reload(); err != nil || cfg.Excluded("/work/a") {
		t.Errorf("%v %v", err, cfg.Exclusions)
	}
}

func TestUpdateAppliesToTheFileAsItIsNow(t *testing.T) {
	path := configFile(t, `{"theme":"green","exclusions":["/work/a"]}`)
	a, b := window(t), window(t)
	b.Theme = "blue"
	b.RemoveExclusion("/work/a")
	save(t, b)
	// Both choices match what this window still holds.
	err := a.Update(func(draft *config.Config) error {
		draft.Theme = "green"
		draft.AddExclusion("/work/a")
		return nil
	})
	if got := readSaved(t, path); err != nil || got.Theme != "green" || len(got.Exclusions) != 1 {
		t.Errorf("%v, file: %+v", err, got)
	}
}
