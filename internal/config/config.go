// Package config loads Trailmark's own configuration: discovery roots
// and exclusions. It never reads or writes provider configuration.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/juanrubio/trailmark/internal/model"
)

// Root is one directory scanned for native session logs.
type Root struct {
	Provider model.Provider `json:"provider"`
	Path     string         `json:"path"`
}

// Config is the on-disk configuration shape. Roots holds only
// user-configured roots; detected defaults live in extraRoots and
// are never persisted back as if the user had configured them.
type Config struct {
	IndexingDays        *int `json:"indexing_days,omitempty"`
	mu                  sync.RWMutex
	Theme               string   `json:"theme,omitempty"`
	Roots               []Root   `json:"roots,omitempty"`
	MemoryRoots         []Root   `json:"memory_roots,omitempty"`
	Exclusions          []string `json:"exclusions,omitempty"`
	DisableDefaultRoots bool     `json:"disable_default_roots,omitempty"`
	// AgentOptions are arguments the user adds to a harness's commands.
	// They are set in the file only.
	AgentOptions map[model.Provider][]string `json:"agent_options,omitempty"`

	extraRoots []Root
	// lastRead is the file as last read or written, nil if there was
	// none; loaded marks a Config that Load produced.
	lastRead []byte
	loaded   bool
}

// Dir returns Trailmark's configuration directory.
func Dir() (string, error) {
	if v := os.Getenv("TRAILMARK_CONFIG_DIR"); v != "" {
		return v, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate config dir: %w", err)
	}
	return filepath.Join(base, "trailmark"), nil
}

// DataDir returns the directory holding Trailmark's derived index data.
func DataDir() (string, error) {
	if v := os.Getenv("TRAILMARK_DATA_DIR"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home dir: %w", err)
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "trailmark"), nil
	}
	return filepath.Join(home, ".local", "share", "trailmark"), nil
}

// IndexPath returns the SQLite index location inside DataDir.
func IndexPath() (string, error) {
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "index.db"), nil
}

// DefaultRoots returns the known native log locations that exist on
// disk, including those under CODEX_HOME and CLAUDE_CONFIG_DIR.
func DefaultRoots() []Root {
	var roots []Root
	for _, c := range DefaultRootCandidates() {
		if info, err := os.Stat(c.Path); err == nil && info.IsDir() {
			roots = append(roots, c)
		}
	}
	return roots
}

// DefaultRootCandidates returns every default log location, whether or
// not it exists.
func DefaultRootCandidates() []Root {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	candidates := []Root{
		{Provider: model.ProviderClaudeCode, Path: filepath.Join(home, ".claude", "projects")},
		{Provider: model.ProviderCodex, Path: filepath.Join(home, ".codex", "sessions")},
		{Provider: model.ProviderAgy, Path: filepath.Join(home, ".gemini", "antigravity-cli", "brain")},
	}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		candidates = append(candidates, Root{Provider: model.ProviderClaudeCode, Path: filepath.Join(dir, "projects")})
	}
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		candidates = append(candidates, Root{Provider: model.ProviderCodex, Path: filepath.Join(dir, "sessions")})
	}
	return candidates
}

// Load reads the config file. A missing file yields detected default
// roots and no exclusions. Configured roots are additional to defaults
// only when they name a different path.
func Load() (*Config, error) {
	path, err := filePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Config{extraRoots: DefaultRoots(), loaded: true}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	v, err := parseFile(path, data)
	if err != nil {
		return nil, err
	}
	cfg := &Config{lastRead: data, loaded: true}
	cfg.setValuesLocked(v.expanded())
	return cfg, nil
}

// Snapshot returns an independent copy safe to read from another
// goroutine while the live config is changed (for example by
// Settings). Slice contents are copied.
func (c *Config) Snapshot() *Config {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.copyLocked()
}

func (c *Config) copyLocked() *Config {
	v := c.valuesLocked()
	return &Config{
		IndexingDays:        v.IndexingDays,
		Theme:               c.Theme,
		Roots:               v.Roots,
		MemoryRoots:         v.MemoryRoots,
		Exclusions:          v.Exclusions,
		DisableDefaultRoots: c.DisableDefaultRoots,
		AgentOptions:        v.AgentOptions,
		extraRoots:          slices.Clone(c.extraRoots),
	}
}

// AddRoot records a configured root and reports whether it changed.
func (c *Config) AddRoot(r Root) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.ContainsFunc(c.Roots, sameRoot(r.Provider, r.Path)) {
		return false
	}
	c.Roots = append(slices.Clone(c.Roots), r)
	return true
}

// RemoveConfiguredRoot drops a user-configured root.
func (c *Config) RemoveConfiguredRoot(provider model.Provider, path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return removeAll(&c.Roots, sameRoot(provider, path))
}

// IsConfiguredRoot reports whether the root came from the config file.
func (c *Config) IsConfiguredRoot(provider model.Provider, path string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.ContainsFunc(c.Roots, sameRoot(provider, path))
}

// AddMemoryRoot records a configured memory root and reports whether it changed.
func (c *Config) AddMemoryRoot(r Root) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.ContainsFunc(c.MemoryRoots, sameRoot(r.Provider, r.Path)) {
		return false
	}
	c.MemoryRoots = append(slices.Clone(c.MemoryRoots), r)
	return true
}

// RemoveMemoryRoot drops a user-configured memory root.
func (c *Config) RemoveMemoryRoot(provider model.Provider, path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return removeAll(&c.MemoryRoots, sameRoot(provider, path))
}

// RemoveConfiguredMemoryRoot is an alias for RemoveMemoryRoot.
func (c *Config) RemoveConfiguredMemoryRoot(provider model.Provider, path string) bool {
	return c.RemoveMemoryRoot(provider, path)
}

// IsConfiguredMemoryRoot reports whether the memory root came from the config file.
func (c *Config) IsConfiguredMemoryRoot(provider model.Provider, path string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.ContainsFunc(c.MemoryRoots, sameRoot(provider, path))
}

// AddExclusion records an exclusion path.
func (c *Config) AddExclusion(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.ContainsFunc(c.Exclusions, samePath(path)) {
		return false
	}
	c.Exclusions = append(slices.Clone(c.Exclusions), path)
	return true
}

// RemoveExclusion drops an exclusion path.
func (c *Config) RemoveExclusion(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return removeAll(&c.Exclusions, samePath(path))
}

func sameRoot(provider model.Provider, path string) func(Root) bool {
	same := samePath(path)
	return func(r Root) bool { return r.Provider == provider && same(r.Path) }
}

func samePath(path string) func(string) bool {
	canon := Canonical(path)
	return func(other string) bool { return Canonical(other) == canon }
}

// removeAll drops every match, so that an entry another window wrote
// in a second spelling goes too, and reports whether any did.
func removeAll[T any](list *[]T, match func(T) bool) bool {
	kept := slices.DeleteFunc(slices.Clone(*list), match)
	removed := len(kept) != len(*list)
	*list = kept
	return removed
}

// EffectiveRoots returns configured roots plus detected defaults
// (unless disabled), deduplicated by provider plus canonical path.
// A Config built directly uses exactly the roots it names.
func (c *Config) EffectiveRoots() []Root {
	snap := c.Snapshot()
	seen := map[string]bool{}
	var out []Root
	all := snap.Roots
	if !snap.DisableDefaultRoots {
		all = append(all, snap.extraRoots...)
	}
	for _, r := range all {
		key, err := canonical(r.Path)
		if err != nil {
			key = filepath.Clean(r.Path)
		}
		key = string(r.Provider) + "|" + key
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

// Excluded reports whether path falls under any configured exclusion.
// Exclusions match on a path-boundary prefix of the canonical path.
func (c *Config) Excluded(path string) bool {
	canon, err := canonical(path)
	if err != nil {
		canon = filepath.Clean(path)
	}
	// Copied, so that resolving links does not hold the lock.
	c.mu.RLock()
	exclusions := slices.Clone(c.Exclusions)
	c.mu.RUnlock()
	for _, ex := range exclusions {
		exCanon, err := canonical(ex)
		if err != nil {
			exCanon = filepath.Clean(ex)
		}
		if canon == exCanon || strings.HasPrefix(canon, exCanon+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// Not filepath.EvalSymlinks first: Excluded runs for every log, and
	// a missing path, such as a deleted exclusion, would be walked twice.
	return resolveExisting(abs), nil
}

// maxLinks bounds link following, so a loop of links ends.
const maxLinks = 40

// resolveExisting resolves an absolute path as far as it exists,
// following dangling links by their text, and appends the rest. A path
// therefore keeps the same form after it, or a link's target, is
// deleted or unmounted.
func resolveExisting(abs string) string {
	separator := string(filepath.Separator)
	volume := filepath.VolumeName(abs) + separator
	resolved, rest := volume, strings.Split(abs[len(volume):], separator)
	for links := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved) // resolved holds no links
			continue
		}
		// Both parts are clean, so Join's cleaning is not needed.
		next := resolved + separator + name
		if strings.HasSuffix(resolved, separator) {
			next = resolved + name
		}
		info, err := os.Lstat(next)
		if err != nil {
			return filepath.Join(append([]string{next}, rest...)...)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			resolved = next
			continue
		}
		target, err := os.Readlink(next)
		if links++; err != nil || links > maxLinks {
			return filepath.Join(append([]string{next}, rest...)...)
		}
		if filepath.IsAbs(target) {
			resolved = filepath.VolumeName(target) + separator
			target = target[len(resolved):]
		}
		rest = append(strings.Split(target, separator), rest...)
	}
	return resolved
}

// Canonical exposes canonical path resolution for dedupe decisions.
func Canonical(path string) string {
	c, err := canonical(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return c
}

// NormalizeTheme keeps absent or unsupported theme names on the default.
func NormalizeTheme(name string) string {
	switch name {
	case "blue", "amber", "monokai":
		return name
	default:
		return "green"
	}
}

// ValidIndexingDays lists the supported file modification age scopes; zero means all.
func ValidIndexingDays(days int) bool { return days == 0 || days == 7 || days == 30 }

// IndexingScope snapshots the configured age scope without waiting for scans.
func (c *Config) IndexingScope() (int, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.IndexingDays == nil {
		return 0, false
	}
	return *c.IndexingDays, true
}

// SetIndexingScope persists the scope and keeps the previous value on failure.
func (c *Config) SetIndexingScope(days int) error {
	if !ValidIndexingDays(days) {
		return fmt.Errorf("indexing_days must be 0, 7, or 30")
	}
	return c.Update(func(draft *Config) error {
		draft.IndexingDays = &days
		return nil
	})
}
