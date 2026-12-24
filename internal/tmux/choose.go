package tmux

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Destination is the session a conversation will be opened in. An empty
// SessionID means that it will be created.
type Destination struct{ SessionID, Name string }

// Choose picks the session for a project: the one with the name, or the
// next free number after it while that belongs to another project. same
// reports whether a session's folder is in the project.
func Choose(sessions []Session, name string, same func(path string) bool) Destination {
	candidate := name
	for n := 2; ; n++ {
		i := slices.IndexFunc(sessions, func(s Session) bool { return s.Name == candidate })
		if i < 0 {
			return Destination{Name: candidate}
		}
		if same(sessions[i].Path) {
			return Destination{SessionID: sessions[i].ID, Name: candidate}
		}
		candidate = name + "-" + strconv.Itoa(n)
	}
}

// SessionName is the name of a project's session, as tmux will keep it:
// it replaces "." and ":" itself. A "#" would start a format, a ";" end
// the command, and tmux writes what cannot be printed in another way.
func SessionName(dir string) string {
	name := filepath.Base(dir)
	if name == "/" || name == "." {
		return "root"
	}
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`.:#;\`, r) || r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return '_'
		}
		return r
	}, name)
}
