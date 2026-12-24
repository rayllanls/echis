package server

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/traffic"
)

// Two tasks against the same target: an assistant finds only what its own task recorded.
func TestTaskFindsOnlyItsTraffic(t *testing.T) {
	s, c := newAssistantTest(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	tr, err := traffic.Open(filepath.Join(s.m.dir, "traffic"), addr)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = tr.Start() }()
	for i := 0; i < 100; i++ {
		if conn, err := net.Dial("tcp", addr); err == nil {
			conn.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopTasks(s) // the ones restored from other tests read the recorder replaced here
	s.m.traffic, s.m.trafficOn = tr, true
	tr.SetScope(s.m.trafficScope)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	defer site.Close()

	newTask := func() string {
		guide := c.ok("create_task", map[string]any{"description": "lab", "goal": "look", "targets": []string{site.URL}})
		first, _, _ := strings.Cut(guide, "\n")
		id := strings.TrimPrefix(first, assistantTaskArg+": ")
		t.Cleanup(func() {
			s.engine.StopTask(id)
			_, _ = s.m.pg.Exec(`DELETE FROM tasks WHERE id=$1`, mustTaskID(t, id))
		})
		return id
	}
	first, second := newTask(), newTask()
	c.ok("Bash", map[string]any{assistantTaskArg: first, "command": "curl -sS " + site.URL + "/login?password=first"})
	c.ok("WebFetch", map[string]any{assistantTaskArg: second, "url": site.URL + "/second"})
	search := func(id string) string {
		out, _ := c.call("traffic_search", map[string]any{assistantTaskArg: id, "host": site.URL, "limit": 10})
		return out
	}
	if out := search(first); !strings.Contains(out, "password=first") || strings.Contains(out, "/second") {
		t.Errorf("first task: %s", out)
	}
	if out := search(second); strings.Contains(out, "password=first") || !strings.Contains(out, "/second") {
		t.Errorf("second task: %s", out)
	}

	// The browser records as the task too, without changing its saved settings.
	saved := &db.MCPServer{Name: "browser", Args: encodeJSON([]string{"--headless", "--proxy-server", s.m.ProxyAddr()})}
	own := decodeStrSlice(s.m.recordAs(mustTaskID(t, first), saved).Args)
	if want := s.m.TaskProxyAddr(mustTaskID(t, first)); own[2] != want || want == s.m.ProxyAddr() || decodeStrSlice(saved.Args)[2] != s.m.ProxyAddr() {
		t.Errorf("browser of the task: %v, saved: %s", own, saved.Args)
	}
	s.m.trafficOn = false
	if s.m.TaskProxyAddr(mustTaskID(t, first)) != "" {
		t.Error("a task uses the recorder while it is off")
	}
}
