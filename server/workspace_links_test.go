package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The commands of an agent control the folder of its task and may leave links there. The file manager
// must not follow them to the files of the server, and must keep working for ordinary files.
func TestWorkspaceDoesNotFollowLinksOutOfATask(t *testing.T) {
	dir := t.TempDir()
	s := &Server{m: &Manager{dir: dir}}
	for name, body := range map[string]string{"jwt.key": "secret", "tasks/8/a.txt": "secret", "tasks/7/ok/a.txt": "fine"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"key": "../../jwt.key", "up": "../..", "uploads": "../8", "abs": dir} {
		if err := os.Symlink(target, filepath.Join(dir, "tasks/7", link)); err != nil {
			t.Skip("links are not available:", err)
		}
	}
	get := func(h http.HandlerFunc, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/?path="+path, nil))
		return w
	}
	post := func(h http.HandlerFunc, body string) int {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return w.Code
	}
	upload := func(h http.HandlerFunc, query string) *httptest.ResponseRecorder {
		var b bytes.Buffer
		form := multipart.NewWriter(&b)
		part, _ := form.CreateFormFile("file", "a.txt")
		_, _ = part.Write([]byte("uploaded"))
		form.Close()
		r := httptest.NewRequest("POST", "/?"+query, &b)
		r.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}

	for _, p := range []string{"tasks/7/key", "tasks/7/up/jwt.key", "tasks/7/abs/jwt.key", "tasks/7/uploads/a.txt"} {
		for name, h := range map[string]http.HandlerFunc{"read": s.wsRead, "download": s.wsDownload} {
			if w := get(h, p); w.Code == 200 || strings.Contains(w.Body.String(), "secret") {
				t.Errorf("%s %s = %d %s", name, p, w.Code, w.Body)
			}
		}
		if code := post(s.wsWrite, `{"path":"`+p+`","content":"x"}`); code == 200 {
			t.Errorf("write %s was accepted", p)
		}
	}
	get(s.wsDelete, "tasks/7/up/tasks/8")
	if w := upload(s.wsUpload, "path=tasks/7/uploads"); w.Code == 200 {
		t.Errorf("upload through a link was accepted")
	}
	if w := upload(s.chatUpload, "scope=session&id=x"); w.Code != 200 || !strings.Contains(w.Body.String(), `"uploads/a.txt"`) {
		t.Errorf("chat upload = %d %s", w.Code, w.Body)
	}
	if w := upload(s.chatUpload, "scope=session&id=x"); w.Code != 200 || !strings.Contains(w.Body.String(), `"uploads/a-1.txt"`) {
		t.Errorf("repeated chat upload = %d %s", w.Code, w.Body)
	}
	for _, name := range []string{"jwt.key", "tasks/8/a.txt"} {
		if raw, _ := os.ReadFile(filepath.Join(dir, name)); string(raw) != "secret" {
			t.Errorf("%s changed to %q", name, raw)
		}
	}

	if w := get(s.wsRead, "/tasks/7/ok/a.txt"); w.Code != 200 || !strings.Contains(w.Body.String(), "fine") {
		t.Errorf("read = %d %s", w.Code, w.Body)
	}
	if w := get(s.wsDownload, "tasks/7/ok/a.txt"); w.Code != 200 || w.Body.String() != "fine" {
		t.Errorf("download = %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"", "tasks", "tasks/7", "tasks/7/ok"} {
		if w := get(s.wsList, p); w.Code != 200 || !strings.Contains(w.Body.String(), `"path":"`+p) {
			t.Errorf("list %q = %d %s", p, w.Code, w.Body)
		}
	}
	if code := post(s.wsWrite, `{"path":"tasks/7/new/b.txt","content":"x"}`); code != 200 {
		t.Errorf("write = %d", code)
	}
	if code := post(s.wsMkdir, `{"path":"tasks/7/folder"}`); code != 200 {
		t.Errorf("mkdir = %d", code)
	}
	if w := upload(s.wsUpload, "path=tasks/7"); w.Code != 200 || !strings.Contains(w.Body.String(), "1") {
		t.Errorf("upload = %d %s", w.Code, w.Body)
	}
	if w := get(s.wsDelete, "tasks/7/key"); w.Code != 200 { // removes the link, not its target
		t.Errorf("delete link = %d %s", w.Code, w.Body)
	}
	if w := get(s.wsDelete, "tasks/7"); w.Code != 200 {
		t.Errorf("delete = %d %s", w.Code, w.Body)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "jwt.key")); string(raw) != "secret" {
		t.Error("deleting a task reached the key")
	}
}
