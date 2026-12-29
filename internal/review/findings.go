package review

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Finding is one point of a review, as its agent wrote it.
type Finding struct {
	Title   string     `json:"title"`
	Mark    string     `json:"mark,omitempty"`
	Text    []string   `json:"text,omitempty"`    // without the sources and the mark
	Sources []identity `json:"sources,omitempty"` // sessions; empty where unknown
	date    time.Time
}

// findings is what an agent wrote in findings.md.
type findings struct {
	lines    []string
	finished bool
	read     []string // conversation files
	list     []Finding
	sources  []source
	mentions []source // sessions named in the text of a finding
}

// source is where a finding says that it comes from.
type source struct {
	line    int // in the file, from 0
	finding int
	session int // 0 if it cannot be read
	message int
	quote   string
}

var (
	heading  = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.+?)[\s#]*$`)
	field    = regexp.MustCompile("(?i)^[\\s>*_`\"'\ufeff-]*(status|mark|sources?)[\\s*_]*:[\\s*_]*(.*?)[\\s*_]*$")
	readFile = regexp.MustCompile("(?i)^\\s*(?:[-*+]\\s+)?(?:\\[x\\]\\s+)?[`\"]?(?:\\./)?(sessions/[0-9]+-[0-9]+\\.md)[`\"]?\\s*(?:\\((?:all|complete|done|read)\\))?[.,;]?\\s*$")
	place    = regexp.MustCompile(`(?i)^(?:session\s+)?([0-9]{1,9})\s*,?\s*\[([0-9]{1,9})\]\s*[:–—-]?\s*`)
	number   = regexp.MustCompile(`\b[0-9]{1,9}\b`)
	joint    = regexp.MustCompile(`(?i)^[\s,;.&]*(?:and\s+)?`)
	label    = regexp.MustCompile(`(?i)^[\s>*_-]*(kind|checked|could become)[\s*_]*:`)
	listMark = regexp.MustCompile(`^(?:[0-9]+[.)]|[-*+])\s+`)
	numbers  = regexp.MustCompile(`^[0-9]+[.)]\s`)
)

// parseFindings reads what it can. The format is for a person too, and
// a model writes it, so nothing here is an error.
func parseFindings(text string) findings {
	text = strings.ReplaceAll(strings.ToValidUTF8(text, "�"), "\r\n", "\n")
	f := findings{lines: strings.Split(text, "\n")}
	section, status := "", false
	level, findingLevel := 0, 0  // of the headings: the section's, its findings'
	places, bare := false, false // the lines before this one say where a finding comes from, or only the word
	for i, line := range f.lines {
		if m := heading.FindStringSubmatch(line); m != nil {
			title, depth := strings.Trim(m[2], "*_ "), len(m[1])
			switch name := strings.ToLower(strings.TrimSuffix(title, ":")); {
			case name == "read" || name == "candidates" || name == "findings" || name == "dropped" || name == "earlier findings":
				section, level, findingLevel = name, depth, 7
			case section == "findings" && depth > findingLevel:
				f.addText(title)
			case section == "findings" && (depth > level || depth == level && numbers.MatchString(title)):
				findingLevel = depth
				title = listMark.ReplaceAllString(title, "")
				f.list = append(f.list, Finding{Title: title})
				f.mention(title)
			default:
				section = "" // what follows was perhaps not read
			}
			places = false
			continue
		}
		name, value := "", ""
		if m := field.FindStringSubmatch(line); m != nil {
			name, value = strings.ToLower(m[1]), m[2]
		}
		if name == "status" && !status {
			status = true // the first one counts, not a quoted one
			f.finished = strings.HasPrefix(strings.ToLower(strings.TrimLeft(value, "`\"'")), "finished")
			continue
		}
		if section == "read" {
			// Only a file with nothing more to say about it: a file that
			// was read in part must be read again.
			if m := readFile.FindStringSubmatch(line); m != nil {
				f.read = append(f.read, m[1])
			}
			continue
		}
		if section != "findings" || len(f.list) == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		// The places can be a list below the word. An item of it that
		// cannot be read is a place too: where the finding comes from is
		// then unknown.
		text := strings.TrimSpace(line)
		item := listMark.ReplaceAllString(text, "")
		if places && name == "" && !label.MatchString(line) && (item != text || place.MatchString(item)) {
			if bare {
				f.sources, bare = f.sources[:len(f.sources)-1], false
			}
			f.addSources(i, item)
			continue
		}
		places = false
		switch name {
		case "mark":
			f.list[len(f.list)-1].Mark = strings.ToLower(strings.Trim(value, "`\"'. "))
		case "source", "sources":
			f.addSources(i, value)
			places, bare = true, value == ""
		default:
			f.addText(text)
		}
	}
	return f
}

func (f *findings) addSources(line int, value string) {
	for _, s := range parseSources(value) {
		s.line, s.finding = line, len(f.list)-1
		f.sources = append(f.sources, s)
	}
}

func (f *findings) addText(text string) {
	last := &f.list[len(f.list)-1]
	last.Text = append(last.Text, text)
	f.mention(text)
}

// mention notes the sessions that the text of the last finding can name.
// It is in any language, so every number counts.
func (f *findings) mention(text string) {
	for _, m := range number.FindAllString(text, -1) {
		session, _ := strconv.Atoi(m)
		f.mentions = append(f.mentions, source{finding: len(f.list) - 1, session: session})
	}
}

// parseSources reads places with their quotes. What it cannot read
// becomes a source without a session.
func parseSources(value string) []source {
	rest := strings.TrimSpace(plainQuotes.Replace(value))
	var list []source
	for rest != "" || list == nil {
		m := place.FindStringSubmatch(rest)
		if m == nil {
			if list == nil || strings.Contains(rest, "[") {
				list = append(list, source{})
			}
			break
		}
		var s source
		s.session, _ = strconv.Atoi(m[1])
		s.message, _ = strconv.Atoi(m[2])
		rest = rest[len(m[0]):]
		if rest != "" && strings.ContainsRune("\"'`", rune(rest[0])) {
			s.quote, rest = cutQuote(rest[1:], rest[0])
		}
		list = append(list, s)
		rest = rest[len(joint.FindString(rest)):]
	}
	return list
}

// cutQuote ends a quote at the first mark that has nothing or another
// place after it, as a quote can have such marks in it.
func cutQuote(text string, mark byte) (quote, rest string) {
	last := len(text)
	for i := range len(text) {
		if text[i] != mark {
			continue
		}
		last = i
		after := text[i+1:]
		after = after[len(joint.FindString(after)):]
		if after == "" || place.MatchString(after) {
			break
		}
	}
	return text[:last], text[min(len(text), last+1):]
}

var (
	plainQuotes = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "«", `"`, "»", `"`, "‘", "'", "’", "'")
	leftOut     = regexp.MustCompile(`\[?(?:…|\.\.\.)\]?`)
)

// quotes reports whether a text has the words of a quote in order. Only
// white space, the form of quotation marks and parts left out with an
// ellipsis may differ.
func quotes(text, quote string) bool {
	text, found := plain(text), false
	for _, part := range leftOut.Split(quote, -1) {
		if part = plain(part); part == "" {
			continue
		}
		_, after, ok := strings.Cut(text, part)
		if !ok {
			return false
		}
		text, found = after, true
	}
	return found
}

func plain(text string) string {
	return strings.Join(strings.Fields(plainQuotes.Replace(text)), " ")
}

func (f Finding) useful() bool { return strings.HasPrefix(f.Mark, "useful") }

// in reports whether all sessions of a finding are known. It must not
// bring back one that was excluded since.
func (f Finding) in(known func(identity) bool) bool {
	return len(f.Sources) > 0 && !slices.ContainsFunc(f.Sources, func(id identity) bool { return !known(id) })
}

// earlier returns the findings of finished reviews, the newest first,
// if all their sessions are still in the project.
func earlier(records map[string]record, known func(identity) bool) []Finding {
	var list []Finding
	for _, r := range records {
		if r.Finished == nil {
			continue
		}
		for _, finding := range r.Findings {
			if finding.in(known) {
				finding.date = *r.Finished
				list = append(list, finding)
			}
		}
	}
	slices.SortStableFunc(list, func(a, b Finding) int {
		if n := b.date.Compare(a.date); n != 0 {
			return n
		}
		return strings.Compare(a.Title, b.Title)
	})
	return list
}
