package sandbox

import (
	"fmt"
	"net/netip"
)

// Network is where the commands of a task may connect.
type Network struct {
	Allow, Deny []netip.Prefix // Deny wins
	// Loopback are the ports of this machine that are targets: "" for none, "auto" for all, or a list
	// such as "3000,8080". Private ports are never reached through "auto".
	Loopback string
	Private  []int
	// Proxies are the proxies that the commands are told to use.
	Proxies []string
	Name    func(name string) bool   // may be looked up
	Address func(ip netip.Addr) bool // may be reached when an allowed name leads to it
}

// key identifies what cannot change while the network exists.
func (n *Network) key() string { return fmt.Sprint(n.Loopback, n.Private, n.Proxies) }
