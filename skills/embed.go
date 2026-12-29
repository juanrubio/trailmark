// Package skills holds the instructions that Trailmark gives to a
// person's own agent.
package skills

import (
	"embed"
	"io/fs"
)

//go:embed trailmark-review
var files embed.FS

// Review returns the files of the skill that reviews past sessions.
func Review() fs.FS {
	review, err := fs.Sub(files, "trailmark-review")
	if err != nil {
		panic(err) // the folder is part of the program
	}
	return review
}
