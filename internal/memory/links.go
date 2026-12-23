package memory

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Directory symlinks are never followed, and nothing inside their
// targets is read. Source status reports each one skipped, so that a
// linked folder does not look empty or complete.

// describeLink explains a skipped directory symlink, or returns ""
// when an exclusion covers it, so that an excluded target is never
// named. advice is what would make the target readable, if anything.
func describeLink(path, inside, advice string, opts Options) string {
	if opts.excluded(path) {
		return ""
	}
	if raw, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(raw) {
			raw = filepath.Join(filepath.Dir(path), raw)
		}
		if opts.excluded(filepath.Clean(raw)) {
			return ""
		}
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		_, statErr := os.Stat(path)
		switch {
		case errors.Is(statErr, syscall.ELOOP):
			return path + ": symlink loop, it never reaches a folder."
		case errors.Is(statErr, fs.ErrNotExist):
			return path + ": broken symlink, its target does not exist."
		default:
			return path + ": symlink could not be resolved."
		}
	}
	if opts.excluded(target) {
		return ""
	}
	msg := path + ": symlinked folder not followed; its target " + target
	if inside != "" && withinRoot(inside, target) {
		return msg + " is already part of this source."
	}
	return msg + " was not read." + advice
}

const (
	claudeLinkAdvice        = " If it holds Markdown notes directly, add it as a claude-code memory root in Settings. Notes read that way are not tied to a project, so project exclusions do not cover them."
	claudeProjectLinkAdvice = " If it has a memory subfolder, add that as a claude-code memory root in Settings. Notes read that way are not tied to a project, so project exclusions do not cover them."
	codexRootAdvice         = " To read it, add it as a codex memory root in Settings."
	codexNotesAdvice        = " If it holds Markdown notes directly, add it as a codex memory root in Settings."
	rolloutLinkNote         = " Rollout summaries are read only from a real folder inside the memories directory: added as a memory root they would lose their recorded project, which project exclusions rely on."
)

// describeCodexLink reports only links in places the Codex layout
// reads; a linked skills folder, say, would be skipped either way.
func describeCodexLink(memDir, path string, opts Options) string {
	rel, err := filepath.Rel(memDir, path)
	if err != nil {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case len(parts) == 1 && parts[0] == "memories":
		// memDir is a Codex home whose memories folder is linked.
		return describeLink(path, "", codexRootAdvice, opts)
	case parts[0] == "rollout_summaries":
		return describeLink(path, "", rolloutLinkNote, opts)
	case parts[0] == "extensions" && len(parts) >= 3 && parts[2] == "notes":
		return describeLink(path, "", codexNotesAdvice, opts)
	case parts[0] == "extensions" && len(parts) < 3:
		return describeLink(path, "", "", opts)
	}
	return ""
}
