package traffic

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type taskKey struct{}

func as(task int64) context.Context { return context.WithValue(context.Background(), taskKey{}, task) }

// startRecorder runs the real proxy; the scope is the task put in the context by as (task 9 is linked to 7).
func startRecorder(t *testing.T) *Traffic {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	tr, err := Open(t.TempDir(), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tr.Close() })
	go func() { _ = tr.Start() }()
	for i := 0; ; i++ {
		c, err := net.Dial("tcp", addr)
		if err == nil {
			c.Close()
			break
		}
		if i > 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	tr.SetScope(func(ctx context.Context) ([]int64, bool, error) {
		switch task, _ := ctx.Value(taskKey{}).(int64); task {
		case 0:
			return nil, true, nil
		case 9:
			return []int64{7, 9}, false, nil
		case 13:
			return nil, false, errors.New("database is down")
		default:
			return []int64{task}, false, nil
		}
	})
	return tr
}

func visit(t *testing.T, proxy, target string) {
	t.Helper()
	p, err := url.Parse(proxy)
	if err != nil {
		t.Fatal(err)
	}
	c := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(p), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	defer c.CloseIdleConnections()
	for range 2 { // the second one reuses the connection
		res, err := c.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
}

func TestEachTaskReadsItsOwnTraffic(t *testing.T) {
	tr := startRecorder(t)
	big := strings.Repeat("x", maxInlineBody+1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "secret of "+r.URL.Path+big) })
	plain, secure := httptest.NewServer(h), httptest.NewTLSServer(h)
	defer plain.Close()
	defer secure.Close()

	seven, err := tr.ProxyAddrFor(7)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := tr.ProxyAddrFor(7); again != seven {
		t.Fatalf("the address of the task changed: %s, %s", seven, again)
	}
	eight, _ := tr.ProxyAddrFor(8)
	for _, site := range []*httptest.Server{plain, secure} {
		visit(t, seven, site.URL+"/of-7")
		visit(t, eight, site.URL+"/of-8")
		visit(t, tr.ProxyAddr(), site.URL+"/of-nobody")
	}

	tools := map[string]func(ctx context.Context, in any) string{}
	for _, tool := range tr.Tools() {
		tools[tool.Name()] = func(ctx context.Context, in any) string {
			raw, _ := json.Marshal(in)
			res, err := tool.Call(ctx, raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			for _, b := range res.Content {
				out.WriteString(b.Text)
			}
			return out.String()
		}
	}
	ids := map[string]string{} // path → one exchange
	for task, want := range map[int64]map[string]int{0: {"/of-7": 4, "/of-8": 4, "/of-nobody": 4}, 7: {"/of-7": 4}, 8: {"/of-8": 4}, 9: {"/of-7": 4}, 10: {}} {
		for _, filter := range []map[string]any{{}, {"body_contains": "secret"}, {"contains": "of-"}} {
			got := map[string]int{}
			for page := 0; ; page++ {
				in := map[string]any{"host": "127.0.0.1", "limit": 10, "page": page}
				for k, v := range filter {
					in[k] = v
				}
				var rows []struct{ ID, URL string }
				if json.Unmarshal([]byte(tools["traffic_search"](as(task), in)), &rows) != nil {
					break
				}
				for _, r := range rows {
					u, _ := url.Parse(r.URL)
					got[u.Path]++
					ids[u.Path] = r.ID
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("task %d with %v found %v, want %v", task, filter, got, want)
			}
		}
	}

	// Knowing the id or the hash of something from another task is not enough.
	blob := func(id string) string {
		var hash string
		if err := tr.db.QueryRow(`SELECT resp_blob FROM exchange_bodies WHERE id=?`, id).Scan(&hash); err != nil || hash == "" {
			t.Fatalf("no blob for %s: %v", id, err)
		}
		return hash
	}
	for _, x := range []struct {
		task int64
		path string
		read bool
	}{{7, "/of-7", true}, {7, "/of-8", false}, {7, "/of-nobody", false}, {8, "/of-7", false}, {9, "/of-7", true}, {10, "/of-7", false}, {13, "/of-7", false}, {0, "/of-8", true}} {
		id := ids[x.path]
		if got := strings.Contains(tools["traffic_get"](as(x.task), map[string]any{"id": id}), "secret of"); got != x.read {
			t.Errorf("task %d reads %s = %v", x.task, x.path, got)
		}
		if got := strings.Contains(tools["traffic_blob"](as(x.task), map[string]any{"hash": blob(id)}), "secret of"); got != x.read {
			t.Errorf("task %d reads the body of %s = %v", x.task, x.path, got)
		}
		err := tr.ReadEvidence(as(x.task), []string{id}, func(EvidenceExchange) error { return nil })
		if (err == nil) != x.read {
			t.Errorf("task %d uses %s as evidence: %v", x.task, x.path, err)
		}
	}
	if out := tools["traffic_search"](as(13), map[string]any{"host": "127.0.0.1"}); strings.Contains(out, "of-") {
		t.Errorf("found without knowing what the task may read: %s", out)
	}

	// The owner goes along with an archive.
	dir := t.TempDir()
	if n, err := tr.ExportHosts([]string{"127.0.0.1"}, dir); err != nil || n != 12 {
		t.Fatal(n, err)
	}
	other, err := Open(t.TempDir(), ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.ImportArchive(dir); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := other.db.QueryRow(`SELECT count(*) FROM exchanges WHERE task_id=7`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("restored for the task = %d, %v", n, err)
	}
}

// The network of a task closes the ports of the recorders, so all of them must be known from the start.
func TestTaskAddresses(t *testing.T) {
	tr := startRecorder(t)
	ports := tr.Ports()
	if len(ports) != 2 {
		t.Skip("this system only has 127.0.0.1")
	}
	seen := map[string]bool{}
	for task := int64(1); task <= 300; task++ {
		addr, err := tr.ProxyAddrFor(task)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(addr)
		if u.Port() != fmt.Sprint(ports[1]) || seen[u.Hostname()] {
			t.Fatalf("task %d has %s", task, addr)
		}
		seen[u.Hostname()] = true
	}
	last, _ := tr.ProxyAddrFor(300)
	tr.Close()
	if c, err := net.Dial("tcp", strings.TrimPrefix(last, "http://")); err == nil {
		c.Close()
		t.Fatal("it is still open after closing the recorder")
	}
	if _, err := tr.ProxyAddrFor(301); err == nil {
		t.Fatal("a closed recorder opened another address")
	}
}
