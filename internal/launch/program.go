package launch

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// FindProgram finds a program on a PATH. Relative and empty entries are
// skipped: they would point into whatever folder is current, which for
// an agent is the project's.
func FindProgram(name, path string) (string, error) {
	for _, dir := range strings.Split(CleanPath(path), ":") {
		if dir == "" {
			continue
		}
		// With a slash in the name, LookPath only checks that file.
		if found, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return found, nil
		}
	}
	return "", errors.New(name + " was not found on your PATH.")
}

// CleanPath drops the empty and relative entries of a PATH.
func CleanPath(path string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(path, ":"), func(dir string) bool { return !filepath.IsAbs(dir) }), ":")
}
