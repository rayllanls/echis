// Package locale puts the texts of the server in the language chosen in the web
// interface. The texts in the code are in English, which is the default;
// catalog.json maps each one to Portuguese.
//
// Two ways to use it:
//   - T wraps a string (or format) where a document is built: reports and
//     notifications, whose bodies mix fixed labels with user data.
//   - Translate and JSON work on finished text at the API output. A text that is
//     not in the catalog is returned unchanged, so evidence and user content
//     keep their original form.
package locale

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Lang is a supported output language.
type Lang string

const (
	En Lang = "en" // the language of the source strings
	Pt Lang = "pt"
)

// Parse accepts only the supported languages.
func Parse(s string) (Lang, bool) {
	switch Lang(s) {
	case En, Pt:
		return Lang(s), true
	}
	return En, false
}

var current atomic.Value

// Current is the language of the installation. There is a single admin, so one
// value serves the API, the agents, the reports and the notifications.
func Current() Lang {
	if l, ok := current.Load().(Lang); ok {
		return l
	}
	return En
}

// Set changes the current language.
func Set(l Lang) { current.Store(l) }

//go:embed catalog.json
var catalogJSON []byte

type template struct {
	re      *regexp.Regexp
	head    string // fixed part before the first verb
	literal string // longest fixed part; both are checked before the regexp
	letters int    // letters in the fixed parts
	whole   bool   // distinctive enough to be recognized as a whole text
	out     string
}

type prefix struct {
	text, out string
}

var (
	catalog   map[string]string // English to Portuguese
	originals = map[string]string{}
	templates []template
	prefixes  []prefix
)

var verbRe = regexp.MustCompile(`%(?:\[(\d+)\])?[-+# 0]*\d*(?:\.\d+)?([a-zA-Z%])`)

// markup starts the pieces of a report or notification. They are translated by T
// when the document is built; a finished document may hold a person's own text.
const markup = "\n#*-<|"

func inDocument(s string) bool { return s != "" && strings.IndexByte(markup, s[0]) >= 0 }

func init() {
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic("locale: catalog.json: " + err.Error())
	}
	keys := make([]string, 0, len(catalog))
	for k := range catalog {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out := catalog[k]
		if verbRe.MatchString(k) {
			templates = append(templates, compile(k, out))
			continue
		}
		if s := strings.TrimSpace(k); strings.HasSuffix(s, ":") {
			prefixes = append(prefixes, prefix{k, out})
		}
		if _, dup := originals[out]; !dup {
			originals[out] = k
		}
	}
	sort.SliceStable(templates, func(i, j int) bool { return templates[i].letters > templates[j].letters })
	sort.SliceStable(prefixes, func(i, j int) bool { return len(prefixes[i].text) > len(prefixes[j].text) })
}

func compile(format, out string) template {
	var re strings.Builder
	re.WriteString(`(?s)\A`)
	t := template{out: out, head: format[:verbRe.FindStringIndex(format)[0]]}
	fixed := func(s string) {
		re.WriteString(regexp.QuoteMeta(s))
		if len(s) > len(t.literal) {
			t.literal = s
		}
		for _, r := range s {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
				t.letters++
			}
		}
	}
	last := 0
	for _, m := range verbRe.FindAllStringSubmatchIndex(format, -1) {
		fixed(format[last:m[0]])
		last = m[1]
		switch format[m[4]:m[5]] {
		case "%":
			fixed("%")
		case "d":
			re.WriteString(`(-?\d+)`)
		case "q":
			re.WriteString(`("(?:[^"\\]|\\.)*")`)
		case "t":
			re.WriteString(`(true|false)`)
		default:
			re.WriteString(`(.*?)`)
		}
	}
	fixed(format[last:])
	re.WriteString(`\z`)
	t.re = regexp.MustCompile(re.String())
	// Without a fixed start, more text is needed to tell it from user content.
	t.whole = !inDocument(format) && (t.letters >= 16 || len(t.head) > 1 && t.letters >= 5)
	return t
}

// T returns the translation of a catalog string in the current language. With a
// format, the result is the format to use, with the same arguments.
func T(source string) string {
	if Current() == Pt {
		if out, ok := catalog[source]; ok {
			return out
		}
	}
	return source
}

// Original gives back the source of a fixed text that was translated for
// display, so that saving an untouched form does not change what is stored.
func Original(s string) string {
	if o, ok := originals[s]; ok {
		return o
	}
	return s
}

// A single word may be a status, a type or a name that programs compare, so only
// texts with a space are looked up at the API output.
func isText(s string) bool { return strings.Contains(s, " ") }

const (
	maxText  = 64 << 10
	maxDepth = 6
	maxCache = 4096
	maxKey   = 2 << 10
	// ModelMark starts the messages written by the review model. The database
	// queries and the web interface look for it, so it is never translated.
	ModelMark = "[model] "
)

var (
	cacheMu sync.Mutex
	cache   = map[string]string{}
)

// Translate puts a finished text in the current language.
func Translate(s string) string { return To(Current(), s) }

// To puts a finished text in l. Unknown text is returned unchanged.
func To(l Lang, s string) string {
	if l != Pt || len(s) > maxText || !isText(s) {
		return s
	}
	if len(s) > maxKey {
		return translate(s, 0)
	}
	cacheMu.Lock()
	v, ok := cache[s]
	cacheMu.Unlock()
	if ok {
		return v
	}
	v = translate(s, 0)
	cacheMu.Lock()
	if len(cache) >= maxCache {
		cache = map[string]string{}
	}
	cache[s] = v
	cacheMu.Unlock()
	return v
}

func translate(s string, depth int) string {
	if depth > maxDepth {
		return s
	}
	if out, ok := catalog[s]; ok {
		return out
	}
	if rest, ok := strings.CutPrefix(s, ModelMark); ok {
		return ModelMark + translate(rest, depth+1)
	}
	if strings.Contains(s, runSummaryMark) {
		return runSummary(s, depth)
	}
	for i := range templates {
		t := &templates[i]
		if (depth == 0 && !t.whole) || !strings.HasPrefix(s, t.head) || !strings.Contains(s, t.literal) {
			continue
		}
		if m := t.re.FindStringSubmatch(s); m != nil {
			args := m[1:]
			for j, a := range args {
				args[j] = translate(a, depth+1)
			}
			return fill(t.out, args)
		}
	}
	for _, p := range prefixes {
		if depth == 0 && inDocument(p.text) {
			continue
		}
		if rest, ok := strings.CutPrefix(s, p.text); ok {
			return p.out + translate(rest, depth+1)
		}
	}
	return s
}

// fill puts already formatted arguments in the verbs of a translated format.
func fill(format string, args []string) string {
	var b strings.Builder
	last, next := 0, 0
	for _, m := range verbRe.FindAllStringSubmatchIndex(format, -1) {
		b.WriteString(format[last:m[0]])
		last = m[1]
		if format[m[4]:m[5]] == "%" {
			b.WriteByte('%')
			continue
		}
		i := next
		if m[2] >= 0 {
			n, _ := strconv.Atoi(format[m[2]:m[3]])
			i = n - 1
		}
		next = i + 1
		if i >= 0 && i < len(args) {
			b.WriteString(args[i])
		}
	}
	b.WriteString(format[last:])
	return b.String()
}

// runSummaryMark is in the summary that an agent run leaves when it ends without
// a text of its own (agent/terminalreason.go): several lines, one per item.
const runSummaryMark = "- **Final state**: `"

func runSummary(s string, depth int) string {
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		if out := translate(line, depth+1); out != line {
			lines[i] = out
			continue
		}
		text := strings.TrimSuffix(line, "\n")
		lines[i] = translate(text, depth+1) + line[len(text):]
	}
	return strings.Join(lines, "")
}

// Error translates an error message. Errors gain context as they go up
// ("open store: ..."), so its parts are also tried one by one.
func Error(l Lang, s string) string {
	if out := To(l, s); out != s || l != Pt {
		return out
	}
	parts := strings.Split(s, ": ")
	for i, p := range parts {
		parts[i] = To(l, p)
	}
	return strings.Join(parts, ": ")
}

// JSON translates the string values of an encoded JSON document. Object keys
// and everything else keep their exact bytes.
func JSON(l Lang, doc []byte) []byte {
	if l != Pt {
		return doc
	}
	var out []byte // stays nil until something changes
	last := 0
	for i := 0; i < len(doc); i++ {
		if doc[i] != '"' {
			continue
		}
		start, spaced := i, false
		for i++; i < len(doc) && doc[i] != '"'; i++ {
			if doc[i] == '\\' {
				i++
			} else if doc[i] == ' ' {
				spaced = true
			}
		}
		if i >= len(doc) {
			break
		}
		end := i + 1
		if !spaced || end-start > 2*maxText {
			continue
		}
		next := end
		for next < len(doc) && (doc[next] == ' ' || doc[next] == '\n' || doc[next] == '\t' || doc[next] == '\r') {
			next++
		}
		if next < len(doc) && doc[next] == ':' {
			continue // object key
		}
		var s string
		if json.Unmarshal(doc[start:end], &s) != nil {
			continue
		}
		t := To(l, s)
		if t == s {
			continue
		}
		enc, err := json.Marshal(t)
		if err != nil {
			continue
		}
		out = append(append(out, doc[last:start]...), enc...)
		last = end
	}
	if out == nil {
		return doc
	}
	return append(out, doc[last:]...)
}
