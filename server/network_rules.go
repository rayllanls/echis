package server

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/rayllanls/echis/sandbox"
)

// LimitNetwork makes the commands of a task with an allowlist reach only what is in it. addr is where
// this server listens; it is never a target.
func (m *Manager) LimitNetwork(addr string) error {
	var private []int
	if _, port, err := net.SplitHostPort(addr); err == nil {
		if n, err := strconv.Atoi(port); err == nil {
			private = append(private, n)
		}
	}
	return sandbox.SetNetwork(func(owner string) (*sandbox.Network, error) {
		return m.taskNetwork(owner, private)
	})
}

// taskNetwork returns the limits of a task ("tasks/7"), or nil when it has no allowlist.
func (m *Manager) taskNetwork(owner string, private []int) (*sandbox.Network, error) {
	text, ok := strings.CutPrefix(owner, "tasks/")
	if !ok {
		return nil, nil // a chat has no allowlist
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%q is not a task", owner)
	}
	rules, err := m.Assets().TaskNetwork(id)
	if err != nil || rules == nil {
		return nil, err
	}
	n := &sandbox.Network{Allow: rules.Allow, Deny: rules.Deny, Private: private, Name: rules.Name, Address: rules.Address}
	if rules.Loopback {
		n.Loopback = "auto"
		if len(rules.LoopbackPorts) > 0 {
			ports := make([]string, len(rules.LoopbackPorts))
			for i, p := range rules.LoopbackPorts {
				ports[i] = strconv.Itoa(p)
			}
			n.Loopback = strings.Join(ports, ",")
		}
	}
	var recording string
	if m.traffic != nil {
		// Also while it is off: it can be turned on during a command.
		if recording, err = m.traffic.ProxyAddrFor(id); err != nil {
			return nil, err
		}
		n.Private = append(slices.Clone(private), m.traffic.Ports()...)
	}
	for _, p := range []string{recording, m.GlobalProxy()} {
		if p != "" && !slices.Contains(n.Proxies, p) {
			n.Proxies = append(n.Proxies, p)
		}
	}
	return n, nil
}
