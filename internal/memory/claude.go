package memory

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/juanrubio/trailmark/internal/model"
)

type claudeStore struct {
	memDir     string // canonical memory directory
	projectDir string // canonical parent (project) directory
	// loose marks a root read because it holds notes directly; the
	// Claude project folders in it are not part of it.
	loose bool
	// home marks a loose root that is a whole Claude home: its walk
	// enters neither projects nor a project folder at any depth.
	home bool
}

// claudeStores classifies a Claude root: a direct memory directory,
// a projects directory enumerating */memory, or a directory holding
// Markdown notes directly. A whole Claude home also has the stores
// of its projects directory. linked holds the symlinks that keep a
// store from being read: a project's memory directory, or the whole
// project directory.
func claudeStores(root string) (stores, linked []claudeStore, err error) {
	if filepath.Base(root) == "memory" {
		return []claudeStore{{memDir: root, projectDir: filepath.Dir(root)}}, nil, nil
	}
	stores, linked, hasMarkdown, err := projectStores(root)
	if err != nil {
		return nil, nil, err
	}
	home := isClaudeHome(root)
	if len(stores) == 0 && hasMarkdown {
		stores = []claudeStore{{memDir: root, projectDir: filepath.Dir(root), loose: true, home: home}}
	}
	if home {
		// The projects directory's own loose notes belong to it as a
		// root, not to the home.
		inside, links, _, err := projectStores(filepath.Join(root, "projects"))
		if err != nil {
			return nil, nil, err
		}
		stores, linked = append(stores, inside...), append(linked, links...)
	}
	sort.Slice(stores, func(i, j int) bool { return stores[i].memDir < stores[j].memDir })
	return stores, linked, nil
}

// isClaudeHome reports whether root directly contains a projects
// directory holding Claude project folders.
func isClaudeHome(root string) bool {
	projects := filepath.Join(root, "projects")
	if info, err := os.Lstat(projects); err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(projects)
	return err == nil && slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return isClaudeProjectFolder(filepath.Join(projects, e.Name()))
	})
}

// projectStores lists the */memory stores of dir and the symlinks
// that keep one from being read, and reports whether dir holds
// Markdown files of its own.
func projectStores(root string) (stores, linked []claudeStore, hasMarkdown bool, err error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, false, err
	}
	for _, e := range entries {
		if strings.EqualFold(filepath.Ext(e.Name()), ".md") && !e.IsDir() {
			hasMarkdown = true
		}
		if e.Type()&os.ModeSymlink != 0 && !strings.HasPrefix(e.Name(), ".") {
			// A linked project folder; whether it holds notes is not
			// looked into.
			link := filepath.Join(root, e.Name())
			if target, err := os.Stat(link); err != nil || target.IsDir() {
				linked = append(linked, claudeStore{projectDir: link})
			}
		}
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		mem := filepath.Join(root, e.Name(), "memory")
		info, err := os.Lstat(mem)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			// Only a link to a folder, or to nothing, hides notes.
			if target, err := os.Stat(mem); err != nil || target.IsDir() {
				linked = append(linked, claudeStore{memDir: mem, projectDir: canonical(filepath.Join(root, e.Name()))})
			}
		}
		if err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			stores = append(stores, claudeStore{memDir: canonical(mem), projectDir: canonical(filepath.Join(root, e.Name()))})
		}
	}
	return stores, linked, hasMarkdown, nil
}

// covers reports whether the walk of the store reaches path, a
// location inside memDir.
func (s claudeStore) covers(path string) bool {
	if !s.loose {
		return true
	}
	rel, err := filepath.Rel(s.memDir, path)
	if err != nil {
		return true
	}
	segments := strings.Split(rel, string(filepath.Separator))
	if !s.home {
		return !isClaudeProjectFolder(filepath.Join(s.memDir, segments[0]))
	}
	if segments[0] == "projects" {
		return false
	}
	dir := s.memDir
	for _, segment := range segments {
		dir = filepath.Join(dir, segment)
		if isClaudeProjectFolder(dir) {
			return false
		}
	}
	return true
}

// prunes reports whether the walk of a loose store leaves out the
// directory dir. Its parents have already been walked.
func (s claudeStore) prunes(dir string) bool {
	if s.home {
		return dir == filepath.Join(s.memDir, "projects") || isClaudeProjectFolder(dir)
	}
	return filepath.Dir(dir) == s.memDir && isClaudeProjectFolder(dir)
}

// isClaudeProjectFolder reports whether dir is a folder named like
// an encoded absolute path or holding session logs. It only lists
// names; no log is opened.
func isClaudeProjectFolder(dir string) bool {
	// The name decides first, so that a folder that cannot be listed
	// is still left alone.
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	if strings.HasPrefix(filepath.Base(dir), "-") {
		return true
	}
	entries, err := os.ReadDir(dir)
	return err == nil && slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".jsonl")
	})
}

// files collects the Markdown of the store, as collectMarkdown does.
func (s claudeStore) files() (files, outside, links []string, err error) {
	if !s.loose {
		return collectMarkdown(s.memDir, s.memDir, nil, nil)
	}
	return collectMarkdown(s.memDir, s.memDir, func(path string) bool {
		// A file link must not lead back into a project folder.
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
			return true
		}
		target, err := filepath.EvalSymlinks(path)
		return err != nil || s.covers(target)
	}, s.prunes)
}

func (s claudeStore) project(ctx context.Context, opts Options) (cwd, evidence string) {
	for _, dir := range []string{s.projectDir, s.memDir} {
		if cwd, ok := opts.ClaudeProjectByDir[canonical(dir)]; ok && cwd != "" {
			return cwd, "session-association"
		}
		if cwd, ok := opts.ClaudeProjectByDir[dir]; ok && cwd != "" {
			return cwd, "session-association"
		}
	}
	// The session index cannot be the only association source: an
	// excluded project's rows are deleted from it, which would
	// resurrect its memories as Unknown. Fall back to the cwd
	// recorded in this project directory's own session logs.
	if cwd := peekClaudeProjectCWD(ctx, s.projectDir); cwd != "" {
		return cwd, "session-association"
	}
	// A memory-only project directory (its session logs rotated
	// away) still records the cwd in its own encoded name.
	if cwd := decodeClaudeProjectDir(ctx, filepath.Base(s.projectDir)); cwd != "" {
		return cwd, "directory-name"
	}
	return "", "unknown"
}

// decodeClaudeProjectDir recovers the cwd encoded in a Claude
// project directory name, where every non-alphanumeric byte of
// the cwd became a dash. The encoding is lossy — a dash may have
// been a path separator or part of a name — so a reading is
// accepted only when exactly one existing directory on disk
// encodes to the name; ambiguous or unverifiable names stay
// Unknown rather than guess a project.
func decodeClaudeProjectDir(ctx context.Context, name string) string {
	if name == "" || name[0] != '-' {
		return ""
	}
	found := ""
	count := 0
	var walk func(dir, rest string, depth int)
	walk = func(dir, rest string, depth int) {
		if count > 1 || depth > 32 || ctx.Err() != nil {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			step := "-" + encodeClaudeSegment(e.Name())
			if !strings.HasPrefix(rest, step) {
				continue
			}
			next := filepath.Join(dir, e.Name())
			if len(step) == len(rest) {
				count++
				found = next
				continue
			}
			walk(next, rest[len(step):], depth+1)
			if count > 1 {
				return
			}
		}
	}
	walk(string(filepath.Separator), name, 0)
	if count == 1 {
		return found
	}
	return ""
}

func encodeClaudeSegment(name string) string {
	b := []byte(name)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b[i] = '-'
		}
	}
	return string(b)
}

// peekClaudeProjectCWD reads the recorded working directory from
// session logs in a Claude project directory. It is a bounded
// metadata peek — at most 3 regular .jsonl files, each at most
// 256 KiB and 100 lines, honoring cancellation — never a
// transcript scan.
func peekClaudeProjectCWD(ctx context.Context, projectDir string) string {
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return ""
	}
	var logs []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".jsonl") {
			logs = append(logs, filepath.Join(projectDir, e.Name()))
		}
	}
	sort.Strings(logs)
	if len(logs) > 3 {
		logs = logs[:3]
	}
	for _, path := range logs {
		if ctx.Err() != nil {
			return ""
		}
		if cwd := peekSessionLogCWD(path); cwd != "" {
			return cwd
		}
	}
	return ""
}

func peekSessionLogCWD(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 256*1024))
	sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
	for lines := 0; lines < 100 && sc.Scan(); lines++ {
		var rec struct {
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(sc.Bytes(), &rec) == nil && rec.CWD != "" {
			return rec.CWD
		}
	}
	return ""
}

// loadClaude returns a coverage note naming the first traversal
// failure, if any, alongside the documents that could be read, and
// describes the symlinked folders it left alone.
func loadClaude(ctx context.Context, cat *Catalog, root string, opts Options) (string, []string, error) {
	stores, linked, storesErr := claudeStores(root)
	var skipped []string
	// Projects known to be excluded are not named, neither as the
	// place of a link nor as its target.
	var hidden []string
	hiding := opts
	hiding.Excluded = func(path string) bool {
		return opts.excluded(path) || slices.ContainsFunc(hidden, func(dir string) bool { return withinRoot(dir, path) })
	}
	seenLink := map[string]bool{}
	skip := func(path, inside, advice string) {
		if seenLink[path] {
			return
		}
		seenLink[path] = true
		if msg := describeLink(path, inside, advice, hiding); msg != "" {
			skipped = append(skipped, msg)
		}
	}
	for _, store := range stores {
		if cwd, _ := store.project(ctx, opts); cwd != "" && opts.excluded(cwd) {
			hidden = append(hidden, store.projectDir)
		}
	}
	for _, store := range linked {
		link, advice := store.memDir, claudeLinkAdvice
		var cwd string
		if link == "" { // the project folder: identify it from outside
			link, advice = store.projectDir, claudeProjectLinkAdvice
			cwd = opts.ClaudeProjectByDir[link]
			if cwd == "" {
				cwd = decodeClaudeProjectDir(ctx, filepath.Base(link))
			}
		} else {
			cwd, _ = store.project(ctx, opts)
		}
		if cwd != "" && opts.excluded(cwd) {
			seenLink[link] = true // the root's own walk may meet it again
			continue
		}
		skip(link, "", advice)
	}
	note := ""
	if storesErr != nil {
		note = storesErr.Error()
	}
	for _, store := range stores {
		if err := ctx.Err(); err != nil {
			return note, skipped, err
		}
		cwd, evidence := store.project(ctx, opts)
		// Whole-store exclusion by path or confidently known project.
		if opts.excluded(store.memDir) || (cwd != "" && opts.excluded(cwd)) {
			continue
		}
		// The symlink boundary is the individual memory store, not
		// the shared projects root: a link from one project's store
		// into another's would otherwise import that project's
		// content under this store's project association and
		// bypass its project exclusion.
		files, outside, links, err := store.files()
		if err != nil && note == "" {
			note = err.Error()
		}
		for _, p := range links {
			// A link into a project folder left out of the walk is
			// not named: its target is not part of this source.
			if target, err := filepath.EvalSymlinks(p); err == nil && withinRoot(store.memDir, target) && !store.covers(target) {
				continue
			}
			skip(p, store.memDir, claudeLinkAdvice)
		}
		for _, p := range outside {
			abs, _ := filepath.Abs(p)
			cat.Documents = append(cat.Documents, Document{
				ID: abs, Path: abs, Root: root, Provider: model.ProviderClaudeCode,
				Category: claudeCategory(p), Title: baseNoExt(p), ModTime: fileModTime(p),
				Status: "outside-root", StatusDetail: "symlink target escapes the approved root",
				ProjectCWD: cwd, ProjectEvidence: evidence,
			})
		}
		for _, p := range files {
			if err := ctx.Err(); err != nil {
				return note, skipped, err
			}
			if opts.excluded(p) {
				continue
			}
			doc, entries := parseClaudeDoc(p, root, cwd, evidence, opts)
			cat.Documents = append(cat.Documents, doc)
			cat.Entries = append(cat.Entries, entries...)
		}
	}
	return note, skipped, nil
}

func claudeCategory(path string) Category {
	if filepath.Base(path) == "MEMORY.md" {
		return CategoryIndex
	}
	return CategoryNote
}

func parseClaudeDoc(path, root, cwd, evidence string, opts Options) (Document, []Entry) {
	canon := canonical(path)
	category := claudeCategory(canon)
	mod := fileModTime(path)
	doc := Document{
		ID: canon, Path: canon, Root: root, Provider: model.ProviderClaudeCode,
		Category: category, ModTime: mod, Status: "ok",
		ProjectCWD: cwd, ProjectEvidence: evidence,
	}
	text, status, detail := readFile(path, opts.maxBytes())
	doc.Status, doc.StatusDetail = status, detail
	if status == "unreadable" {
		doc.Title = baseNoExt(path)
		return doc, nil
	}
	lines := splitLines(text)
	meta, body, bodyStart, _ := parseFrontmatter(lines)
	title := metaGet(meta, "name")
	if title == "" {
		title = firstH1(body)
	}
	if title == "" {
		title = baseNoExt(path)
	}
	doc.Title = title
	origin := metaGet(meta, "originSessionId", "originSessionID", "origin_session_id",
		"metadata.originSessionId", "metadata.originSessionID")
	refs := linkReferences(text)
	if origin != "" {
		refs = append(refs, sessionReference(origin))
	}
	ids := newIDMaker(canon)
	entry := Entry{
		ID: ids.next(nil), DocumentID: canon, Path: canon,
		Provider: model.ProviderClaudeCode, Category: category,
		Title: title, Description: metaGet(meta, "description"),
		Type:            metaGet(meta, "type", "metadata.type"),
		StartLine:       1,
		EndLine:         max(1, len(lines)),
		TextLine:        bodyStart,
		Text:            joinLines(body),
		RawText:         text,
		Meta:            meta,
		OriginSessionID: origin,
		ModTime:         mod,
		ProjectCWD:      cwd, ProjectEvidence: evidence,
		References: refs,
	}
	return doc, []Entry{entry}
}
