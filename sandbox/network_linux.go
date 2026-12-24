package sandbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"
)

// A task with an allowlist has a network of its own, shared by all of its commands:
//
//   - pasta (package passt) makes the network without privileges and carries its connections as ordinary
//     connections of this machine;
//   - a small process of this program (stage) lives inside it, where it may change the routes. There is a
//     route only to what the task may reach. Commands run in a user namespace below, which cannot;
//   - names are answered by the server, which refuses the ones outside the allowlist. A refused name is
//     never sent anywhere, so a name cannot carry data out. Each address found gets its route;
//   - requests to the proxy of the server pass through a relay that checks where they go.
//
// The server keeps the network while there are commands in it and applies changes of the rules.

const (
	netIf       = "net0"
	gateway4    = "192.0.2.1" // reserved for documentation: never a real target
	gateway6    = "fd00:ec15::1"
	dnsPort     = 53
	relayPort   = 61128 // relays of proxies that cannot keep their own address
	refreshTime = 5 * time.Second
	idleTime    = 10 * time.Minute
)

type networks struct {
	rules func(owner string) (*Network, error)
	mu    sync.Mutex
	areas map[string]*netArea
}

var nets *networks

// SetNetwork limits the network of the commands. rules returns the limits of a task or chat ("tasks/7"),
// or nil when it has none; it is asked at every command and, while there are commands, every few seconds.
func SetNetwork(rules func(owner string) (*Network, error)) error {
	if active == nil {
		return nil
	}
	dir := filepath.Join(active.Data, "bin")
	if err := os.WriteFile(filepath.Join(dir, "resolv.conf"), []byte("nameserver 127.0.0.1\n"), 0o644); err != nil {
		return err
	}
	folder, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer folder.Close()
	// Through the open folder, because the address of a unix socket has a limit of about 100 characters.
	socket := fmt.Sprintf("/proc/self/fd/%d/net.sock", folder.Fd())
	if err := os.Remove(socket); err != nil && !os.IsNotExist(err) {
		return err
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := os.Chmod(socket, 0o600); err != nil {
		l.Close()
		return err
	}
	n := &networks{rules: rules, areas: map[string]*netArea{}}
	nets = n
	active.Net = true
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go n.serve(c)
		}
	}()
	return active.export()
}

// NetworkProblem is why the network of a task with an allowlist cannot be limited here, or "".
func NetworkProblem() string {
	for program, pkg := range map[string]string{"pasta": "passt", "nsenter": "util-linux", "ip": "iproute2"} {
		if _, err := exec.LookPath(program); err != nil {
			return fmt.Sprintf("%s is not installed (package %q)", program, pkg)
		}
	}
	if _, err := os.Stat("/dev/net/tun"); err != nil {
		return "/dev/net/tun does not exist here"
	}
	return ""
}

// netReply tells the shim where to run the command.
type netReply struct {
	PID     int               // process that holds the network; 0 = the network of this machine
	Proxies map[string]string // proxy of the server → its relay inside
	Error   string
}

func (n *networks) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Minute))
	var owner string
	if json.NewDecoder(c).Decode(&owner) != nil {
		return
	}
	reply, err := n.enter(owner)
	if err != nil {
		reply = netReply{Error: err.Error()}
	}
	_ = json.NewEncoder(c).Encode(reply)
}

func (n *networks) enter(owner string) (netReply, error) {
	rules, err := n.rules(owner)
	if err != nil {
		return netReply{}, fmt.Errorf("the allowlist could not be applied to the network: %w", err)
	}
	if rules == nil {
		return netReply{}, nil
	}
	n.mu.Lock()
	a := n.areas[owner]
	if a == nil {
		a = &netArea{owner: owner}
		n.areas[owner] = a
	}
	n.mu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running() && a.key != rules.key() {
		a.stop()
	}
	if !a.running() {
		if err := a.start(rules); err != nil {
			return netReply{}, fmt.Errorf("the network of the task could not be made: %w", err)
		}
		go a.watch(n, a.done)
	}
	if err := a.apply(rules); err != nil {
		a.stop()
		return netReply{}, err
	}
	a.used = time.Now()
	return netReply{PID: a.pid, Proxies: a.proxies}, nil
}

func (n *networks) remove(owner string) {
	n.mu.Lock()
	a := n.areas[owner]
	delete(n.areas, owner)
	n.mu.Unlock()
	if a != nil {
		a.mu.Lock()
		a.stop()
		a.mu.Unlock()
	}
}

// netArea is the network of one task.
type netArea struct {
	owner string
	mu    sync.Mutex // start, stop and routes

	key     string
	cmd     *exec.Cmd
	pid     int
	done    chan struct{}
	conn    *net.UnixConn
	dec     *json.Decoder
	proxies map[string]string
	used    time.Time
	open    []io.Closer
	sent    string

	state sync.RWMutex // what the name server and the relays read
	rules *Network
	found map[netip.Addr]string // address → name that led to it
}

func (a *netArea) running() bool {
	if a.done == nil {
		return false
	}
	select {
	case <-a.done:
		return false
	default:
		return true
	}
}

func (a *netArea) stop() {
	if a.done == nil {
		return
	}
	a.conn.Close() // the stage leaves when this ends, and pasta follows it
	for _, c := range a.open {
		c.Close()
	}
	a.open = nil
	select {
	case <-a.done:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-a.cmd.Process.Pid, syscall.SIGKILL)
		<-a.done
	}
	a.done = nil
}

func (a *netArea) start(rules *Network) error {
	if problem := NetworkProblem(); problem != "" {
		return errors.New(problem)
	}
	in := "none"
	if rules.Loopback != "" {
		in = rules.Loopback
	}
	listen := []string{}
	a.proxies = map[string]string{}
	for i, raw := range rules.Proxies {
		addr := "127.0.0.1:" + strconv.Itoa(relayPort+i)
		if u, err := url.Parse(raw); err == nil && u.Scheme == "http" && u.Port() != "" {
			if ip, err := netip.ParseAddr(u.Hostname()); err == nil && ip.Is4() && ip.IsLoopback() || u.Hostname() == "localhost" {
				addr = "127.0.0.1:" + u.Port()
			}
		}
		listen = append(listen, addr)
		if relay := "http://" + addr; relay != raw {
			a.proxies[raw] = relay
		}
	}
	hidden := append([]int{dnsPort}, rules.Private...)
	for _, addr := range listen {
		_, port, _ := net.SplitHostPort(addr)
		n, _ := strconv.Atoi(port)
		hidden = append(hidden, n)
	}
	slices.Sort(hidden)
	hidden = slices.Compact(hidden) // some versions of pasta refuse a repeated port
	out := "auto"
	if olderPasta.Load() {
		// Without exclusions. Outside, our own ports lead nowhere: they only listen on the loopback inside.
		if in == "auto" {
			in = openPorts(hidden)
		}
	} else {
		for _, port := range hidden {
			out += ",~" + strconv.Itoa(port)
		}
		if in == "auto" {
			in = out
		}
	}
	args := []string{
		"-f", "-q", "--config-net", "--no-map-gw", "--no-dhcp", "--no-dhcpv6", "--no-ra", "--no-ndp",
		"-I", netIf, "-a", "192.0.2.2", "-n", "24", "-g", gateway4,
		// Ports opened by the commands (a listener that waits for the target) stay reachable from outside.
		"-t", out, "-u", "none", "-T", in, "-U", in,
	}
	family := "both"
	if _, err := os.Stat("/proc/net/if_inet6"); err == nil {
		args = append(args, "-a", "fd00:ec15::2", "-g", gateway6)
	} else {
		args, family = append(args, "-4"), "4"
	}
	args = append(append(args, "--", filepath.Join(active.Data, "bin", netName), family), listen...)
	name := "pasta"
	if os.Geteuid() == 0 {
		// pasta gives up root for a user that may not enter the network. In a user namespace, root has no
		// power outside of it and pasta stays as it is.
		name, args = "unshare", append([]string{"-U", "-r", "pasta"}, args...)
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	ours, theirs := os.NewFile(uintptr(pair[0]), "net"), os.NewFile(uintptr(pair[1]), "net")
	defer ours.Close()
	defer theirs.Close()
	conn, err := net.FileConn(ours)
	if err != nil {
		return err
	}
	cmd := exec.Command(name, args...)
	cmd.Env = []string{"PATH=" + active.Path}
	cmd.Dir = "/"
	cmd.Stdin = theirs
	problem := &tail{}
	cmd.Stdout, cmd.Stderr = problem, problem
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		conn.Close()
		return err
	}
	theirs.Close()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	a.cmd, a.done, a.conn, a.key, a.sent = cmd, done, conn.(*net.UnixConn), rules.key(), ""
	a.state.Lock()
	a.rules, a.found = rules, map[netip.Addr]string{}
	a.state.Unlock()

	files, err := receiveFiles(a.conn, 2+len(listen))
	if err == nil {
		a.dec = json.NewDecoder(a.conn)
		a.pid, err = childOf(cmd.Process.Pid)
	}
	if err == nil {
		err = a.listen(files, rules.Proxies)
	}
	if err != nil {
		a.stop()
		if strings.Contains(problem.String(), "Invalid port specifier") && !olderPasta.Swap(true) {
			return a.start(rules)
		}
		return fmt.Errorf("%w %s", err, strings.TrimSpace(problem.String()))
	}
	return nil
}

// olderPasta: before 2026, pasta did not take "every open port except these".
var olderPasta atomic.Bool

// openPorts lists the ports where this machine listens now, except hidden.
func openPorts(hidden []int) string {
	var ports []string
	for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		raw, _ := os.ReadFile(file)
		for line := range strings.Lines(string(raw)) {
			fields := strings.Fields(line)
			if len(fields) < 4 || fields[3] != "0A" { // listening
				continue
			}
			_, text, _ := strings.Cut(fields[1], ":")
			port, err := strconv.ParseInt(text, 16, 32)
			if name := strconv.FormatInt(port, 10); err == nil && !slices.Contains(hidden, int(port)) && !slices.Contains(ports, name) {
				ports = append(ports, name)
			}
		}
	}
	if len(ports) == 0 {
		return "none"
	}
	return strings.Join(ports, ",")
}

// tail keeps what a process that failed to start said.
type tail struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.b.Len() < 4096 {
		t.b.Write(p)
	}
	return len(p), nil
}

func (t *tail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return t.b.String() }

func receiveFiles(c *net.UnixConn, count int) ([]*os.File, error) {
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	oob := make([]byte, unix.CmsgSpace(4*count))
	_, n, _, _, err := c.ReadMsgUnix(make([]byte, 1), oob)
	if err != nil {
		return nil, err
	}
	var files []*os.File
	messages, err := unix.ParseSocketControlMessage(oob[:n])
	if err != nil {
		return nil, err
	}
	for _, m := range messages {
		fds, err := unix.ParseUnixRights(&m)
		if err != nil {
			return nil, err
		}
		for _, fd := range fds {
			unix.CloseOnExec(fd)
			files = append(files, os.NewFile(uintptr(fd), "net"))
		}
	}
	if len(files) != count {
		for _, f := range files {
			f.Close()
		}
		return nil, fmt.Errorf("the process inside did not start")
	}
	return files, nil
}

// childOf finds the stage, the only child of pasta.
func childOf(pid int) (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		id, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (name) state parent ...; the name may have spaces and parentheses.
		fields := strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
		if len(fields) > 1 && fields[1] == strconv.Itoa(pid) {
			return id, nil
		}
	}
	return 0, fmt.Errorf("the process inside was not found")
}

// watch applies changes of the rules and ends a network that nobody uses.
func (a *netArea) watch(n *networks, done chan struct{}) {
	tick := time.NewTicker(refreshTime)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		rules, err := n.rules(a.owner)
		a.mu.Lock()
		if a.done != done {
			a.mu.Unlock()
			return
		}
		switch {
		case err != nil: // the next command is refused; the ones running keep the limits they had
		case rules == nil: // the allowlist was removed; new commands use the network of this machine
		case a.key != rules.key():
			a.stop()
		default:
			if err := a.apply(rules); err != nil {
				log.Printf("[sandbox] network of %s: %v", a.owner, err)
				a.stop()
			}
		}
		if a.done == done && time.Since(a.used) > idleTime {
			if a.busy() {
				a.used = time.Now()
			} else {
				a.stop()
			}
		}
		a.mu.Unlock()
	}
}

// busy reports whether a command still runs in the network.
func (a *netArea) busy() bool {
	own, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", a.pid))
	if err != nil {
		return false
	}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		if e.Name() == strconv.Itoa(a.pid) {
			continue
		}
		if link, err := os.Readlink("/proc/" + e.Name() + "/ns/net"); err == nil && link == own {
			return true
		}
	}
	return false
}

// routes is the message to the stage.
type routes struct{ Allow, Deny []netip.Prefix }

// apply sends the routes to the stage and waits until they are in place.
func (a *netArea) apply(rules *Network) error {
	hosts := hostsFile()
	a.state.Lock()
	a.rules = rules
	for _, h := range hosts { // these names never reach our name server
		if rules.Name(h.name) {
			a.found[h.ip] = h.name
		}
	}
	r := routes{Allow: slices.Clone(rules.Allow), Deny: slices.Clone(rules.Deny)}
	for ip, name := range a.found {
		if !rules.Name(name) || !rules.Address(ip) {
			delete(a.found, ip)
			continue
		}
		if !ip.IsLoopback() {
			r.Allow = append(r.Allow, netip.PrefixFrom(ip, ip.BitLen()))
		}
	}
	a.state.Unlock()
	order := func(x, y netip.Prefix) int { return strings.Compare(x.String(), y.String()) }
	slices.SortFunc(r.Allow, order)
	r.Allow = slices.Compact(r.Allow)
	slices.SortFunc(r.Deny, order)
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if string(raw) == a.sent {
		return nil
	}
	_ = a.conn.SetDeadline(time.Now().Add(20 * time.Second))
	defer a.conn.SetDeadline(time.Time{})
	if _, err := a.conn.Write(append(raw, '\n')); err != nil {
		return err
	}
	var problem string
	if err := a.dec.Decode(&problem); err != nil {
		return fmt.Errorf("the routes could not be set: %w", err)
	}
	if problem != "" {
		return fmt.Errorf("the routes could not be set: %s", problem)
	}
	a.sent = string(raw)
	return nil
}

type hostName struct {
	name string
	ip   netip.Addr
}

func hostsFile() (out []hostName) {
	raw, _ := os.ReadFile("/etc/hosts")
	for line := range strings.Lines(string(raw)) {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if ip, err := netip.ParseAddr(fields[0]); err == nil && ip.Zone() == "" {
			for _, name := range fields[1:] {
				out = append(out, hostName{name, ip.Unmap()})
			}
		}
	}
	return out
}

func (a *netArea) current() *Network {
	a.state.RLock()
	defer a.state.RUnlock()
	return a.rules
}

// listen serves, from this process, the sockets that the stage opened inside the network.
func (a *netArea) listen(files []*os.File, proxies []string) error {
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	packets, err := net.FilePacketConn(files[0])
	if err != nil {
		return err
	}
	a.open = append(a.open, packets)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := packets.ReadFrom(buf)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			query := slices.Clone(buf[:n])
			go func() {
				if answer := a.answer("udp", query); answer != nil {
					_, _ = packets.WriteTo(answer, from)
				}
			}()
		}
	}()
	streams, err := net.FileListener(files[1])
	if err != nil {
		return err
	}
	a.open = append(a.open, streams)
	go func() {
		for {
			c, err := streams.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					_ = c.SetDeadline(time.Now().Add(20 * time.Second))
					query, err := readDNS(c)
					if err != nil {
						return
					}
					answer := a.answer("tcp", query)
					if answer == nil || writeDNS(c, answer) != nil {
						return
					}
				}
			}()
		}
	}()
	for i, raw := range proxies {
		l, err := net.FileListener(files[2+i])
		if err != nil {
			return err
		}
		relay, err := newRelay(raw, a.mayVisit)
		if err != nil {
			l.Close()
			return err
		}
		a.open = append(a.open, relay)
		go func() { _ = relay.Serve(l) }()
	}
	return nil
}

func readDNS(c io.Reader) ([]byte, error) {
	var size [2]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(c, msg)
	return msg, err
}

func writeDNS(c io.Writer, msg []byte) error {
	_, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...))
	return err
}

// mayAsk decides whether a DNS question may leave this machine.
func (n *Network) mayAsk(name string) bool {
	if reversed, ok := strings.CutSuffix(name, ".in-addr.arpa"); ok {
		parts := strings.Split(reversed, ".")
		slices.Reverse(parts)
		ip, err := netip.ParseAddr(strings.Join(parts, "."))
		return err == nil && slices.ContainsFunc(n.Allow, func(p netip.Prefix) bool { return p.Contains(ip) })
	}
	return n.Name(name)
}

func (a *netArea) answer(network string, query []byte) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(query)
	if err != nil {
		return nil
	}
	q, err := p.Question()
	if err != nil {
		return nil
	}
	reply := func(code dnsmessage.RCode) []byte {
		m := dnsmessage.Message{Header: dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true, RCode: code},
			Questions: []dnsmessage.Question{q}}
		raw, _ := m.Pack()
		return raw
	}
	_, second := p.Question() // a second question would travel without being checked
	name := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
	if h.Response || !errors.Is(second, dnsmessage.ErrSectionDone) || !a.current().mayAsk(name) {
		return reply(dnsmessage.RCodeRefused)
	}
	// Only the question goes on: the rest of the packet could carry anything.
	clean := dnsmessage.Message{Header: dnsmessage.Header{ID: h.ID, RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	if clean.Questions[0].Name, err = dnsmessage.NewName(name + "."); err != nil {
		return reply(dnsmessage.RCodeRefused)
	}
	asked, err := clean.Pack()
	if err != nil {
		return reply(dnsmessage.RCodeRefused)
	}
	raw, err := askDNS(network, asked)
	if err != nil {
		return reply(dnsmessage.RCodeServerFailure)
	}
	if q.Type != dnsmessage.TypeA && q.Type != dnsmessage.TypeAAAA {
		return raw
	}
	var m dnsmessage.Message
	if err := m.Unpack(raw); err != nil {
		return reply(dnsmessage.RCodeServerFailure)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rules := a.current()
	var fresh []netip.Addr
	m.Answers = slices.DeleteFunc(m.Answers, func(r dnsmessage.Resource) bool {
		var ip netip.Addr
		switch body := r.Body.(type) {
		case *dnsmessage.AResource:
			ip = netip.AddrFrom4(body.A)
		case *dnsmessage.AAAAResource:
			ip = netip.AddrFrom16(body.AAAA)
		default:
			return false
		}
		if !rules.Address(ip) {
			return true
		}
		fresh = append(fresh, ip.Unmap())
		return false
	})
	if !a.running() {
		return reply(dnsmessage.RCodeServerFailure)
	}
	a.state.Lock()
	for _, ip := range fresh {
		a.found[ip] = name
	}
	a.state.Unlock()
	if err := a.apply(rules); err != nil {
		log.Printf("[sandbox] network of %s: %v", a.owner, err)
		return reply(dnsmessage.RCodeServerFailure)
	}
	out, err := m.Pack()
	if err != nil {
		return reply(dnsmessage.RCodeServerFailure)
	}
	return out
}

// resolvConf is where the name servers of this machine are; the tests change it.
var resolvConf = "/etc/resolv.conf"

func askDNS(network string, query []byte) ([]byte, error) {
	raw, err := os.ReadFile(resolvConf)
	if err != nil {
		return nil, err
	}
	err = fmt.Errorf("no name server")
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		server := fields[1]
		if _, _, splitErr := net.SplitHostPort(server); splitErr != nil {
			server = net.JoinHostPort(server, "53")
		}
		var c net.Conn
		if c, err = net.DialTimeout(network, server, 3*time.Second); err != nil {
			continue
		}
		var answer []byte
		_ = c.SetDeadline(time.Now().Add(4 * time.Second))
		if network == "tcp" {
			if err = writeDNS(c, query); err == nil {
				answer, err = readDNS(c)
			}
		} else if _, err = c.Write(query); err == nil {
			answer = make([]byte, 65535)
			var n int
			n, err = c.Read(answer)
			answer = answer[:n]
		}
		c.Close()
		if err == nil && len(answer) >= 12 && bytes.Equal(answer[:2], query[:2]) {
			return answer, nil
		}
		if err == nil {
			err = fmt.Errorf("invalid answer")
		}
	}
	return nil, err
}

// mayVisit returns why the relay of a proxy may not go to host ("" = it may).
func (a *netArea) mayVisit(ctx context.Context, host string, port int) string {
	rules := a.current()
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	refused := host + " is outside the task allowlist; testing is not allowed"
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.IsLoopback() {
			if rules.loopbackPort(port) {
				return ""
			}
			return refused
		}
		a.state.RLock()
		_, known := a.found[ip]
		a.state.RUnlock()
		in := func(p netip.Prefix) bool { return p.Contains(ip) }
		if known || slices.ContainsFunc(rules.Allow, in) && !slices.ContainsFunc(rules.Deny, in) {
			return ""
		}
		return refused
	}
	if !rules.Name(host) {
		return refused
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return "" // the operator's proxy may know names that this machine does not
	}
	for _, ip := range ips {
		if ip = ip.Unmap(); rules.Address(ip) && (!ip.IsLoopback() || rules.loopbackPort(port)) {
			return ""
		}
	}
	return host + " points to an address that this task may not reach"
}

// loopbackPort reports whether a port of this machine is a target.
func (n *Network) loopbackPort(port int) bool {
	switch {
	case n.Loopback == "" || slices.Contains(n.Private, port):
		return false
	case n.Loopback == "auto":
		return true
	}
	return slices.Contains(strings.Split(n.Loopback, ","), strconv.Itoa(port))
}

// stage is the process inside the network. It opens the sockets, hands them to the server and then only
// changes the routes, until the server is gone.
func stage(family string, listen []string) error {
	c, err := net.FileConn(os.Stdin)
	if err != nil {
		return err
	}
	conn := c.(*net.UnixConn)
	// "flush" does not complain when pasta made no default route, as for IPv6 without a network for it.
	if err := ipBatch("-4", "route flush exact 0.0.0.0/0", "route add unreachable default metric 4000000"); err != nil {
		return err
	}
	if family != "4" {
		// "localhost" would first try ::1, which pasta accepts even with nobody on the other side.
		if err := ipBatch("-6", "addr del ::1/128 dev lo", "route flush exact ::/0", "route add unreachable default metric 4000000"); err != nil {
			return err
		}
	}
	files := make([]*os.File, 0, 2+len(listen))
	packets, err := net.ListenPacket("udp4", "127.0.0.1:"+strconv.Itoa(dnsPort))
	if err != nil {
		return err
	}
	f, err := packets.(*net.UDPConn).File()
	if err != nil {
		return err
	}
	files = append(files, f)
	for _, addr := range append([]string{"127.0.0.1:" + strconv.Itoa(dnsPort)}, listen...) {
		l, err := net.Listen("tcp4", addr)
		if err != nil {
			return err
		}
		if f, err = l.(*net.TCPListener).File(); err != nil {
			return err
		}
		files = append(files, f)
	}
	fds := make([]int, len(files))
	for i, f := range files {
		fds[i] = int(f.Fd())
	}
	if _, _, err := conn.WriteMsgUnix([]byte{'\n'}, unix.UnixRights(fds...), nil); err != nil {
		return err
	}
	in, out := json.NewDecoder(conn), json.NewEncoder(conn)
	now := map[netip.Prefix]string{}
	for {
		var r routes
		if err := in.Decode(&r); err != nil {
			return nil // the server is gone
		}
		next := map[netip.Prefix]string{}
		for _, p := range r.Allow {
			if p.Addr().Is4() {
				next[p] = fmt.Sprintf("%s via %s dev %s onlink metric 1", p, gateway4, netIf)
			} else if family != "4" {
				next[p] = fmt.Sprintf("%s via %s dev %s onlink metric 1", p, gateway6, netIf)
			}
		}
		for _, p := range r.Deny {
			if p.Addr().Is4() || family != "4" {
				next[p] = fmt.Sprintf("unreachable %s metric 1", p)
			}
		}
		// First what is no longer allowed.
		var del, add []string
		for _, p := range slices.SortedFunc(maps.Keys(now), prefixOrder) {
			if next[p] != now[p] {
				del = append(del, "route del "+now[p])
			}
		}
		for _, p := range slices.SortedFunc(maps.Keys(next), prefixOrder) {
			if next[p] != now[p] {
				line := "route add " + next[p]
				if strings.HasPrefix(next[p], "unreachable") {
					add = append([]string{line}, add...)
				} else {
					add = append(add, line)
				}
			}
		}
		problem := ""
		if err := ipBatch("", append(del, add...)...); err != nil {
			problem = err.Error()
		}
		now = next
		if err := out.Encode(problem); err != nil {
			return nil
		}
	}
}

func prefixOrder(a, b netip.Prefix) int { return strings.Compare(a.String(), b.String()) }

// ipBatch changes the network with ip; option is "-4", "-6" or "" (the address says which).
func ipBatch(option string, lines ...string) error {
	if len(lines) == 0 {
		return nil
	}
	args := []string{"-batch", "-"}
	if option != "" {
		args = append([]string{option}, args...)
	}
	cmd := exec.Command("ip", args...)
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// askNetwork is the side of the shim: where should a command of owner run?
func (st *state) askNetwork(owner string) (netReply, error) {
	dir, err := os.Open(filepath.Join(st.Data, "bin"))
	if err != nil {
		return netReply{}, err
	}
	defer dir.Close()
	c, err := net.DialTimeout("unix", fmt.Sprintf("/proc/self/fd/%d/net.sock", dir.Fd()), 10*time.Second)
	if err != nil {
		return netReply{}, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Minute))
	if err := json.NewEncoder(c).Encode(owner); err != nil {
		return netReply{}, err
	}
	var r netReply
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return r, err
	}
	if r.Error != "" {
		return r, errors.New(r.Error)
	}
	return r, nil
}
