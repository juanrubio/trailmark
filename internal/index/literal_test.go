package index

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/juanrubio/trailmark/internal/model"
)

func indexTexts(t *testing.T, texts ...string) *Index {
	t.Helper()
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	if err := ix.Upsert(context.Background(), textSession("/logs/a", texts...), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	return ix
}

// These scripts put no spaces between words, so the search table
// holds a whole run of them as one word.
func TestScriptsWithoutSpacesMatchAnywhere(t *testing.T) {
	ix := indexTexts(t,
		"これは検索のテストです",                    // 1
		"部署流程 完成",                        // 2
		"call the 検索API now, deployment", // 3
		"ภาษาไทยเขียนติดกัน",             // 4
		"데이터 검색",                         // 5: Korean has spaces
	)
	assertMatches(t, ix, "検索", 1, 3)
	assertMatches(t, ix, "テスト", 1)
	assertMatches(t, ix, "流程", 2)
	assertMatches(t, ix, "程", 2)
	assertMatches(t, ix, "ไทย", 4)
	assertMatches(t, ix, "검색", 5)
	assertMatches(t, ix, "索検")
	// Latin letters in such a term ignore case, as elsewhere.
	assertMatches(t, ix, "検索api", 3)
	// Every term must occur, whichever way it is searched.
	assertMatches(t, ix, "検索 テスト", 1)
	assertMatches(t, ix, "deploy 検索", 3)
	assertMatches(t, ix, "検索 deploy", 3)
	assertMatches(t, ix, "deploy 流程")
	assertMatches(t, ix, "検索 missing")
	// Japanese input types a wide space.
	assertMatches(t, ix, "検索\u3000テスト", 1)
	// A quoted phrase is taken as it is, space included.
	assertMatches(t, ix, `"流程 完成"`, 2)
	assertMatches(t, ix, `"完成 流程"`)
}

func TestSymbolsAreFound(t *testing.T) {
	ix := indexTexts(t,
		"p->next = q",           // 1
		"make && make install",  // 2
		"looks good 👍🏽 merging", // 3
		"done🤖",                 // 4: the search table takes this emoji for a letter
		"100% of a_b in C:\\",   // 5
		"written in c, it's ok", // 6
	)
	assertMatches(t, ix, "->", 1)
	assertMatches(t, ix, `"->"`, 1)
	assertMatches(t, ix, "&&", 2)
	assertMatches(t, ix, "make &&", 2)
	assertMatches(t, ix, "&& next")
	assertMatches(t, ix, "👍", 3)
	assertMatches(t, ix, "🤖", 4)
	assertMatches(t, ix, "||")
	// Nothing in a term is a wildcard or can end it.
	assertMatches(t, ix, "%", 5)
	assertMatches(t, ix, "_", 5)
	assertMatches(t, ix, "%%")
	assertMatches(t, ix, `\`, 5)
	assertMatches(t, ix, "'", 6)
	assertMatches(t, ix, `" "`)
	assertMatches(t, ix, `make " "`, 2)
	// A term with a letter or digit in it goes by its words, as before.
	assertMatches(t, ix, "C++", 5, 6)
	assertMatches(t, ix, "p->", 1)
}

func marksOf(t *testing.T, ix *Index, query string, clean func(string) string) map[int]string {
	t.Helper()
	marked, err := ix.MarkMatches(context.Background(), "/logs/a", query, 1, 100, clean)
	if err != nil {
		t.Fatalf("%q: %v", query, err)
	}
	got := map[int]string{}
	for seq, text := range marked {
		got[seq] = bracketed(text)
	}
	return got
}

func TestMarksIncludeTextFoundDirectly(t *testing.T) {
	ix := indexTexts(t,
		"これは検索のテスト、検索です",             // 1
		"deployment of 検索API, 検索api", // 2
		"a -> b -> c",                // 3
		"title ===== next",           // 4
	)
	for query, want := range map[string]map[int]string{
		"検索":         {1: "これは[検索]のテスト、[検索]です", 2: "deployment of [検索]API, [検索]api"},
		"検索のテ テスト":   {1: "これは[検索のテスト]、検索です"}, // overlapping terms share a mark
		"検索API":      {2: "deployment of [検索API], [検索api]"},
		"deploy 検索":  {2: "[deployment] of [検索]API, [検索]api"},
		"->":         {3: "a [->] b [->] c"},
		"b ->":       {3: "a [->] [b] [->] c"},
		"-> missing": {},
		"=":          {4: "title [=====] next"}, // a run reads as one match
	} {
		if got := marksOf(t, ix, query, unchanged); !reflect.DeepEqual(got, want) {
			t.Errorf("%q marks = %v, want %v", query, got, want)
		}
	}
	// What is on display is what gets marked.
	clean := strings.NewReplacer("検索", "", "a -> b", "a-b").Replace
	if got := marksOf(t, ix, "検索", clean); len(got) != 0 {
		t.Errorf("marks in text that is not shown: %v", got)
	}
	if got := marksOf(t, ix, "->", clean); got[3] != "a-b [->] c" {
		t.Errorf("marks after cleaning = %q", got[3])
	}
}

func contentHits(t *testing.T, ix *Index, query string, paths ...string) []ContentGroup {
	t.Helper()
	groups, err := ix.SearchContentScoped(context.Background(), query, paths, 50)
	if err != nil {
		t.Fatalf("%q: %v", query, err)
	}
	return groups
}

func TestSnippetsShowTextFoundDirectly(t *testing.T) {
	filler := strings.Repeat("長い文章", 200)
	ix := indexTexts(t, "short 検索 text", filler+"検索"+filler, "deployment "+filler+"流程API")
	groups := contentHits(t, ix, "検索", "/logs/a")
	if len(groups) != 1 || len(groups[0].Hits) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	if got := bracketed(groups[0].Hits[0].Snippet); got != "short [検索] text" {
		t.Errorf("whole message = %q", got)
	}
	long := bracketed(groups[0].Hits[1].Snippet)
	if !strings.HasPrefix(long, "…") || !strings.HasSuffix(long, "…") || !strings.Contains(long, "文章[検索]長い") {
		t.Errorf("cut snippet = %q", long)
	}
	if n := utf8.RuneCountInString(long); n > 150 || !utf8.ValidString(long) {
		t.Errorf("cut snippet has %d characters", n)
	}
	// The part around the term the index cannot find is the telling one.
	mixed := contentHits(t, ix, "deploy 流程api", "/logs/a")
	if len(mixed) != 1 || !strings.HasSuffix(bracketed(mixed[0].Hits[0].Snippet), "長い文章[流程API]") {
		t.Errorf("mixed = %+v", mixed)
	}
}

// Matches found in the text itself have no relevance score, so the
// usual tie-breaks order them: conversation first, then recency.
func TestDirectMatchesAreCountedAndOrdered(t *testing.T) {
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	ctx := context.Background()
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	add := func(path string, age int, kinds ...string) {
		at := day.AddDate(0, 0, -age)
		s := &model.Session{Provider: model.ProviderCodex, ID: path, SourcePath: path, LastActivityAt: &at}
		for i, kind := range kinds {
			s.Messages = append(s.Messages, model.Message{Seq: i + 1, Role: "user", Kind: kind, Text: "x => y"})
		}
		if err := ix.Upsert(ctx, s, 1, day); err != nil {
			t.Fatal(err)
		}
	}
	add("/logs/tools", 0, "tool_output", "tool_output", "tool_output", "tool_output", "tool_output")
	add("/logs/old", 9, "message")
	add("/logs/new", 1, "tool_output", "tool_output", "tool_call", "message")
	add("/logs/outside", 0, "message")

	scope := []string{"/logs/tools", "/logs/old", "/logs/new"}
	var order []string
	for _, g := range contentHits(t, ix, "=>", scope...) {
		order = append(order, g.Row.SourcePath)
		switch g.Row.SourcePath {
		case "/logs/tools":
			if g.Count != 5 || g.ConvCount != 0 || len(g.Hits) != 3 {
				t.Errorf("tools = %+v", g)
			}
		case "/logs/new":
			if g.Count != 4 || g.ConvCount != 1 || len(g.Hits) != 3 {
				t.Errorf("new = %+v", g)
			}
			if g.Hits[0].Seq != 4 || g.Hits[1].Seq != 1 {
				t.Errorf("hits = %+v, want the conversation first, then in order", g.Hits)
			}
		}
	}
	if want := []string{"/logs/new", "/logs/old", "/logs/tools"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	cut, err := ix.SearchContentRanked(ctx, "=>", scope, 1)
	if err != nil || len(cut.Groups) != 1 || !reflect.DeepEqual(cut.Cut, []string{"/logs/old", "/logs/tools"}) {
		t.Errorf("limited = %+v, %v", cut, err)
	}
}

// Terminal codes are not on display, so they are not text: colored
// tool output would otherwise match "[" and ";" all over.
func TestTerminalCodesAreNotSearched(t *testing.T) {
	ix := indexTexts(t,
		"\x1b[1;32mPASS\x1b[0m ok \x1b[31mFAIL\x1b[0m none", // 1
		"items[0] looks fine",                               // 2
		"検\x1b[1m索\x1b[0m done; yes",                        // 3
		"\x1b[1;32mx -> y",                                  // 4
		"nul\x00 byte => then",                              // 5
	)
	assertMatches(t, ix, "[", 2)
	assertMatches(t, ix, ";", 3)
	assertMatches(t, ix, "検索", 3)
	for query, want := range map[string]string{
		"[":       "items[[]0] looks fine",
		"検索":      "[検索] done; yes",
		"byte =>": "nul [byte] [=>] then",
		// The search table still holds the codes.
		"1 ->": "x [->] y",
	} {
		groups := contentHits(t, ix, query, "/logs/a")
		if len(groups) != 1 || len(groups[0].Hits) != 1 {
			t.Errorf("%q = %+v", query, groups)
		} else if got := bracketed(groups[0].Hits[0].Snippet); got != want {
			t.Errorf("%q snippet = %q, want %q", query, got, want)
		}
	}
}

// Styling half of a joined emoji would draw its parts separately.
func TestMarksKeepWholeEmoji(t *testing.T) {
	const family = "\U0001F468\u200D\U0001F469\u200D\U0001F467"
	ix := indexTexts(t, "good 👍🏽 ok", "a "+family+" b", "done \u2714\uFE0F yes")
	for query, want := range map[string]map[int]string{
		"👍":  {1: "good [👍🏽] ok"},
		"👩":  {2: "a [" + family + "] b"},
		"👧":  {2: "a [" + family + "] b"},
		"✔":  {3: "done [\u2714\uFE0F] yes"},
		"👍🏽": {1: "good [👍🏽] ok"},
	} {
		if got := marksOf(t, ix, query, unchanged); !reflect.DeepEqual(got, want) {
			t.Errorf("%q marks = %v, want %v", query, got, want)
		}
	}
}

// Each match in such a run widens to all of it, so the next one must
// be looked for after the run: otherwise this takes many seconds.
func TestLongRunsOfJoinedCharactersAreMarkedOnce(t *testing.T) {
	run := "a" + strings.Repeat("\u0301", 20000)
	start := time.Now()
	if got := addMarks("x "+run+" y", []string{"\u0301"}); got != "x "+MatchStart+run+MatchEnd+" y" {
		t.Errorf("marked text has %d bytes", len(got))
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %s", took)
	}
}

// Pasted text can hold more symbols than SQLite takes conditions.
func TestManySymbolsInOneQuery(t *testing.T) {
	var many []string
	for i := range 3000 {
		many = append(many, string(rune(0x2190+i%80))+string(rune(0x2500+i/80)))
	}
	text := strings.Join(many, " ")
	ix := indexTexts(t, text, "\u2190\u2500")
	for query, want := range map[string][]int{text: {1}, strings.Repeat("\u2190\u2500 ", 5000): {1, 2}} {
		seqs, err := ix.SearchInSession(context.Background(), "/logs/a", query)
		if err != nil || !reflect.DeepEqual(seqs, want) {
			t.Errorf("seqs = %v, %v, want %v", seqs, err, want)
		}
	}
}
