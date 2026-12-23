package notify

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// This file locks the **limits** of the generic Webhook template.
//
// It is the only place in the package where a string from the user is evaluated as code, so what it
// can and cannot do must be explicit and pinned by tests. Otherwise a method added to the template
// context or a readFile in the FuncMap would silently widen it, in a diff that looks like a harmless
// small function.

// TestTemplateContextHasNoMethods is the most important one.
//
// text/template calls exported methods ({{.Foo}} reads a field or calls a method). If the context can
// reach **any** type with exported methods, those are exposed to whoever writes the template. The
// context here is pure data on purpose (exported fields only, no methods).
//
// If this fails, someone added a method to webhookTemplateData / webhookItem. Before allowing it,
// think about whether a template could use it to read something that should not be exposed.
func TestTemplateContextHasNoMethods(t *testing.T) {
	for _, v := range []any{webhookTemplateData{}, webhookItem{}} {
		typ := reflect.TypeOf(v)
		if n := typ.NumMethod(); n != 0 {
			var names []string
			for i := 0; i < n; i++ {
				names = append(names, typ.Method(i).Name)
			}
			t.Fatalf("%s exposes %d methods (%s): text/template can call them, "+
				"which gives the author of a template what those methods can do", typ.Name(), n, strings.Join(names, ", "))
		}
	}
}

// TestTemplateFuncsAreMinimal locks the set of functions exposed to templates.
//
// Every function in the FuncMap is one more capability. There are only json / jsons, which serialize
// values to JSON fragments: no file reads, no requests, no commands.
func TestTemplateFuncsAreMinimal(t *testing.T) {
	var got []string
	for name := range webhookTemplateFuncs {
		got = append(got, name)
	}
	sort.Strings(got)
	want := []string{"json", "jsons"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the template functions changed: got %v, want %v. Before adding one, make sure it does not widen what a template can do "+
			"(no file access, no network requests, no commands)", got, want)
	}
}

// TestTemplateCannotReachUnknownData covers access outside the context: reaching for something that
// does not exist must fail instead of printing anything, and the error must not reveal internal data.
func TestTemplateCannotReachUnknownData(t *testing.T) {
	_, err := renderWebhookBody(`{"x": {{.Environment}}, "y": {{.Env}}}`, singleMsg())
	if err == nil {
		t.Fatal("a field that does not exist must be an error")
	}
	// The error must not contain real content of the context (finding title/summary).
	for _, leak := range []string{"SQL injection", "parameter id"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the template error leaks the message content %q: %v", leak, err)
		}
	}
}

// TestTemplateRenderFailsPermanently: a wrong template is a config error that a retry will not fix.
// If it were retryable, a bad template would waste three rounds of backoff on every delivery.
func TestTemplateRenderFailsPermanently(t *testing.T) {
	cfg := map[string]any{
		"url":           "https://example.com/hook",
		"body_template": `{{.Items.`,
	}
	if err := (webhookChannel{}).Validate(cfg); err == nil {
		t.Fatal("a template syntax error must be blocked when saving")
	}
	// Even when delivery bypasses validation, it must be a permanent failure and not be retried.
	_, err := (webhookChannel{}).Send(context.Background(), cfg, singleMsg())
	if err == nil || !IsPermanent(err) {
		t.Fatalf("a bad template must be permanent, got %v", err)
	}
}

// TestTemplateCanOnlyProduceJSON covers the rule "the rendered template must be valid JSON".
// It also stops uses such as generating plain text to trigger another protocol.
func TestTemplateCanOnlyProduceJSON(t *testing.T) {
	// A valid template passes.
	ok := map[string]any{"url": "https://example.com/hook", "body_template": `{"t":{{json .Title}}}`}
	if err := (webhookChannel{}).Validate(ok); err != nil {
		t.Fatalf("a valid template must pass validation: %v", err)
	}
	// Anything that does not render to JSON must be refused (not sent as is).
	bad := map[string]any{"url": "http://127.0.0.1:1/hook", "body_template": `not json {{.Count}}`}
	_, err := (webhookChannel{}).Send(context.Background(), bad, singleMsg())
	if err == nil || !IsPermanent(err) {
		t.Fatalf("a non-JSON rendering must be permanent, got %v", err)
	}
	if !strings.Contains(err.Error(), "valid JSON") {
		t.Errorf("the error must say that the problem is JSON, got %v", err)
	}
}
