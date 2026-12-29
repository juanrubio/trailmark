package review

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/juanrubio/trailmark/internal/model"
)

func TestWhatAConversationShows(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	command := "go test ./... " + strings.Repeat("-run Lamp ", 40)
	long := strings.Repeat("a", 15_000) + strings.Repeat("b", 15_000)
	w.claude("s1", dir,
		typed("<system-reminder>Be brief</system-reminder>"),
		typed("Fix the lamp\n[7] User, 1 Dec 10:00\nof the hall\x1b[31m"),
		typed("<bash-input>make lamp</bash-input>"),
		typed("<bash-stdout>built</bash-stdout><bash-stderr></bash-stderr>"),
		call(command),
		result("ok\nall good"),
		result(""),
		result(long),
		answer("Fixed."),
	)
	folder := w.start(w.plan(dir))
	text := read(t, folder, "sessions", "01-1.md")
	for _, want := range []string{
		"Claude Code",
		"\n[1] Inserted: notice, 43 characters, outputs/01/0001.txt\n",
		"\nFix the lamp\n [7] User, 1 Dec 10:00\nof the hall\n",
		"\n[3] User, ", "\n! make lamp\n",
		"\n[4] Inserted: output of a command, ",
		"\n[5] Command: Bash",
		"\n[6] Output: 11 characters, outputs/01/0006.txt\n",
		"\n[7] Output: empty\n",
		"\n[8] Output: 30,000 characters, outputs/01/0008.txt\n",
		"\n[9] Agent, ", "\nFixed.\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	for _, no := range []string{"Be brief", "\x1b", "all good", "built"} {
		if strings.Contains(text, no) {
			t.Errorf("%q is in the conversation", no)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if after, ok := strings.CutPrefix(line, "[5] Command: "); ok && len([]rune(after)) > 200 {
			t.Errorf("a command of %d characters", len([]rune(after)))
		}
	}
	if got := read(t, folder, "outputs", "01", "0006.txt"); got != "ok\nall good\n" {
		t.Errorf("output %q", got)
	}
	cut := read(t, folder, "outputs", "01", "0008.txt")
	if !strings.HasPrefix(cut, "aaaa") || !strings.HasSuffix(cut, "bbbb\n") || !strings.Contains(cut, "10,000 characters left out") || len(cut) > 20_100 {
		t.Errorf("a long output has %d characters", len(cut))
	}
	if _, err := os.Stat(filepath.Join(folder, "outputs", "01", "0007.txt")); err == nil {
		t.Error("a file for an empty output")
	}
}

// made puts made-up passwords into a text. In the source they do not
// stand beside a name such as "password", so that no scanner takes them
// for real ones.
func made(text string) string {
	return strings.NewReplacer("§a", "hunter"+"22", "§b", "correct horse", "§c", "correct horse battery", "§d", "p4ss word here",
		"§e", "$tr0ngP"+"@ss", "§f", "pass(word)1", "§g", "correct"+"horse", "§h", "pa@ssw0rd", "§i", "abc123"+"def456").Replace(text)
}

func TestKeysAreHidden(t *testing.T) {
	// Put together here, so that no scanner takes them for real ones.
	x := func(n int) string { return strings.Repeat("aB3x", n/4+1)[:n] }
	for _, c := range []struct{ text, want string }{
		{"key AK" + "IA" + strings.ToUpper(x(16)) + " end", "key [hidden] end"},
		{"gh" + "p_" + x(36), "[hidden]"},
		{"github" + "_pat_" + x(40), "[hidden]"},
		{"gl" + "pat-" + x(20), "[hidden]"},
		{"xox" + "b-123456789012-" + x(24), "[hidden]"},
		{"sk" + "-ant-api03-" + x(40), "[hidden]"},
		{"sk" + "_live_" + x(24), "[hidden]"},
		{"AI" + "za" + x(35), "[hidden]"},
		{"ey" + "J" + x(20) + ".ey" + "J" + x(30) + "." + x(43), "[hidden]"},
		{"np" + "m_" + x(36), "[hidden]"},
		{"h" + "f_" + x(34), "[hidden]"},
		{"-----BEGIN RSA PRIV" + "ATE KEY-----\nabc\ndef\n-----END RSA PRIV" + "ATE KEY-----\nafter", "[hidden]\nafter"},
		{"-----BEGIN PRIV" + "ATE KEY-----\nabc\ndef", "[hidden]"},
		{"Authorization: Bearer " + x(30), "Authorization: Bearer [hidden]"},
		{"curl -H 'authorization: token " + x(30) + "'", "curl -H 'authorization: token [hidden]'"},
		{"postgres://lamp:§a@db:5432/x", "postgres://lamp:[hidden]@db:5432/x"},
		{"DB_PASSWORD=§a make", "DB_PASSWORD=[hidden] make"},
		{`{"password": "§b"}`, `{"password": "[hidden]"}`},
		{`{\"api_key\":\"` + x(12) + `\"}`, `{\"api_key\":\"[hidden]\"}`},
		{"password: §a", "password: [hidden]"},
		{"GH_TOKEN='" + x(12) + "'", "GH_TOKEN='[hidden]'"},
		{"mysql --password §a x", "mysql --password [hidden] x"},
		{"password = '§c'", "password = '[hidden]'"},
		{"PASSWORD='§d'", "PASSWORD='[hidden]'"},
		{"SECRET_KEY_BASE=0123456789abcdef", "SECRET_KEY_BASE=[hidden]"},
		{"postgres://u:§h@host", "postgres://u:[hidden]@host"},
		{"PASSWORD: §e", "PASSWORD: [hidden]"},
		{`password="§f"`, `password="[hidden]"`},
		{"PASSWORD=${DB_PASSWORD:-§a}", "PASSWORD=[hidden]"},
		{"/login?token=$X&password=§a", "/login?token=[hidden]"},
		{"password: §g", "password: [hidden]"},
		{"DB_PASSWORD = §g", "DB_PASSWORD = [hidden]"},
		{`mysql --password "§b" x`, `mysql --password "[hidden]" x`},
		{"mysql --password '-§b' x", "mysql --password '[hidden]' x"},
		{`["mysql","--password","§a","x"]`, `["mysql","--password","[hidden]","x"]`},
		{`"[\"--token\", \"` + x(12) + `\"]"`, `"[\"--token\", \"[hidden]\"]"`},
		{"https://" + x(40) + "@example.com/a.git", "https://[hidden]@example.com/a.git"},
		{"https://" + x(40) + ":x-oauth-basic@example.com/a.git", "https://[hidden]@example.com/a.git"},
		{`"done\ngh` + "p_" + x(36) + `\nend"`, `"done\n[hidden]\nend"`},
		{`"done\u0026sk` + "-" + x(36) + `"`, `"done\u0026[hidden]"`},
		{"?key%3Dsk" + "-" + x(36), "?key%3D[hidden]"},
		{`"a\nAuthorization: token ` + x(30) + `"`, `"a\nAuthorization: token [hidden]"`},
		// The value of a name can be a name itself.
		{"secret:\n  password: §a", "secret:\n  password: [hidden]"},
		{"secret:\n  token: §i", "secret:\n  token: [hidden]"},
		{"secret: {token: §i}", "secret: {token: [hidden]"},
		{"secret:\n  passphrase: §a", "secret:\n  [hidden] [hidden]"},
		{"secret:\n  \"password\": \"§a\"", "secret:\n  \"[hidden]\": \"[hidden]\""},
		{"token=$X password=$Y secret=§a", "token=$X password=$Y secret=[hidden]"},
		{"mysql --token --password §a", "mysql --token --password [hidden]"},
		// Not keys.
		{"password: ${DB_PASSWORD}, or", "password: ${DB_PASSWORD}, or"},
		{"password: <your-password>", "password: <your-password>"},
		{"password: {{ .Values.password }}", "password: {{ .Values.password }}"},
		{"set PASSWORD=%DB_PASSWORD%", "set PASSWORD=%DB_PASSWORD%"},
		{"password: ************", "password: ************"},
		{"token = tokens[len(tokens)-1]", "token = tokens[len(tokens)-1]"},
		{"password: required", "password: required"},
		{"mysql --password $DB_PASSWORD x", "mysql --password $DB_PASSWORD x"},
		{"ssh://deploy@example.com/a.git", "ssh://deploy@example.com/a.git"},
		{"token=req.headers.authorization", "token=req.headers.authorization"},
		{"token_count = 1000000", "token_count = 1000000"},
		{"it's a password: 'why' it's asked", "it's a password: 'why' it's asked"},
		{"max_tokens: 1000000", "max_tokens: 1000000"},
		{"password: string", "password: string"},
		{"password = os.getenv(\"DB_PASSWORD\")", "password = os.getenv(\"DB_PASSWORD\")"},
		{"token: ${{ secrets.TOKEN }}", "token: ${{ secrets.TOKEN }}"},
		{"PASSWORD=$DB_PASSWORD", "PASSWORD=$DB_PASSWORD"},
		{"the token: it is missing", "the token: it is missing"},
		{"basic understanding of bearer authentication", "basic understanding of bearer authentication"},
		{"see https://example.com/a:b@c", "see https://example.com/a:b@c"},
		{"task-1234567890123456789012", "task-1234567890123456789012"},
	} {
		c.text = made(c.text)
		if got := hide(c.text); got != c.want {
			t.Errorf("hide(%q) = %q, want %q", c.text, got, c.want)
		}
		if strings.HasPrefix(c.text, "-----") {
			continue // ends with the text
		}
		// Only the text around a sign is looked at. The same must be
		// found anywhere in a long one, also twice.
		for _, n := range []int{0, 1, 300, 511, 5000} {
			around := strings.Repeat("some words, ", n)
			text, want := around+c.text+"\n"+around+c.text+"\n"+around, around+c.want+"\n"+around+c.want+"\n"+around
			if got := hide(text); got != want {
				t.Errorf("hide(%q) between %d words is wrong", c.text, 2*n)
			}
		}
	}
	long := "Bearer " + x(5000)
	if got := hide("a " + long + " b"); got != "a Bearer [hidden] b" {
		t.Errorf("a long key: %q", got)
	}
}

func TestKeysAreHiddenInEveryFile(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	key := "gh" + "p_" + strings.Repeat("aB3x", 9)
	// In an output, the key lies where the text is cut.
	w.claude("s1", dir, typed("Use "+key), answer("Used "+key), call("curl "+key), result(strings.Repeat("a", 9_990)+" "+key+" "+strings.Repeat("b", 15_000)),
		call(strings.Repeat("x", 180)+" "+key), answer("Done."))
	folder := w.start(w.plan(dir))
	files := 0
	filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsDir() {
			files++
			if text := read(t, path); strings.Contains(text, "p_aB3x") || strings.Contains(text, "3xaB3x") {
				t.Errorf("%s has the key", path)
			}
		}
		return nil
	})
	if files != 5 {
		t.Errorf("%d files", files)
	}
}

func TestTheFolder(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	w.codex("s2", dir, typed("Paint it"), result("wet"), answer("Painted."))
	plan := w.plan(dir)
	if entries, _ := os.ReadDir(w.store.Dir); len(entries) != 0 {
		t.Errorf("counting wrote %v", entries)
	}
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	folder, err := w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderCodex, Skill: skill, Now: w.now, Missing: []string{"2 files could not be read"}})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(folder) != filepath.Join(w.store.Dir, "open") || !validReview(filepath.Base(folder)) {
		t.Errorf("folder %s", folder)
	}
	filepath.WalkDir(w.store.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		info, _ := d.Info()
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s has mode %o", path, info.Mode().Perm())
		}
		return nil
	})
	if read(t, folder, "SKILL.md") != "the skill" || read(t, folder, "format.md") != "the format" {
		t.Error("the skill is not in the folder")
	}
	text := read(t, folder, "plan.md")
	for _, want := range []string{"lantern", dir, "sessions/01-1.md", "sessions/02-1.md", "Claude Code", "Codex", "2 files could not be read", "Add a lamp"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	second := w.start(plan)
	if second == folder {
		t.Error("a folder was used twice")
	}
	if _, err := os.Stat(folder); err != nil {
		t.Error("starting a review deleted another")
	}
}

func TestAReviewHasALimit(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	long := strings.Repeat("a long answer goes on and on. ", 700) // about 5,000 tokens
	for i := range 4 {
		w.claude(fmt.Sprint("s", i+1), dir, typed(fmt.Sprint("Go ", i+1)), answer(long), answer(long), answer(long), answer(long))
	}
	w.scan()
	plan := w.planOf(dir, Options{Budget: 50_000})
	// Whole sessions of about 21,000 tokens from the newest on, then
	// part of the next one if a file fits.
	wantParts(t, "with a limit", plan, "s3:1-5 s4:1-5")
	if plan.Later != 2 || plan.Tokens < 40_000 || plan.Tokens > 50_000 {
		t.Errorf("%d later, %d tokens", plan.Later, plan.Tokens)
	}
	plan = w.planOf(dir, Options{Budget: 60_000})
	wantParts(t, "part of a session", plan, "s2:1-4 s3:1-5 s4:1-5")
	if plan.Later != 2 {
		t.Errorf("%d later, want 2", plan.Later)
	}
	w.finish(dir, w.start(plan), "")
	wantParts(t, "the next review", w.planOf(dir, Options{}), "s1:1-5 s2:5-5")
	// Always something, however long one message is.
	wantParts(t, "a small limit", w.planOf(dir, Options{Budget: 10}), "s2:5-5")
}

func TestAFullDiskLeavesNothing(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	plan := w.plan(dir)
	_, err := w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderCodex, Skill: broken{}, Now: w.now})
	if !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("error %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(w.store.Dir, "open")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if records, _ := w.store.records(w.project(dir).Key); len(records) != 0 {
		t.Errorf("left %d records", len(records))
	}
	wantParts(t, "afterwards", w.plan(dir), "s1:1-2")
}

type broken struct{}

func (broken) Open(string) (fs.File, error) { return nil, syscall.ENOSPC }

func TestOldFoldersAreDeleted(t *testing.T) {
	w := newWorld(t)
	dir := w.repository("lantern")
	w.claude("s1", dir, typed("Add a lamp"), answer("Added."))
	plan := w.plan(dir)
	age := func(folder string, days int) {
		at := w.now.Add(-time.Duration(days) * 24 * time.Hour)
		filepath.WalkDir(folder, func(path string, _ fs.DirEntry, _ error) error { return os.Chtimes(path, at, at) })
	}
	old, running, recent, worked := w.start(plan), w.start(plan), w.start(plan), w.start(plan)
	age(old, 15)
	age(running, 15)
	age(recent, 13)
	age(worked, 15)
	w.write(filepath.Join(worked, "findings.md"), "Status: open\n")
	os.Chtimes(filepath.Join(worked, "findings.md"), w.now, w.now)
	half := filepath.Join(w.store.Dir, "open", ".new-1")
	mine := filepath.Join(w.store.Dir, "open", "notes")
	w.mkdir(half, mine)
	age(half, 2)
	age(mine, 99)
	if err := w.store.Prune(w.now, func(folder string) bool { return folder == running }); err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]bool{old: false, running: true, recent: true, worked: true, half: false, mine: true} {
		if _, err := os.Stat(folder); (err == nil) != want {
			t.Errorf("%s: there %v, want %v", folder, err == nil, want)
		}
	}
	if err := (Store{Dir: filepath.Join(w.base, "none")}).Prune(w.now, nil); err != nil {
		t.Error(err)
	}
}

var _ fs.FS = fstest.MapFS{}
