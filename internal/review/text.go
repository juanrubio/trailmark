package review

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/termtext"
)

const (
	commandLimit = 200    // characters of a command in a conversation
	outputLimit  = 20_000 // characters of an output in its file
	textLimit    = 20_000 // characters of a message in a conversation
	contextLimit = 2_000  // characters of a message shown again
	titleLimit   = 120
	cutMargin    = 64 << 10 // bytes searched for keys beyond what is kept
	longestKey   = 16 << 10 // characters of a key that can stand at a cut
	dateLayout   = "2 Jan 2006"
)

// chain is a hash of a message and all messages before it, so equal
// chains are equal conversations up to there.
type chain [sha256.Size]byte

func (c chain) next(m index.TranscriptMessage) chain {
	h := sha256.New()
	h.Write(c[:])
	// The lengths keep one field from running into the next.
	fmt.Fprintf(h, "%d %s %d %s %d ", len(m.Role), m.Role, len(m.Kind), m.Kind, len(m.Text))
	h.Write([]byte(m.Text))
	var next chain
	h.Sum(next[:0])
	return next
}

func (c chain) MarshalText() ([]byte, error) { return []byte(hex.EncodeToString(c[:])), nil }

func (c *chain) UnmarshalText(text []byte) error {
	b, err := hex.DecodeString(string(text))
	if err != nil || len(b) != len(c) {
		return fmt.Errorf("%q is not a hash", text)
	}
	copy(c[:], b)
	return nil
}

// tokens estimates how many tokens a text of so many bytes has.
func tokens(bytes int) int { return (bytes + 3) / 4 }

// spoken is what a person typed or the agent said in a message.
func spoken(m index.TranscriptMessage) (who, text string, ok bool) {
	if m.Kind != "message" {
		return "", "", false
	}
	switch m.Role {
	case "assistant":
		return "Agent", strings.TrimSpace(m.Text), true
	case "user":
		typed, _ := adapter.Typed(m.Text)
		return "User", typed, typed != ""
	}
	return "", "", false
}

// entry is a message as it stands in a conversation file. An output is
// only named there and has a file of its own. So has a text that is too
// long to be read with the others: mostly something that was pasted.
func entry(session, number int, m index.TranscriptMessage) string {
	if who, said, ok := spoken(m); ok {
		first := ""
		if insertion(m) != "" {
			first = inserted(session, number, m) + "\n"
		}
		note := "; the whole text is in " + outputName(session, number)
		return first + fmt.Sprintf("[%d] %s%s\n%s\n", number, who, at(m.Timestamp), guard(cutMiddle(clean(said), textLimit, note)))
	}
	size := utf8.RuneCountInString(raw(m))
	switch {
	case m.Kind == "tool_call":
		return fmt.Sprintf("[%d] Command: %s\n", number, line(m.Text, commandLimit))
	case m.Kind == "tool_output" && size == 0:
		return fmt.Sprintf("[%d] Output: empty\n", number)
	case m.Kind == "tool_output":
		return fmt.Sprintf("[%d] Output: %s characters, %s\n", number, count(size), outputName(session, number))
	}
	if m.Role != "user" {
		return fmt.Sprintf("[%d] Inserted: instructions, %s characters\n", number, count(size))
	}
	return inserted(session, number, m)
}

// insertion is what a harness put into a user message, "" if nothing.
func insertion(m index.TranscriptMessage) string {
	if m.Kind != "message" || m.Role != "user" {
		return ""
	}
	_, holds := adapter.Typed(m.Text)
	return holds
}

// inserted names it and the file with the whole message: a person can
// have typed what looks like a text of the harness.
func inserted(session, number int, m index.TranscriptMessage) string {
	size := utf8.RuneCountInString(raw(m))
	if size == 0 {
		return fmt.Sprintf("[%d] Inserted: %s\n", number, insertion(m))
	}
	return fmt.Sprintf("[%d] Inserted: %s, %s characters, %s\n", number, insertion(m), count(size), outputName(session, number))
}

// output is the file of an output, a long text or an inserted one, "" if
// there is none.
func output(m index.TranscriptMessage) string {
	if _, said, ok := spoken(m); ok && utf8.RuneCountInString(clean(said)) > textLimit {
		return hide(raw(m)) + "\n"
	}
	text := raw(m)
	if m.Kind != "tool_output" && insertion(m) == "" || text == "" {
		return ""
	}
	return hideAndCut(text) + "\n"
}

// hideAndCut hides the keys in an output and cuts it in the middle. A
// long one is only searched where it is kept, and further: a key that
// was cut in two is not known as one, so nothing near such a cut stays.
func hideAndCut(text string) string {
	const end = outputLimit/2*utf8.UTFMax + cutMargin
	if len(text) <= 2*end {
		return cutMiddle(hide(text), outputLimit, "")
	}
	first := []rune(hide(strings.ToValidUTF8(text[:end], "")))
	last := []rune(hide(strings.ToValidUTF8(text[len(text)-end:], "")))
	first = first[:max(0, min(outputLimit/2, len(first)-longestKey))]
	last = last[len(last)-max(0, min(outputLimit/2, len(last)-longestKey)):]
	return leaveOut(string(first), utf8.RuneCountInString(text)-len(first)-len(last), "", string(last))
}

func raw(m index.TranscriptMessage) string { return strings.TrimSpace(termtext.Sanitize(m.Text)) }

// before is a spoken message that was read earlier, for context.
func before(number int, who, said string) string {
	return fmt.Sprintf("[%d] %s, before\n%s\n", number, who, guard(cutMiddle(clean(said), contextLimit, "")))
}

func outputName(session, number int) string {
	return fmt.Sprintf("outputs/%02d/%04d.txt", session, number)
}

func at(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Local().Format(", 2 Jan 15:04")
}

// clean is log text without control characters, keys and passwords.
func clean(text string) string { return hide(termtext.Sanitize(text)) }

var numbered = regexp.MustCompile(`(?m)^\[[0-9]+\]`)

// guard keeps a text from looking like the start of another message.
func guard(text string) string { return numbered.ReplaceAllString(text, " $0") }

// line is a text on one line of at most max characters.
func line(text string, max int) string {
	text = strings.Join(strings.Fields(clean(text)), " ")
	if runes := []rune(text); len(runes) > max {
		return string(runes[:max-1]) + "…"
	}
	return text
}

// cutMiddle leaves out the middle of a text of more than max characters
// and says so, with a note.
func cutMiddle(text string, max int, note string) string {
	if len(text) <= max {
		return text
	}
	runes := []rune(text)
	left := len(runes) - max
	if left <= 0 {
		return text
	}
	return leaveOut(string(runes[:max/2]), left, note, string(runes[len(runes)-max/2:]))
}

func leaveOut(first string, left int, note, last string) string {
	return fmt.Sprintf("%s\n… %s characters left out%s …\n%s", first, count(left), note, last)
}

// count writes a number with commas.
func count(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
