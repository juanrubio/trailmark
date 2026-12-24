package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// linkedPathsKey stores, per root, the links that lead out of it and
// where they led. Rows indexed through a link lie at its target, so
// without this they could not be traced back to their root. The
// configured paths of linked roots are stored the same way, under
// rootLinks.
const linkedPathsKey = "linked_paths"

const rootLinks = ""

// rootsRecordedKey is set once a scan has stored where every linked
// root leads. Earlier versions did not record that.
const rootsRecordedKey = "linked_roots_recorded"

type linkMap map[string]map[string]string // root -> link path -> target

func (sc *Scanner) storedLinks(ctx context.Context) (linkMap, error) {
	raw, ok, err := sc.Index.GetMeta(ctx, linkedPathsKey)
	if err != nil || !ok || raw == "" {
		return nil, err
	}
	var links linkMap
	if err := json.Unmarshal([]byte(raw), &links); err != nil {
		return nil, fmt.Errorf("decode linked paths: %w", err)
	}
	return links, nil
}

func (sc *Scanner) storeLinks(ctx context.Context, links linkMap) error {
	data, err := json.Marshal(links)
	if err != nil {
		return fmt.Errorf("encode linked paths: %w", err)
	}
	return sc.Index.SetMeta(ctx, linkedPathsKey, string(data))
}

func (sc *Scanner) rootsRecorded(ctx context.Context) (bool, error) {
	value, ok, err := sc.Index.GetMeta(ctx, rootsRecordedKey)
	return ok && value != "", err
}

// lastTarget returns where a link or root path leads. resolved is as far
// as it can be followed now; when that is not the whole way (broken),
// the target recorded last time is out of reach rather than removed.
func (sc *Scanner) lastTarget(recorded map[string]string, path, resolved string, broken bool) string {
	previous, ok := recorded[path]
	if !broken || !ok {
		return resolved
	}
	sc.unreadable = append(sc.unreadable, previous)
	return previous
}

// hasBrokenLink reports whether path, or a folder above it, is a link
// that cannot be followed.
func hasBrokenLink(path string) bool {
	for p := filepath.Clean(path); p != filepath.Dir(p); p = filepath.Dir(p) {
		if info, err := os.Lstat(p); err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			return true
		}
	}
	return false
}

// keepHiddenLinks carries over the previous links that this scan could
// not look for, because the folder holding them was unreadable. Their
// targets are unknown too, which may hide further links. A root that
// cannot be followed resolves elsewhere than before, so its earlier
// links are found by their location.
func (sc *Scanner) keepHiddenLinks(current, previous linkMap) {
	for again := true; again; {
		again = false
		for root, links := range previous {
			if root == rootLinks || current[root] == nil && !underAny(root, sc.unreadable) {
				continue
			}
			for link, target := range links {
				if _, ok := current[root][link]; !ok && underAny(link, sc.unreadable) {
					if current[root] == nil {
						current[root] = map[string]string{}
					}
					current[root][link] = target
					sc.unreadable = append(sc.unreadable, target)
					again = true
				}
			}
		}
	}
}

func (l linkMap) clone() linkMap {
	out := linkMap{}
	out.add(l)
	return out
}

// add copies the entries of other over those of l.
func (l linkMap) add(other linkMap) {
	for root, links := range other {
		if l[root] == nil {
			l[root] = map[string]string{}
		}
		maps.Copy(l[root], links)
	}
}

func (l linkMap) targets() []string {
	var out []string
	for _, links := range l {
		out = slices.AppendSeq(out, maps.Values(links))
	}
	return out
}
