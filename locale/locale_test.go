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

// Every format must take the same arguments in all languages.
func TestCatalogFormats(t *testing.T) {
	index := regexp.MustCompile(`\[\d+\]`)
	for src, e := range catalog {
		want := verbRe.FindAllString(src, -1)
		for i, out := range e {
			if strings.TrimSpace(out) == "" {
				t.Errorf("%q: empty translation %d", src, i)
			}
			got := verbRe.FindAllString(out, -1)
			if len(got) != len(want) {
				t.Errorf("%q: %d verbs, translation %q has %d", src, len(want), out, len(got))
				continue
			}
			if !strings.Contains(out, "%[") {
				for j := range got {
					if index.ReplaceAllString(got[j], "") != want[j] {
						t.Errorf("%q: verb %d differs in %q", src, j, out)
					}
				}
			}
			if strings.Count(src, "\n") != strings.Count(out, "\n") {
				t.Errorf("%q: line breaks differ in %q", src, out)
			}
			for _, r := range strings.NewReplacer("意图 ...", "", "提示 ...", "").Replace(out) {
				if unicode.Is(unicode.Han, r) {
					t.Errorf("%q: Chinese left in %q", src, out)
					break
				}
			}
		}
	}
}

func TestTranslate(t *testing.T) {
	use(t, Pt)
	for in, want := range map[string]string{
		"漏洞不存在":                   "Finding não encontrado",
		"保存失败: dial tcp: refused": "Não foi possível salvar: dial tcp: refused",
		"拦截规则 [rm -rf] 禁止执行此工具":   "A regra [rm -rf] proíbe esta tool",
		"[模型] 实际操作：lê o arquivo；成功后的后果：nada muda；命中规则：A2": "[模型] Ação: lê o arquivo; resultado se funcionar: nada muda; regra: A2",
		"[config] skill 目录: /x": "[config] Pasta de skills: /x",
		"SQL injection":         "SQL injection",
		"用户自己写的一段中文内容，不在目录里": "用户自己写的一段中文内容，不在目录里",
	} {
		if got := Translate(in); got != want {
			t.Errorf("Translate(%q) = %q, want %q", in, got, want)
		}
	}
}

// Arguments change places when the translated format numbers them.
func TestTranslateReorders(t *testing.T) {
	use(t, En)
	const src = "**近 %d 分钟新增 %d 个漏洞**"
	const want = "**7 new findings in the last 5 minutes**"
	if got := Translate(fmt.Sprintf(src, 5, 7)); got != want {
		t.Errorf("Translate = %q", got)
	}
	if got := fmt.Sprintf(T(src), 5, 7); got != want {
		t.Errorf("T = %q", got)
	}
}

func TestSourceLanguageKeepsText(t *testing.T) {
	use(t, Source)
	doc := []byte(`{"error":"漏洞不存在"}`)
	if got := JSON(Current(), doc); string(got) != string(doc) {
		t.Errorf("JSON changed to %s", got)
	}
	if T("漏洞不存在") != "漏洞不存在" || OutputDirective() != "" {
		t.Error("the source language must not change anything")
	}
}

func TestJSONKeepsKeysAndUnknownText(t *testing.T) {
	in := map[string]any{"漏洞不存在": "漏洞不存在", "list": []any{"漏洞不存在", 1.5, nil, `a"漏洞"\`}, "html": "<b>&"}
	doc, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(JSON(En, doc), &got); err != nil {
		t.Fatal(err)
	}
	list := got["list"].([]any)
	if got["漏洞不存在"] != "Finding not found" || list[0] != "Finding not found" || list[1] != 1.5 || list[3] != `a"漏洞"\` || got["html"] != "<b>&" {
		t.Errorf("got %#v", got)
	}
}

func TestErrorTranslatesParts(t *testing.T) {
	if got := Error(En, "load finding: 漏洞不存在"); got != "load finding: Finding not found" {
		t.Errorf("got %q", got)
	}
}

func TestOriginalUndoesDisplay(t *testing.T) {
	const src = "[内置] 磁盘格式化 mkfs"
	if _, ok := catalog[src]; !ok {
		t.Skip("rule renamed upstream")
	}
	if got := Original(To(Pt, src)); got != src {
		t.Errorf("got %q", got)
	}
	if got := Original("minha regra"); got != "minha regra" {
		t.Errorf("got %q", got)
	}
}
