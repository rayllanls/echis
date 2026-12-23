package locale

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

func use(t *testing.T, l Lang) {
	t.Helper()
	old := Current()
	Set(l)
	t.Cleanup(func() { Set(old) })
}

// Every format must take the same arguments in both languages.
func TestCatalogFormats(t *testing.T) {
	index := regexp.MustCompile(`\[\d+\]`)
	for src, out := range catalog {
		if strings.TrimSpace(out) == "" {
			t.Errorf("%q: empty translation", src)
		}
		for _, r := range src + out {
			if unicode.Is(unicode.Han, r) {
				t.Errorf("%q: Chinese in the catalog", src)
				break
			}
		}
		if strings.Count(src, "\n") != strings.Count(out, "\n") {
			t.Errorf("%q: line breaks differ in %q", src, out)
		}
		want, got := verbRe.FindAllString(src, -1), verbRe.FindAllString(out, -1)
		if len(got) != len(want) {
			t.Errorf("%q: %d verbs, translation %q has %d", src, len(want), out, len(got))
			continue
		}
		if !strings.Contains(src+out, "%[") {
			for j := range got {
				if index.ReplaceAllString(got[j], "") != want[j] {
					t.Errorf("%q: verb %d differs in %q", src, j, out)
				}
			}
		}
	}
}

func TestTranslate(t *testing.T) {
	use(t, Pt)
	for in, want := range map[string]string{
		"Finding not found":                 "Finding não encontrado",
		"Could not save: dial tcp: refused": "Não foi possível salvar: dial tcp: refused",
		"[model] Action: lê o arquivo; result if it works: nada muda; rule: A2": "[model] Ação: lê o arquivo; resultado se funcionar: nada muda; regra: A2",
		// Words that programs compare, and text written by a person.
		"Open": "Open", "asset": "asset", "Critical": "Critical",
		"SQL injection":                          "SQL injection",
		"## Summary\n\nWritten by a person.\n\n": "## Summary\n\nWritten by a person.\n\n",
		"A text that is not in the catalog":      "A text that is not in the catalog",
	} {
		if got := Translate(in); got != want {
			t.Errorf("Translate(%q) = %q, want %q", in, got, want)
		}
	}
	if got := T("Open"); got != "Pendente" {
		t.Errorf("T(Open) = %q", got)
	}
}

// Arguments change places when a format numbers them.
func TestReorderedArguments(t *testing.T) {
	const src = "**%[2]d new findings in the last %[1]d minutes**"
	use(t, En)
	if got := fmt.Sprintf(T(src), 5, 7); got != "**7 new findings in the last 5 minutes**" {
		t.Errorf("en = %q", got)
	}
	Set(Pt)
	if _, ok := catalog[src]; !ok {
		t.Fatal("format not in the catalog")
	}
	if got := fmt.Sprintf(T(src), 5, 7); !strings.Contains(got, "7 ") || strings.Index(got, "7") > strings.Index(got, "5") {
		t.Errorf("pt = %q", got)
	}
}

func TestEnglishKeepsText(t *testing.T) {
	use(t, En)
	doc := []byte(`{"error":"Finding not found"}`)
	if got := JSON(Current(), doc); string(got) != string(doc) {
		t.Errorf("JSON changed to %s", got)
	}
	if T("Finding not found") != "Finding not found" || OutputDirective() != "" || JudgeDirective() != "" {
		t.Error("English must not change anything")
	}
}

func TestJSONKeepsKeysAndUnknownText(t *testing.T) {
	in := map[string]any{"Finding not found": "Finding not found", "list": []any{"Finding not found", 1.5, nil, `a "finding" \`}, "html": "<b> &"}
	doc, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(JSON(Pt, doc), &got); err != nil {
		t.Fatal(err)
	}
	list := got["list"].([]any)
	if got["Finding not found"] != "Finding não encontrado" || list[0] != "Finding não encontrado" || list[1] != 1.5 || list[3] != `a "finding" \` || got["html"] != "<b> &" {
		t.Errorf("got %#v", got)
	}
}

func TestErrorTranslatesParts(t *testing.T) {
	if got := Error(Pt, "load finding: Finding not found"); got != "load finding: Finding não encontrado" {
		t.Errorf("got %q", got)
	}
}

func TestOriginalUndoesDisplay(t *testing.T) {
	const src = "[Built-in] Disk format mkfs"
	n := 0
	for k := range catalog {
		if strings.HasPrefix(k, "[") && !verbRe.MatchString(k) {
			n++
			if got := Original(To(Pt, k)); got != k {
				t.Errorf("got %q, want %q", got, k)
			}
		}
	}
	if n == 0 {
		t.Fatal("no built-in rules in the catalog, such as", src)
	}
	if got := Original("minha regra"); got != "minha regra" {
		t.Errorf("got %q", got)
	}
}
