package traffic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

// Every task records through its own address, so each exchange is known to belong to it whatever program
// made the request: browsers, for example, ignore a user and password in the address of a proxy.

// Each task has its own IP, all on one port. The network of a task with an allowlist may lead to the open
// ports of this machine, and the recorder of another task would be a way out of the allowlist. With a
// single port, known from the start, that network can close it (see Ports).
func taskIP(n int) string { return fmt.Sprintf("127.77.%d.%d", n>>8, n&255) }

type taskProxies struct {
	mu     sync.Mutex
	port   int          // 0 where the machine only has 127.0.0.1 (macOS), which has no isolated network either
	first  net.Listener // holds the port, and serves nobody
	open   map[int64]net.Listener
	closed bool
	owner  sync.Map // address of a connection to the recorder → task
}

func (t *Traffic) reserveTaskPort() {
	l, err := net.Listen("tcp", taskIP(1)+":0")
	if err != nil {
		return
	}
	t.tasks.first, t.tasks.port = l, l.Addr().(*net.TCPAddr).Port
}

// Ports are the ports where recorders listen. The commands of a task must not reach them on their own.
func (t *Traffic) Ports() []int {
	var out []int
	if _, port, err := net.SplitHostPort(t.addr); err == nil {
		if n, err := strconv.Atoi(port); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	if t.tasks.port != 0 {
		out = append(out, t.tasks.port)
	}
	return out
}

// ProxyAddrFor is the address of the recorder for the commands of one task.
func (t *Traffic) ProxyAddrFor(task int64) (string, error) {
	if task <= 0 {
		return t.ProxyAddr(), nil
	}
	p := &t.tasks
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return "", errors.New("the traffic recorder is closed")
	}
	l := p.open[task]
	if l == nil {
		addr, n := "127.0.0.1:0", len(p.open)+2
		if p.port != 0 {
			if n >= 1<<16-1 {
				return "", errors.New("too many tasks since Echis started")
			}
			addr = net.JoinHostPort(taskIP(n), strconv.Itoa(p.port))
		}
		var err error
		if l, err = net.Listen("tcp", addr); err != nil {
			return "", err
		}
		if p.open == nil {
			p.open = map[int64]net.Listener{}
		}
		p.open[task] = l
		go t.serveTask(l, task)
	}
	return "http://" + l.Addr().String(), nil
}

func (t *Traffic) serveTask(l net.Listener, task int64) {
	for {
		c, err := l.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("[traffic] recorder of task %d stopped: %v", task, err)
			}
			return
		}
		go t.relay(c.(*net.TCPConn), task)
	}
}

func (t *Traffic) relay(in *net.TCPConn, task int64) {
	defer in.Close()
	dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: in.LocalAddr().(*net.TCPAddr).IP}}
	recorder := strings.TrimPrefix(t.ProxyAddr(), "http://")
	c, err := dialer.Dial("tcp", recorder)
	if err != nil { // the recorder may listen on an address that the loopback cannot reach
		c, err = net.Dial("tcp", recorder)
	}
	if err != nil {
		log.Printf("[traffic] recorder of task %d: %v", task, err)
		return
	}
	out := c.(*net.TCPConn)
	defer out.Close()
	// Known before the first byte goes on, so before the recorder sees a request.
	key := out.LocalAddr().String()
	t.tasks.owner.Store(key, task)
	defer t.tasks.owner.CompareAndDelete(key, task)
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		_, _ = io.Copy(out, in)
		_ = out.CloseWrite()
	}()
	_, _ = io.Copy(in, out) // ends when the recorder is done with the connection
	_ = in.CloseWrite()
	_ = in.CloseRead()
	wait.Wait()
}

// taskOf returns the task that made a request, or 0.
func (t *Traffic) taskOf(f *mproxy.Flow) int64 {
	if f.ConnContext == nil || f.ConnContext.ClientConn == nil || f.ConnContext.ClientConn.Conn == nil {
		return 0
	}
	task, _ := t.tasks.owner.Load(f.ConnContext.ClientConn.Conn.RemoteAddr().String())
	id, _ := task.(int64)
	return id
}

func (t *Traffic) closeTasks() {
	t.tasks.mu.Lock()
	defer t.tasks.mu.Unlock()
	t.tasks.closed = true
	if t.tasks.first != nil {
		t.tasks.first.Close()
	}
	for _, l := range t.tasks.open {
		l.Close()
	}
}

// Scope returns the tasks whose traffic a call may read. all is for whoever is not working on a task.
type Scope func(ctx context.Context) (tasks []int64, all bool, err error)

// SetScope limits the tools and the evidence. It is called before they are used.
func (t *Traffic) SetScope(s Scope) { t.scope = s }

// readable returns the condition that limits the exchanges to what the call may read ("" for all).
func (t *Traffic) readable(ctx context.Context, column string) (cond string, args []any, err error) {
	if t.scope == nil {
		return "", nil, nil
	}
	tasks, all, err := t.scope(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("could not check which traffic this task may read: %w", err)
	}
	if all {
		return "", nil, nil
	}
	marks := []string{}
	for _, id := range tasks {
		if id > 0 { // 0 is traffic of nobody in particular
			marks, args = append(marks, "?"), append(args, id)
		}
	}
	return column + " IN (" + strings.Join(marks, ",") + ")", args, nil
}

var errOtherTraffic = errors.New("not found in the traffic of this task")

// mayRead fails when an exchange is not of the task that asks.
func (t *Traffic) mayRead(ctx context.Context, id string) error {
	cond, args, err := t.readable(ctx, "task_id")
	if err != nil || cond == "" {
		return err
	}
	var n int
	if err := t.db.QueryRowContext(ctx, `SELECT count(*) FROM exchanges WHERE id=? AND `+cond, append([]any{id}, args...)...).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return errOtherTraffic
	}
	return nil
}

func (t *Traffic) mayReadBlob(ctx context.Context, hash string) error {
	cond, args, err := t.readable(ctx, "e.task_id")
	if err != nil || cond == "" {
		return err
	}
	var n int
	if err := t.db.QueryRowContext(ctx, `SELECT count(*) FROM blob_refs b JOIN exchanges e ON e.id=b.exchange_id WHERE b.hash=? AND `+cond, append([]any{hash}, args...)...).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return errOtherTraffic
	}
	return nil
}
