package index

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var prefixTexts = []string{
	"fix the deployment pipeline",          // 1
	"redeploy it",                          // 2
	"see internal/worker/pool.go",          // 3
	"a note about plan b",                  // 4
	"развертывание сервиса",                // 5
	"部署流程 完成",                              // 6
	"Café menu",                            // 7
	"upload or retry, not near here: text", // 8
}

func prefixIndex(t *testing.T) *Index {
	t.Helper()
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	if err := ix.Upsert(context.Background(), textSession("/logs/a", prefixTexts...), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	return ix
}

func assertMatches(t *testing.T, ix *Index, query string, want ...int) {
	t.Helper()
	ctx := context.Background()
	seqs, err := ix.SearchInSession(ctx, "/logs/a", query)
	if err != nil {
		t.Errorf("%q in session: %v", query, err)
		return
	}
	if fmt.Sprint(seqs) != fmt.Sprint(want) {
		t.Errorf("%q in session = %v, want %v", query, seqs, want)
	}
	groups, err := ix.SearchContentScoped(ctx, query, []string{"/logs/a"}, 50)
	if err != nil {
		t.Errorf("%q across sessions: %v", query, err)
		return
	}
	count := 0
	for _, g := range groups {
		count += g.Count
	}
	if count != len(want) {
		t.Errorf("%q across sessions: %d matches, want %d", query, count, len(want))
	}
}

func TestSearchMatchesTheStartOfWords(t *testing.T) {
	ix := prefixIndex(t)
	assertMatches(t, ix, "deploy", 1)
	assertMatches(t, ix, "de pipe", 1)
	assertMatches(t, ix, "internal/work", 3)
	assertMatches(t, ix, "intern/worker") // only the last token is a prefix
	assertMatches(t, ix, "разверт", 5)
	assertMatches(t, ix, "部署", 6)
	assertMatches(t, ix, "cafe", 7)
}

func TestShortAndQuotedTermsStayExact(t *testing.T) {
	ix := prefixIndex(t)
	assertMatches(t, ix, "a", 4)
	assertMatches(t, ix, "b", 4)
	assertMatches(t, ix, "p")
	assertMatches(t, ix, `"deploy"`)
	assertMatches(t, ix, `"the deployment"`, 1)
	assertMatches(t, ix, `"the deploy"`)
	assertMatches(t, ix, `"deploy`) // unfinished quote
}

func TestQueryTextCannotBecomeSearchSyntax(t *testing.T) {
	ix := prefixIndex(t)
	// Operators are ordinary words.
	assertMatches(t, ix, "upload OR zzz")
	assertMatches(t, ix, "upload AND retry")
	assertMatches(t, ix, "upload NOT zzz")
	assertMatches(t, ix, "upload or", 8)
	assertMatches(t, ix, "not near", 8)
	assertMatches(t, ix, "NEAR(upload retry)")
	assertMatches(t, ix, "text:upload")
	assertMatches(t, ix, "here: text", 8)
	for _, query := range []string{
		`"`, `""`, `"""`, `*`, `**`, `up*"`, `^`, `^^upload`, `:`, `::`, `(`, `)`, `((`, `a)`, `-`, `+`, `{text}`,
		`upload" OR "retry`, `"a" + "b"`, `NEAR/2`, "up\x00load", "\x00\x00", "';--", `\`, "%_", "部", "👍👍",
	} {
		if _, err := ix.SearchInSession(context.Background(), "/logs/a", query); err != nil {
			t.Errorf("%q: %v", query, err)
		}
		if _, err := ix.SearchContentScoped(context.Background(), query, []string{"/logs/a"}, 5); err != nil {
			t.Errorf("%q: %v", query, err)
		}
	}
}

func unchanged(s string) string { return s }

func bracketed(marked string) string {
	return strings.NewReplacer(MatchStart, "[", MatchEnd, "]").Replace(marked)
}

func TestMarksShowWhatMatched(t *testing.T) {
	ix := prefixIndex(t)
	ctx := context.Background()
	for query, want := range map[string]map[int]string{
		"deploy":        {1: "fix the [deployment] pipeline"},
		"internal/work": {3: "see [internal/worker]/pool.go"},
		"cafe":          {7: "[Café] menu"},
		"zzz":           {},
	} {
		marked, err := ix.MarkMatches(ctx, "/logs/a", query, 1, len(prefixTexts), unchanged)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int]string{}
		for seq, text := range marked {
			got[seq] = bracketed(text)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q marks = %v, want %v", query, got, want)
		}
	}
	if marked, err := ix.MarkMatches(ctx, "/logs/a", "deploy", 2, 8, unchanged); err != nil || len(marked) != 0 {
		t.Errorf("outside the range: %v, %v", marked, err)
	}
	groups, err := ix.SearchContentScoped(ctx, "deploy", []string{"/logs/a"}, 5)
	if err != nil || len(groups) != 1 {
		t.Fatal(groups, err)
	}
	if got := bracketed(groups[0].Hits[0].Snippet); got != "fix the [deployment] pipeline" {
		t.Errorf("snippet = %q", got)
	}
}

// Ids of two sessions can interleave after rewrites.
func TestInSessionSearchStaysInItsSession(t *testing.T) {
	ix := prefixIndex(t)
	ctx := context.Background()
	for _, path := range []string{"/logs/b", "/logs/c"} {
		if err := ix.Upsert(ctx, textSession(path, "deployment one", "deployment two"), 1, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := ix.Upsert(ctx, textSession("/logs/b", "deploy", "other", "deploy again", "deploy more"), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/logs/a": "[1]", "/logs/b": "[1 3 4]", "/logs/c": "[1 2]", "/logs/none": "[]"} {
		seqs, err := ix.SearchInSession(ctx, path, "deploy")
		if err != nil || fmt.Sprint(seqs) != want {
			t.Errorf("%s = %v %v, want %s", path, seqs, err, want)
		}
	}
}

// Marks must go into the text as displayed: a marker inside an escape
// sequence would change what sanitizing removes.
func TestMarksApplyToTheCleanedText(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	ctx := context.Background()
	if err := ix.Upsert(ctx, textSession("/logs/a", "\x1b[31mred\x1b[0m 31 files"), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	clean := strings.NewReplacer("\x1b[31m", "", "\x1b[0m", "").Replace
	marked, err := ix.MarkMatches(ctx, "/logs/a", "31", 1, 1, clean)
	if err != nil {
		t.Fatal(err)
	}
	if got := bracketed(marked[1]); got != "red [31] files" {
		t.Errorf("marked = %q", got)
	}
}

// Punctuation is not searched, so what is left of a term decides
// whether it may match the start of a longer word.
func TestTermsEndingInOneCharacterStayExact(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	texts := []string{
		"collect the commit config", // 1
		"written in c and more",     // 2
		"pass -a to it",             // 3
		"always append",             // 4
		"e\u0301 alone",             // 5: an accent is not a second character
		"every entry",               // 6
		"x-ray and x-rays",          // 7
		"部署 流程",                     // 8
	}
	if err := ix.Upsert(context.Background(), textSession("/logs/a", texts...), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	assertMatches(t, ix, "C++", 2)
	assertMatches(t, ix, "C#", 2)
	assertMatches(t, ix, "-a", 3)
	assertMatches(t, ix, "e\u0301", 5)
	assertMatches(t, ix, "x-r")     // "r" is not the start of "ray"
	assertMatches(t, ix, "x-ra", 7) // two characters are
	assertMatches(t, ix, "co++", 1) // as is "co"
}

func TestParseQueryEscapesAndPhrases(t *testing.T) {
	if got := parseQuery(`upload "retry helper" a"b`).match; !strings.Contains(got, `"retry helper"`) {
		t.Errorf("match = %q, want the quoted phrase preserved", got)
	}
	if got := parseQuery("").match; got != "" {
		t.Errorf("empty query match = %q", got)
	}
}
