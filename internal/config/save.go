package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/juanrubio/trailmark/internal/model"
)

// Other windows and hand edits change the same file. A Config
// remembers the file as it last read it, and only what differs from
// that is this window's change; everything else follows the file.

// fileValues is the user-owned part of the configuration.
type fileValues struct {
	IndexingDays        *int     `json:"indexing_days,omitempty"`
	Theme               string   `json:"theme,omitempty"`
	Roots               []Root   `json:"roots,omitempty"`
	MemoryRoots         []Root   `json:"memory_roots,omitempty"`
	Exclusions          []string `json:"exclusions,omitempty"`
	DisableDefaultRoots bool     `json:"disable_default_roots,omitempty"`

	AgentOptions map[model.Provider][]string `json:"agent_options,omitempty"`
}

// ExpandPath returns the absolute path a configured entry names,
// which may start with "~/" for the user's home directory.
func ExpandPath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand %q: %w", path, err)
		}
		return filepath.Join(home, path[1:]), nil
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("path must be absolute or start with ~/: %q", path)
	}
	return path, nil
}

// expanded returns a copy of v with every path expanded. parseFile
// has checked those of the file.
func (v fileValues) expanded() fileValues {
	v.Roots, v.MemoryRoots = slices.Clone(v.Roots), slices.Clone(v.MemoryRoots)
	v.Exclusions = slices.Clone(v.Exclusions)
	for i := range v.Roots {
		v.Roots[i] = expandRoot(v.Roots[i])
	}
	for i := range v.MemoryRoots {
		v.MemoryRoots[i] = expandRoot(v.MemoryRoots[i])
	}
	for i := range v.Exclusions {
		v.Exclusions[i] = expandEntry(v.Exclusions[i])
	}
	return v
}

func expandEntry(path string) string {
	if full, err := ExpandPath(path); err == nil {
		return full
	}
	return path
}

func expandRoot(r Root) Root {
	r.Path = expandEntry(r.Path)
	return r
}

// parseFile validates the file's content, leaving paths as written.
// No content is an empty configuration.
func parseFile(path string, data []byte) (fileValues, error) {
	var v fileValues
	if data != nil {
		if err := json.Unmarshal(data, &v); err != nil {
			return v, fmt.Errorf("parse config %s: %w", path, err)
		}
	}
	known := func(p model.Provider) bool {
		return p == model.ProviderClaudeCode || p == model.ProviderCodex || p == model.ProviderAgy
	}
	for p := range v.AgentOptions {
		if !known(p) {
			return v, fmt.Errorf("parse config %s: unknown provider %q in agent_options", path, p)
		}
	}
	for _, r := range v.Roots {
		if !known(r.Provider) {
			return v, fmt.Errorf("parse config %s: unknown provider %q", path, r.Provider)
		}
		if r.Path == "" {
			return v, fmt.Errorf("parse config %s: root for provider %q has an empty path", path, r.Provider)
		}
	}
	for _, r := range v.MemoryRoots {
		if r.Provider != model.ProviderClaudeCode && r.Provider != model.ProviderCodex {
			return v, fmt.Errorf("parse config %s: unknown provider %q in memory root", path, r.Provider)
		}
		if r.Path == "" {
			return v, fmt.Errorf("parse config %s: memory root for provider %q has an empty path", path, r.Provider)
		}
	}
	check := func(field, value string) error {
		if _, err := ExpandPath(value); err != nil {
			return fmt.Errorf("parse config %s: %s: %w", path, field, err)
		}
		return nil
	}
	for _, r := range v.Roots {
		if err := check("roots", r.Path); err != nil {
			return v, err
		}
	}
	for _, r := range v.MemoryRoots {
		if err := check("memory_roots", r.Path); err != nil {
			return v, err
		}
	}
	for _, ex := range v.Exclusions {
		if err := check("exclusions", ex); err != nil {
			return v, err
		}
	}
	if v.IndexingDays != nil && !ValidIndexingDays(*v.IndexingDays) {
		return v, fmt.Errorf("parse config %s: indexing_days must be 0, 7, or 30", path)
	}
	v.Theme = NormalizeTheme(v.Theme)
	return v, nil
}

func (c *Config) valuesLocked() fileValues {
	v := fileValues{
		Theme:               NormalizeTheme(c.Theme),
		Roots:               slices.Clone(c.Roots),
		MemoryRoots:         slices.Clone(c.MemoryRoots),
		Exclusions:          slices.Clone(c.Exclusions),
		DisableDefaultRoots: c.DisableDefaultRoots,
		AgentOptions:        maps.Clone(c.AgentOptions),
	}
	for p, options := range v.AgentOptions {
		v.AgentOptions[p] = slices.Clone(options)
	}
	if c.IndexingDays != nil {
		days := *c.IndexingDays
		v.IndexingDays = &days
	}
	return v
}

func (c *Config) setValuesLocked(v fileValues) {
	c.IndexingDays, c.Theme = v.IndexingDays, v.Theme
	c.Roots, c.MemoryRoots, c.Exclusions = v.Roots, v.MemoryRoots, v.Exclusions
	c.DisableDefaultRoots, c.AgentOptions = v.DisableDefaultRoots, v.AgentOptions
	// Another window may have turned the default roots back on.
	if c.loaded && !c.DisableDefaultRoots && c.extraRoots == nil {
		c.extraRoots = DefaultRoots()
	}
}

// mergeValues applies to disk what live changed since base. Entries
// are compared by the path they name, and those kept from disk stay
// as written there.
func mergeValues(base, live, disk fileValues) fileValues {
	out := disk
	if !sameDays(base.IndexingDays, live.IndexingDays) {
		out.IndexingDays = live.IndexingDays
	}
	if base.Theme != live.Theme {
		out.Theme = live.Theme
	}
	if base.DisableDefaultRoots != live.DisableDefaultRoots {
		out.DisableDefaultRoots = live.DisableDefaultRoots
	}
	out.Roots = mergeList(base.Roots, live.Roots, disk.Roots, expandRoot)
	out.MemoryRoots = mergeList(base.MemoryRoots, live.MemoryRoots, disk.MemoryRoots, expandRoot)
	out.Exclusions = mergeList(base.Exclusions, live.Exclusions, disk.Exclusions, expandEntry)
	return out
}

func sameDays(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// mergeList applies to disk the entries live added to and removed
// from base. base and live hold expanded entries.
func mergeList[T comparable](base, live, disk []T, expand func(T) T) []T {
	var out []T
	var kept []T
	for _, entry := range disk {
		if full := expand(entry); slices.Contains(live, full) || !slices.Contains(base, full) {
			out, kept = append(out, entry), append(kept, full)
		}
	}
	for _, entry := range live {
		if !slices.Contains(base, entry) && !slices.Contains(kept, entry) {
			out = append(out, entry)
		}
	}
	return out
}

func filePath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// readLocked returns the file as it is now. A file that is not there
// reads as it was last, so that removing it loses no settings.
func (c *Config) readLocked(path string) ([]byte, fileValues, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data = c.lastRead
	} else if err != nil {
		return nil, fileValues{}, fmt.Errorf("read config %s: %w", path, err)
	}
	v, err := parseFile(path, data)
	return data, v, err
}

// Reload picks up what was changed in the file since it was last
// read, keeping changes not yet saved. On failure the settings in
// memory stand. A Config that was not loaded is left as it is.
func (c *Config) Reload() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		return nil
	}
	return c.reloadLocked()
}

func (c *Config) reloadLocked() error {
	path, err := filePath()
	if err != nil {
		return err
	}
	data, disk, err := c.readLocked(path)
	if err != nil {
		return err
	}
	base, err := parseFile(path, c.lastRead)
	if err != nil {
		return err
	}
	c.setValuesLocked(mergeValues(base.expanded(), c.valuesLocked(), disk).expanded())
	c.lastRead = data
	return nil
}

// Update picks up the file, lets change edit a private copy of the
// settings, and saves the result. The settings are as the file has
// them if change or the save fails.
func (c *Config) Update(change func(draft *Config) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.reloadLocked(); err != nil {
		return err
	}
	previous := c.valuesLocked()
	draft := c.copyLocked()
	if err := change(draft); err != nil {
		return err
	}
	c.setValuesLocked(draft.valuesLocked())
	if err := c.saveLocked(); err != nil {
		c.setValuesLocked(previous)
		return err
	}
	return nil
}

// Save writes this window's changes into the configuration file with
// user-only permissions, keeping unknown fields, and takes the merged
// result. Detected defaults are never written back. A file that
// cannot be parsed is left alone.
func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saveLocked()
}

func (c *Config) saveLocked() error {
	if c.IndexingDays != nil && !ValidIndexingDays(*c.IndexingDays) {
		return fmt.Errorf("indexing_days must be 0, 7, or 30")
	}
	path, err := filePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config dir %s: %w", filepath.Dir(path), err)
	}
	data, disk, err := c.readLocked(path)
	if err != nil {
		return err
	}
	base, err := parseFile(path, c.lastRead)
	if err != nil {
		return err
	}
	base = base.expanded()
	live := c.valuesLocked()
	merged := mergeValues(base, live, disk)

	// Only the changed keys are rewritten; the others stay as the
	// file has them.
	doc := map[string]json.RawMessage{}
	if data != nil {
		if err := json.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("parse config %s: %w", path, err)
		}
		if doc == nil {
			doc = map[string]json.RawMessage{}
		}
	}
	var encodeErr error
	set := func(key string, changed, empty bool, v any) {
		switch {
		case !changed:
		case empty:
			delete(doc, key)
		default:
			raw, err := json.Marshal(v)
			encodeErr = errors.Join(encodeErr, err)
			doc[key] = raw
		}
	}
	set("indexing_days", !sameDays(base.IndexingDays, live.IndexingDays), merged.IndexingDays == nil, merged.IndexingDays)
	set("theme", base.Theme != live.Theme, false, merged.Theme)
	set("roots", !slices.Equal(base.Roots, live.Roots), len(merged.Roots) == 0, merged.Roots)
	set("memory_roots", !slices.Equal(base.MemoryRoots, live.MemoryRoots), len(merged.MemoryRoots) == 0, merged.MemoryRoots)
	set("exclusions", !slices.Equal(base.Exclusions, live.Exclusions), len(merged.Exclusions) == 0, merged.Exclusions)
	set("disable_default_roots", base.DisableDefaultRoots != live.DisableDefaultRoots, !merged.DisableDefaultRoots, merged.DisableDefaultRoots)
	if encodeErr != nil {
		return fmt.Errorf("encode config: %w", encodeErr)
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	out = append(out, '\n')
	if err := replaceFile(path, out); err != nil {
		return err
	}
	c.setValuesLocked(merged.expanded())
	c.lastRead = out
	return nil
}

// replaceFile writes data atomically, through a temporary file of its
// own, so that a crash cannot corrupt the config. A symlinked path
// stays a symlink and its target is replaced.
func replaceFile(path string, data []byte) error {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	} else if link, err := os.Readlink(path); err == nil {
		// The target does not exist yet.
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		target = link
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".config-*.tmp") // mode 0600
	if err != nil {
		return fmt.Errorf("write config %s: %w", target, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone after the rename
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return fmt.Errorf("write config %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return fmt.Errorf("replace config %s: %w", target, err)
	}
	return nil
}
