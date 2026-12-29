// Package project says which project a folder belongs to: a Git
// repository with all its worktrees, or the folder alone.
package project

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/juanrubio/trailmark/internal/config"
)

// Info is what the filesystem says about one recorded directory.
type Info struct {
	Missing bool
	Repo    string // canonical Git common directory; "" outside a repository
	Top     string // worktree root holding the path
	Main    string // the repository's main root
	Linked  bool   // found through a linked worktree
}

// Resolve reads Git's on-disk layout to find the repository holding
// path; no git binary runs. It stats, so it belongs in a command, not in
// rendering or filtering. A missing path belongs to no repository, even
// when a parent that still exists does.
func Resolve(path, home string) Info {
	if !filepath.IsAbs(path) {
		return Info{Missing: true}
	}
	path = filepath.Clean(path)
	if _, err := os.Stat(path); err != nil {
		return Info{Missing: true}
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		// The home directory and the filesystem root are never the
		// project of what lies below them.
		if dir != path && (IsFilesystemRoot(dir) || (home != "" && config.Canonical(dir) == home)) {
			break
		}
		if common, linked, ok := gitCommonDir(dir); ok {
			info := Info{Repo: config.Canonical(common), Top: dir, Main: dir, Linked: linked}
			// A .git or .bare directory belongs to the folder holding it;
			// any other bare repository is its own root.
			base := filepath.Base(common)
			hidden := base == ".git" || base == ".bare"
			switch {
			case common == dir && hidden:
				info.Main = filepath.Dir(dir)
			case linked && hidden:
				info.Main = filepath.Dir(info.Repo)
			case linked:
				info.Main = info.Repo
			}
			return info
		}
		if IsFilesystemRoot(dir) {
			break
		}
	}
	return Info{}
}

func IsFilesystemRoot(dir string) bool { return filepath.Dir(dir) == dir }

// gitCommonDir reports the Git common directory dir is the root of.
func gitCommonDir(dir string) (common string, linked, ok bool) {
	marker := filepath.Join(dir, ".git")
	if fi, err := os.Stat(marker); err == nil {
		if fi.IsDir() {
			return marker, false, true
		}
		target, found := strings.CutPrefix(readGitFile(marker), "gitdir:")
		if !found {
			return "", false, false
		}
		gitDir := joinPath(dir, strings.TrimSpace(target))
		if shared := readGitFile(filepath.Join(gitDir, "commondir")); shared != "" {
			return joinPath(gitDir, shared), true, true
		}
		return gitDir, false, true // a submodule or separate git directory
	}
	if isBareRepository(dir) {
		return dir, false, true
	}
	return "", false, false
}

func isBareRepository(dir string) bool {
	for name, wantDir := range map[string]bool{"HEAD": false, "objects": true, "refs": true} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || fi.IsDir() != wantDir {
			return false
		}
	}
	return true
}

// readGitFile returns the trimmed text of a small regular file, or "".
func readGitFile(path string) string {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return "" // never block opening a pipe
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func joinPath(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}
