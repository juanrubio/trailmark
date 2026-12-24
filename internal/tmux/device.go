package tmux

import (
	"errors"
	"io/fs"
	"syscall"
)

func deviceOf(info fs.FileInfo) (uint64, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || info.Mode()&fs.ModeCharDevice == 0 {
		return 0, errors.New("not a terminal")
	}
	return uint64(stat.Rdev), nil
}
