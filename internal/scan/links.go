package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// linkedPathsKey stores, per root, the links that lead out of it and
// where they led. Rows indexed through a link lie at its target, so
// without this they could not be traced back to their root.
const linkedPathsKey = "linked_paths"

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

// keepHiddenLinks carries over the previous links that this scan could
// not look for, because the folder holding them was unreadable. Their
// targets are unknown too, which may hide further links.
func (sc *Scanner) keepHiddenLinks(current, previous linkMap) {
	for again := true; again; {
		again = false
		for root, found := range current {
			for link, target := range previous[root] {
				if _, ok := found[link]; !ok && underAny(link, sc.unreadable) {
					found[link] = target
					sc.unreadable = append(sc.unreadable, target)
					again = true
				}
			}
		}
	}
}

func (l linkMap) targets() []string {
	var out []string
	for _, links := range l {
		out = slices.AppendSeq(out, maps.Values(links))
	}
	return out
}
