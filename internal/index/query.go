package index

import (
	"cmp"
	"database/sql/driver"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"modernc.org/sqlite"

	"github.com/juanrubio/trailmark/internal/termtext"
)

// searchQuery is a user query, split by how its terms are searched. A
// message matches when it holds every term.
type searchQuery struct {
	match    string   // FTS5 MATCH expression, "" without indexed terms
	literals []string // looked for in the text itself, A-Z in lower case
}

func (q searchQuery) empty() bool { return q.match == "" && len(q.literals) == 0 }

// parseQuery splits a user query into terms: words, and double-quoted
// phrases. For the search table they become ANDed literal terms. One
// whose last token has two or more characters also matches longer
// words that start with it; one that splits into several tokens, such
// as a path, stays a phrase whose last token does so. Every term is
// quoted so user input cannot alter FTS syntax, and control characters
// are dropped, as SQLite stops reading at NUL. Terms the search table
// cannot find are kept apart, each once.
func parseQuery(query string) searchQuery {
	var q searchQuery
	var indexed []string
	var cur strings.Builder
	inQuote := false
	flush := func() {
		term := cur.String()
		cur.Reset()
		switch {
		case strings.TrimSpace(term) == "":
		case !hasWords(term):
			if term = lowerASCII(term); !slices.Contains(q.literals, term) {
				q.literals = append(q.literals, term)
			}
		case !inQuote && opensPrefix(term):
			indexed = append(indexed, quoteTerm(term)+"*")
		default:
			indexed = append(indexed, quoteTerm(term))
		}
	}
	for _, r := range query {
		switch {
		case r == '"':
			flush()
			inQuote = !inQuote
		case !inQuote && unicode.IsSpace(r):
			flush()
		case !unicode.IsControl(r):
			cur.WriteRune(r)
		}
	}
	flush()
	q.match = strings.Join(indexed, " ")
	return q
}

func quoteTerm(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}

// unspaced are the scripts written without spaces between words.
var unspaced = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana,
	unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

// hasWords reports whether the search table can find term. It holds
// words, so it has nothing for a term without letters or digits, and
// takes a whole run of an unspaced script for one word.
func hasWords(term string) bool {
	found := false
	for _, r := range term {
		if unicode.In(r, unspaced...) {
			return false
		}
		found = found || unicode.IsLetter(r) || unicode.IsNumber(r)
	}
	return found
}

// opensPrefix reports whether term, which has words, is long enough
// after the punctuation the tokenizer drops to match longer words too.
func opensPrefix(term string) bool {
	tokens := strings.FieldsFunc(term, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	length := 0
	for _, r := range tokens[len(tokens)-1] {
		// The tokenizer removes these accents.
		if r < 0x0300 || r > 0x036f {
			length++
		}
	}
	return length >= 2
}

// termSeparator cannot be part of a term, as control characters are
// dropped from a query.
const termSeparator = "\n"

// Literal terms are checked in Go, by the function that marks them
// too, so a search and its marks agree. The text comes as a BLOB
// because the driver ends a TEXT argument at its first NUL.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("holds_terms", 2,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			text, _ := args[0].([]byte)
			terms, _ := args[1].(string)
			return holdsTerms(termtext.Sanitize(string(text)), strings.Split(terms, termSeparator)), nil
		})
}

// condition returns SQL to append to a WHERE clause so that the text
// in column, as displayed, must hold every literal term, and the
// values it binds.
func (q searchQuery) condition(column string) (string, []any) {
	if len(q.literals) == 0 {
		return "", nil
	}
	return " AND holds_terms(CAST(" + column + " AS BLOB), ?)", []any{strings.Join(q.literals, termSeparator)}
}

// holdsTerms reports whether text holds every literal term.
func holdsTerms(text string, literals []string) bool {
	if len(literals) == 0 {
		return true
	}
	if slices.ContainsFunc(literals, hasLetterASCII) {
		text = lowerASCII(text)
	}
	return !slices.ContainsFunc(literals, func(term string) bool { return !strings.Contains(text, term) })
}

func hasLetterASCII(term string) bool {
	return strings.ContainsFunc(term, func(r rune) bool { return 'a' <= r && r <= 'z' })
}

// lowerASCII keeps every byte offset, unlike strings.ToLower.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// addMarks marks every literal term in text, which may hold marks
// already. Matches that overlap or touch share one mark, so a run of
// the same symbol reads as one match.
func addMarks(text string, literals []string) string {
	type span struct{ start, end int }
	var spans []span
	var plain strings.Builder
	for i, part := range strings.Split(text, MatchStart) {
		match, rest, closed := strings.Cut(part, MatchEnd)
		if i > 0 && closed {
			spans = append(spans, span{plain.Len(), plain.Len() + len(match)})
		}
		plain.WriteString(match + rest)
	}
	text = plain.String()
	lower := lowerASCII(text)
	for _, term := range literals {
		for at := 0; ; {
			i := strings.Index(lower[at:], term)
			if i < 0 {
				break
			}
			start, end := wholeCharacters(text, at+i, at+i+len(term))
			spans = append(spans, span{start, end})
			at = end
		}
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var out strings.Builder
	done := 0
	for i := 0; i < len(spans); {
		s := spans[i]
		for i++; i < len(spans) && spans[i].start <= s.end; i++ {
			s.end = max(s.end, spans[i].end)
		}
		out.WriteString(text[done:s.start] + MatchStart + text[s.start:s.end] + MatchEnd)
		done = s.end
	}
	return out.String() + text[done:]
}

// wholeCharacters widens a match so that a mark does not cut an accent,
// a skin tone or the rest of a joined emoji off its character.
func wholeCharacters(text string, start, end int) (int, int) {
	const joiner = '\u200d'
	attached := func(r rune) bool {
		return r == joiner || unicode.IsMark(r) || r >= 0x1f3fb && r <= 0x1f3ff
	}
	for start > 0 {
		first, _ := utf8.DecodeRuneInString(text[start:])
		before, size := utf8.DecodeLastRuneInString(text[:start])
		if !attached(first) && before != joiner {
			break
		}
		start -= size
	}
	for end < len(text) {
		last, _ := utf8.DecodeLastRuneInString(text[:end])
		after, size := utf8.DecodeRuneInString(text[end:])
		if !attached(after) && last != joiner {
			break
		}
		end += size
	}
	return start, end
}

// snippetContext is how many characters a cut snippet keeps on each
// side of the match.
const snippetContext = 60

// cutSnippet returns the part of a marked text around the first
// occurrence of a literal term.
func cutSnippet(marked, term string) string {
	start := max(0, strings.Index(lowerASCII(marked), term))
	end := min(len(marked), start+len(term))
	for range snippetContext {
		_, before := utf8.DecodeLastRuneInString(marked[:start])
		_, after := utf8.DecodeRuneInString(marked[end:])
		start, end = start-before, end+after
	}
	cut := marked[start:end]
	// A mark that the cut went through gets its other end back.
	if i := strings.Index(cut, MatchEnd); i >= 0 && !strings.Contains(cut[:i], MatchStart) {
		cut = MatchStart + cut
	}
	if i := strings.LastIndex(cut, MatchStart); i >= 0 && !strings.Contains(cut[i:], MatchEnd) {
		cut += MatchEnd
	}
	if start > 0 {
		cut = "…" + cut
	}
	if end < len(marked) {
		cut += "…"
	}
	return cut
}
