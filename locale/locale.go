// Package locale puts the texts of the server in the language chosen in the web
// interface. The source strings stay in Chinese, as in ARTEX, which keeps
// upstream merges simple; catalog.json maps each one to English and Portuguese.
//
// Two ways to use it:
//   - T wraps a source string (or format) where a document is built: reports and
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
	"unicode"
)

// Lang is a supported output language. The zero value keeps the source text.
type Lang string

const (
	Source Lang = ""
	En     Lang = "en"
	Pt     Lang = "pt"
)

// Parse accepts only the supported languages.
func Parse(s string) (Lang, bool) {
	switch Lang(s) {
	case En, Pt:
		return Lang(s), true
	}
	return Source, false
}

var current atomic.Value

// Current is the language of the installation. There is a single admin, so one
// value serves the API, the agents, the reports and the notifications.
func Current() Lang {
	l, _ := current.Load().(Lang)
	return l
}

// Set changes the current language.
func Set(l Lang) { current.Store(l) }

//go:embed catalog.json
var catalogJSON []byte

type entry [2]string // en, pt

func (e entry) in(l Lang) string {
	if l == Pt {
		return e[1]
	}
	return e[0]
}

type template struct {
	re      *regexp.Regexp
	literal string // longest fixed part, checked before the regexp
	weight  int    // how distinctive the fixed parts are
	out     entry
}

type prefix struct {
	text string
	out  entry
}

var (
	catalog   map[string]entry
	originals = map[string]string{}
	templates []template
	prefixes  []prefix
)

var verbRe = regexp.MustCompile(`%(?:\[(\d+)\])?[-+# 0]*\d*(?:\.\d+)?([a-zA-Z%])`)

// A template with less fixed text than this is too generic to be
// recognized in a whole text; it is only used for parts of another template.
const minWeight = 4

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
		e := catalog[k]
		if verbRe.MatchString(k) {
			templates = append(templates, compile(k, e))
			continue
		}
		if s := strings.TrimSpace(k); strings.HasSuffix(s, ":") || strings.HasSuffix(s, "：") {
			prefixes = append(prefixes, prefix{k, e})
		}
		for _, v := range e {
			if _, dup := originals[v]; !dup {
				originals[v] = k
			}
		}
	}
	sort.SliceStable(templates, func(i, j int) bool { return templates[i].weight > templates[j].weight })
	sort.SliceStable(prefixes, func(i, j int) bool { return len(prefixes[i].text) > len(prefixes[j].text) })
}

func compile(format string, out entry) template {
	var re strings.Builder
	re.WriteString(`(?s)\A`)
	t := template{out: out}
	fixed := func(s string) {
		re.WriteString(regexp.QuoteMeta(s))
		if len(s) > len(t.literal) {
			t.literal = s
		}
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.weight++
			}
		}
	}
	letters, last := 0, 0
	for _, r := range verbRe.ReplaceAllString(format, "") {
		if r < unicode.MaxASCII && unicode.IsLetter(r) {
			letters++
		}
	}
	t.weight = letters / 3 // a Chinese character says about as much as three letters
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
	return t
}

// T returns the translation of a catalog string in the current language. With a
// format, the result is the format to use, with the same arguments.
func T(source string) string {
	l := Current()
	if l == Source {
		return source
	}
	if e, ok := catalog[source]; ok {
		return e.in(l)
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

func hasSource(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || r == '、' {
			return true
		}
	}
	return false
}

const (
	maxText  = 64 << 10
	maxDepth = 6
	maxCache = 4096
	maxKey   = 2 << 10
	// ModelMark starts the messages written by the review model. The database
	// queries and the web interface look for it, so it is never translated.
	ModelMark = "[模型] "
)

type cacheKey struct {
	lang Lang
	text string
}

var (
	cacheMu sync.Mutex
	cache   = map[cacheKey]string{}
)

// Translate puts a finished text in the current language.
func Translate(s string) string { return To(Current(), s) }

// To puts a finished text in l. Unknown text is returned unchanged.
func To(l Lang, s string) string {
	if l == Source || len(s) > maxText || !hasSource(s) {
		return s
	}
	if len(s) > maxKey {
		return translate(l, s, 0)
	}
	k := cacheKey{l, s}
	cacheMu.Lock()
	v, ok := cache[k]
	cacheMu.Unlock()
	if ok {
		return v
	}
	v = translate(l, s, 0)
	cacheMu.Lock()
	if len(cache) >= maxCache {
		cache = map[cacheKey]string{}
	}
	cache[k] = v
	cacheMu.Unlock()
	return v
}

func translate(l Lang, s string, depth int) string {
	if depth > maxDepth || !hasSource(s) {
		return s
	}
	if e, ok := catalog[s]; ok {
		return e.in(l)
	}
	if rest, ok := strings.CutPrefix(s, ModelMark); ok {
		return ModelMark + translate(l, rest, depth+1)
	}
	if strings.Contains(s, runSummaryMark) {
		return runSummary(l, s, depth)
	}
	for i := range templates {
		t := &templates[i]
		if (depth == 0 && t.weight < minWeight) || !strings.Contains(s, t.literal) {
			continue
		}
		if m := t.re.FindStringSubmatch(s); m != nil {
			args := m[1:]
			for j, a := range args {
				args[j] = translate(l, a, depth+1)
			}
			return fill(t.out.in(l), args)
		}
	}
	for _, p := range prefixes {
		if rest, ok := strings.CutPrefix(s, p.text); ok {
			return p.out.in(l) + translate(l, rest, depth+1)
		}
	}
	if depth > 0 && !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return strings.ReplaceAll(s, "、", ", ") // a list of names inside a message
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
const runSummaryMark = "- **终态**: `"

func runSummary(l Lang, s string, depth int) string {
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		if out := translate(l, line, depth+1); out != line {
			lines[i] = out
			continue
		}
		text := strings.TrimSuffix(line, "\n")
		lines[i] = translate(l, text, depth+1) + line[len(text):]
	}
	return strings.Join(lines, "")
}

// Error translates an error message. Errors gain context as they go up
// ("open store: ..."), so its parts are also tried one by one.
func Error(l Lang, s string) string {
	if out := To(l, s); out != s || l == Source || !hasSource(s) {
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
	if l == Source || !hasSource(string(doc)) {
		return doc
	}
	var out []byte // stays nil until something changes
	last := 0
	for i := 0; i < len(doc); i++ {
		if doc[i] != '"' {
			continue
		}
		start := i
		plain := true
		for i++; i < len(doc) && doc[i] != '"'; i++ {
			if doc[i] == '\\' {
				i++
			} else if doc[i] >= 0x80 {
				plain = false
			}
		}
		if i >= len(doc) {
			break
		}
		end := i + 1
		if plain {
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
