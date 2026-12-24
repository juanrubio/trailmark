package index_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/index"
)

func assertPrivate(t *testing.T, path string) {
	t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(path + suffix)
		if err != nil {
			t.Error(err)
		} else if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s has mode %o", filepath.Base(path+suffix), mode)
		}
	}
}

func openIndex(t *testing.T, path string) *index.Index {
	t.Helper()
	ix, err := index.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ix.Close() })
	return ix
}

// sharedDir is a data folder that others can enter.
func sharedDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestIndexFilesAreCreatedPrivate(t *testing.T) {
	path := filepath.Join(sharedDir(t), "index.db")
	openIndex(t, path)
	assertPrivate(t, path)
}

func TestOpenRestrictsFilesLeftReadable(t *testing.T) {
	path := filepath.Join(sharedDir(t), "index.db")
	// Another process holds the index open, so all three files exist.
	openIndex(t, path)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Chmod(path+suffix, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	openIndex(t, path)
	assertPrivate(t, path)
}

func TestIndexBehindADanglingSymlinkIsCreatedPrivate(t *testing.T) {
	dir := sharedDir(t)
	target := filepath.Join(sharedDir(t), "real.db")
	link := filepath.Join(dir, "index.db")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	openIndex(t, link)
	assertPrivate(t, target)
}

func TestOpenAcceptsARelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	ix := openIndex(t, filepath.Join("data", "index.db"))
	want, err := filepath.EvalSymlinks(filepath.Join(dir, "data", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := filepath.EvalSymlinks(ix.Path()); err != nil || !filepath.IsAbs(ix.Path()) || got != want {
		t.Errorf("path %q, want %q", ix.Path(), want)
	}
}
