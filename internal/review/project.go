package review

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/project"
)

// Project is what one review looks at: a Git repository with all its
// folders and worktrees or, outside Git, exactly one folder.
type Project struct {
	Key  string // a hash, so that no name from a log is in a path
	Name string
	Dir  string // the top folder of the checkout, where the agent starts
	repo string // the common Git folder, "" outside Git
	main string // the main checkout
	home string
}

// ProjectAt returns the project of a recorded folder, or why it cannot
// be reviewed.
func ProjectAt(cwd, home string) (Project, error) {
	switch {
	case cwd == "":
		return Project{}, errors.New("No working directory was recorded for this session.")
	case continuation.HasUnsafeRunes(cwd):
		return Project{}, errors.New("The recorded working directory contains control or text-direction characters.")
	case !filepath.IsAbs(cwd) || slices.ContainsFunc(strings.Split(cwd, "/"), func(part string) bool { return part == "." || part == ".." }):
		return Project{}, errors.New("The recorded directory is not a plain absolute path, so Trailmark cannot be sure where the agent would start.")
	}
	info := project.Resolve(cwd, home)
	if info.Missing {
		return Project{}, errors.New("The recorded directory no longer exists: " + cwd)
	}
	p := Project{Dir: filepath.Clean(cwd), home: home}
	id := "dir:" + config.Canonical(cwd)
	if info.Repo != "" {
		p.Dir, p.repo, p.main = info.Top, info.Repo, info.Main
		id = "repo:" + info.Repo
	}
	p.Name = strings.TrimSuffix(filepath.Base(p.root()), ".git")
	sum := sha256.Sum256([]byte(id))
	p.Key = hex.EncodeToString(sum[:16])
	return p, nil
}

func (p Project) root() string {
	if p.main != "" {
		return p.main
	}
	return p.Dir
}

// holds reports whether a session recorded in a folder belongs to the
// project. A folder inside one outside Git can be another project, so
// only the same one counts. A folder that is gone counts for nothing, as
// it can have been a repository of its own. gone says that it was in
// this one.
func (p Project) holds(cwd string) (in, gone bool) {
	info := project.Resolve(cwd, p.home)
	switch {
	case p.repo == "":
		return !info.Missing && info.Repo == "" && config.Canonical(cwd) == config.Canonical(p.Dir), false
	case info.Missing:
		return false, project.Resolve(existing(cwd), p.home).Repo == p.repo
	}
	return info.Repo == p.repo, false
}

// Inside reports whether the reviews would lie in the project, where a
// commit could take them. The home folder and the root of the file
// system contain nothing unless they are repositories themselves.
func (s Store) Inside(p Project) bool {
	dir := config.Canonical(existing(s.Dir))
	if p.repo != "" && project.Resolve(dir, p.home).Repo == p.repo {
		return true // in this checkout or another worktree
	}
	return slices.ContainsFunc([]string{p.Dir, p.main}, func(root string) bool {
		if root == "" {
			return false
		}
		root = config.Canonical(root)
		if p.repo == "" && (root == config.Canonical(p.home) || project.IsFilesystemRoot(root)) {
			return false
		}
		return dir == root || strings.HasPrefix(dir, strings.TrimSuffix(root, "/")+"/")
	})
}

// existing is the last folder of a path that exists.
func existing(path string) string {
	for project.Resolve(path, "").Missing && !project.IsFilesystemRoot(path) {
		path = filepath.Dir(path)
	}
	return path
}
