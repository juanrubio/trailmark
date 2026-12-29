package review

import (
	"regexp"
	"slices"
	"strings"
)

const hidden = "[hidden]"

// forms are keys and tokens that can be known by how they look. In
// escaped text a letter of the escape can stand right before one.
var forms = regexp.MustCompile(`(\\[nrtbf]|\\u[0-9a-fA-F]{4}|%[0-9a-fA-F]{2}|\b)(?:` + strings.Join([]string{
	`(?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16}\b`,                                   // AWS
	`gh[pousr]_[A-Za-z0-9]{20,}`,                                              // GitHub
	`github_pat_[A-Za-z0-9_]{20,}`,                                            // GitHub
	`gl(?:pat|dt|rt|cbt|ptt|agent|oas|soat|ft|imt|ffct)-[A-Za-z0-9_\-.]{20,}`, // GitLab
	`xox[a-z]-[A-Za-z0-9-]{10,}`,                                              // Slack
	`xapp-[A-Za-z0-9-]{10,}`,                                                  // Slack
	`hooks\.slack\.com/services/[A-Za-z0-9/]{20,}`,                            // Slack
	`sk-[A-Za-z0-9_\-]{20,}`,                                                  // OpenAI, Anthropic
	`(?:sk|rk|pk)_(?:live|test)_[A-Za-z0-9]{10,}`,                             // Stripe
	`whsec_[A-Za-z0-9]{20,}`,                                                  // Stripe
	`AIza[A-Za-z0-9_\-]{35}`,                                                  // Google
	`ya29\.[A-Za-z0-9_\-]{20,}`,                                               // Google
	`GOCSPX-[A-Za-z0-9_\-]{20,}`,                                              // Google
	`npm_[A-Za-z0-9]{30,}`,                                                    // npm
	`hf_[A-Za-z0-9]{30,}`,                                                     // Hugging Face
	`pypi-[A-Za-z0-9_\-]{40,}`,                                                // PyPI
	`dop_v1_[a-f0-9]{40,}`,                                                    // DigitalOcean
	`sbp_[a-f0-9]{30,}`,                                                       // Supabase
	`tskey-[A-Za-z0-9\-]{15,}`,                                                // Tailscale
	`SG\.[A-Za-z0-9_\-]{16,}\.[A-Za-z0-9_\-]{16,}`,                            // SendGrid
	`[0-9]{8,10}:AA[A-Za-z0-9_\-]{33}\b`,                                      // Telegram
	`eyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]*`,           // JSON web tokens
}, "|") + `)|-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----|\z)`)

var (
	// login is a name and a password in an address, or a key alone.
	login = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)([^\s/:@"']*)(?::([^\s/"']+))?@`)
	// header is what follows an authorization scheme.
	header = regexp.MustCompile(`(?i)((?:authorization["']?\s*[:=]\s*["']?(?:bearer|basic|token|digest)|bearer)\s+)([A-Za-z0-9._~+/=\-]{12,})`)
	// named is a value whose name says that it is secret.
	named = regexp.MustCompile(`(?i)((?:passwords?|passwd|pwd|passphrase|secret|token|api_?-?key|access_?-?key|private_?-?key|secret_?-?key(?:_base)?|credential)(?:\\?["'])?(?:\s*[:=]\s*|\s*:=\s*)(?:\\?["'])?)([^\s"'\\]+)`)
	// quoted is such a value with spaces in it.
	quoted = regexp.MustCompile(`(?i)((?:passwords?|passwd|pwd|passphrase|secret)(?:\\?["'])?\s*[:=]\s*)(?:(\\?")([^"\\\n]{4,})|(\\?')([^'\\\n]{4,}))`)
	// flag is such a value on a command line, or in a list of arguments.
	flag = regexp.MustCompile(`(?i)([\s"']--?(?:password|passwd|passphrase|token|api-key|secret)(?:\\?["'])?[\s,]+)(?:(\\?")([^"\\\n]+)|(\\?')([^'\\\n]+)|([^\s"'\\\-][^\s"'\\]*))`)
)

// hide replaces what looks like a key, a token or a password. It finds
// known forms only, and rather hides too much than too little.
//
// The patterns are slow, so they only see the text around a sign of a
// key. Outputs of many megabytes have few of them.
func hide(text string) string {
	var out strings.Builder
	done := 0
	for at := 0; at < len(text); {
		if !signAt(text, at) {
			at++
			continue
		}
		from, to := max(done, at-lead), segmentEnd(text, at, 0)
		for i := at + 1; i < to; i++ {
			if signAt(text, i) {
				to = segmentEnd(text, i, to)
			}
		}
		out.WriteString(text[done:from])
		out.WriteString(hideIn(text[from:to]))
		done, at = to, to
	}
	if done == 0 {
		return text
	}
	out.WriteString(text[done:])
	return out.String()
}

func hideIn(text string) string {
	text = forms.ReplaceAllString(text, "${1}"+hidden)
	text = login.ReplaceAllStringFunc(text, hideLogin)
	text = replace(header, text, func(value, _ string) bool { return hasDigit(value) || len(value) >= 24 })
	literal := func(value, _ string) bool { return !filledIn.MatchString(value) }
	text = replace(quoted, text, literal)
	text = replace(named, text, secretValue)
	return replace(flag, text, literal)
}

func hideLogin(text string) string {
	m := login.FindStringSubmatch(text)
	address, name, password := m[1], m[2], m[3]
	switch {
	case len(name) >= 16 && hasDigit(name) || len(name) >= 30: // a key, not a name
		return address + hidden + "@"
	case password != "":
		return address + name + ":" + hidden + "@"
	}
	return text
}

// near is how far before its end a value is searched for the name of
// another one.
const near = 256

// replace hides the last group of a pattern where its value is secret.
// A value can be the name of the next one, as in "secret:\n  token: x",
// so the search goes on inside it.
func replace(pattern *regexp.Regexp, text string, secret func(value, before string) bool) string {
	var out strings.Builder
	last := 0
	for from := 0; ; {
		at := pattern.FindStringSubmatchIndex(text[from:])
		if at == nil {
			break
		}
		group := len(at) - 2
		for at[group] < 0 {
			group -= 2 // of another alternative
		}
		match, start, end := from+at[0], from+at[group], from+at[group+1]
		from = max(start, end-near)
		if start < last || text[start:end] == hidden || !secret(text[start:end], text[match:start]) {
			continue
		}
		out.WriteString(text[last:start])
		out.WriteString(hidden)
		last = end
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// passwordName is a name that prose and code use for little else.
var passwordName = regexp.MustCompile(`(?i)^(?:pass|pwd|secret)`)

// secretValue tells a password from code and prose about one.
func secretValue(value, before string) bool {
	if strings.HasPrefix(value, hidden) || filledIn.MatchString(value) {
		return false
	}
	if strings.HasSuffix(before, `"`) || strings.HasSuffix(before, "'") {
		return len(value) >= 6
	}
	if code.MatchString(value) {
		return false
	}
	return hasDigit(value) && len(value) >= 6 || strings.HasSuffix(before, "=") && len(value) >= 8 ||
		passwordName.MatchString(before) && len(value) >= 10
}

var (
	// filledIn is a value that only says where the secret comes from:
	// $NAME, ${NAME}, $(command), {{ name }}, <name>, %NAME% or ****.
	filledIn = regexp.MustCompile(`^(?:\$\w+|\$\{[\w.]+\}?|\$\{\{.*|\$\(.*|\{\{.*|<[^<>]*>?|%\w+%|\*+)[,;.)\]}]*$`)
	// code is a part of a program: a name with dots, a call or an index.
	code = regexp.MustCompile(`^(?:[A-Za-z_]+(?:\??\.[A-Za-z_]+)+[,;]?$|[*&]?[A-Za-z_][\w.]*[(\[<{]|[(\[{*&][^0-9]*$)`)
)

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

const (
	lead    = 48  // bytes before a sign that belong to it: a scheme, a bot's number
	segment = 512 // bytes after it, and on to the next space or quotation mark
)

// signs are parts of what hide looks for, in lower case.
var signs = byStart(
	"akia", "asia", "abia", "acca", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_",
	"glpat-", "gldt-", "glrt-", "glcbt-", "glptt-", "glagent-", "gloas-", "glsoat-", "glft-", "glimt-", "glffct-",
	"xox", "xapp-", "hooks.slack", "sk-", "sk_", "rk_", "pk_", "whsec_", "aiza", "ya29.", "gocspx-", "npm_", "hf_",
	"pypi-", "dop_v1_", "sbp_", "tskey-", "sg.", ":aa", "eyj", "authorization", "bearer", "-----begin",
)

// names are what a password is called.
var names = byStart(
	"password", "passwd", "pwd", "passphrase", "secret", "token", "credential",
	"apikey", "api_key", "api-key", "accesskey", "access_key", "access-key",
	"privatekey", "private_key", "private-key", "secretkey", "secret_key", "secret-key",
)

// byStart sorts words by their first letter, the longest first: one can
// be the start of another.
func byStart(words ...string) (table [256][]string) {
	slices.SortStableFunc(words, func(a, b string) int { return len(b) - len(a) })
	for _, w := range words {
		table[w[0]] = append(table[w[0]], w)
	}
	return table
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func wordAt(text string, at int, words []string) string {
	for _, w := range words {
		if len(text)-at >= len(w) && strings.EqualFold(text[at:at+len(w)], w) {
			return w
		}
	}
	return ""
}

// signAt reports whether a key can be at or right after a position.
func signAt(text string, at int) bool {
	c := lower(text[at])
	if c == ':' && strings.HasPrefix(text[at:], "://") {
		rest := text[at+3 : min(len(text), at+3+segment)]
		end := strings.IndexAny(rest, " \t\r\n/\"'@")
		return end >= 0 && rest[end] == '@'
	}
	if wordAt(text, at, signs[c]) != "" {
		return true
	}
	name := wordAt(text, at, names[c])
	if name == "" {
		return false
	}
	// A name is a sign only with a value: after a colon or an equals
	// sign, or as an option of a command.
	rest := text[at+len(name) : min(len(text), at+len(name)+lead)]
	rest = strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(rest), "s"), "_base"), "\\\"' \t")
	return rest != "" && (rest[0] == ':' || rest[0] == '=' || at > 0 && text[at-1] == '-')
}

// segmentEnd is where the patterns stop looking for what a sign belongs
// to, and not before to. A private key has many lines and ends with one
// of its own.
func segmentEnd(text string, at, to int) int {
	if to == len(text) {
		return to
	}
	if wordAt(text, at, []string{"-----begin"}) != "" {
		first, _, _ := strings.Cut(text[at:], "\n")
		if strings.Contains(first, "PRIVATE KEY") {
			if end := strings.Index(text[at:], "-----END "); end >= 0 {
				if stop := strings.IndexByte(text[at+end:], '\n'); stop >= 0 {
					return max(to, at+end+stop)
				}
			}
			return len(text)
		}
	}
	end := at + segment
	if end <= to {
		return to
	}
	if end >= len(text) {
		return len(text)
	}
	if n := strings.IndexAny(text[end:], " \t\r\n\"'"); n >= 0 {
		return end + n
	}
	return len(text)
}
