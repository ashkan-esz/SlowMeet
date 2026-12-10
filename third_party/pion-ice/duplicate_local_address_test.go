// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guard tests for the duplicate address check in localInterfaces (net.go).
// Like legacy_pair_test.go they use no upstream test helpers, so they run in
// this directory on their own (go test -run DuplicateLocalAddress .) and next
// to upstream's own suite (scripts/test-pion-ice-patch.sh).

import (
	"net"
	"sort"
	"testing"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// duplicateAddressNet is the host's network with its interface list replaced.
type duplicateAddressNet struct {
	transport.Net
	interfaces []*transport.Interface
}

func (n *duplicateAddressNet) Interfaces() ([]*transport.Interface, error) {
	return n.interfaces, nil
}

func duplicateAddressInterface(t *testing.T, index int, name string, cidrs ...string) *transport.Interface {
	t.Helper()
	iface := transport.NewInterface(net.Interface{Index: index, MTU: 1500, Name: name, Flags: net.FlagUp})
	for _, cidr := range cidrs {
		ip, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		iface.AddAddress(&net.IPNet{IP: ip, Mask: network.Mask})
	}

	return iface
}

func duplicateAddressTestNet(t *testing.T, interfaces ...*transport.Interface) *duplicateAddressNet {
	t.Helper()
	base, err := stdnet.NewNet()
	if err != nil {
		t.Fatal(err)
	}

	return &duplicateAddressNet{Net: base, interfaces: interfaces}
}

// A VPN tunnel and a container bridge carrying the same address yield it
// once, for the first of them; link-local IPv6 addresses differ by zone and
// stay; every interface with an admitted address stays in the interface list.
func TestDuplicateLocalAddressListedOnce(t *testing.T) {
	n := duplicateAddressTestNet(t,
		duplicateAddressInterface(t, 1, "tun0", "172.19.0.1/32", "2001:db8::5/64", "fe80::1/64"),
		duplicateAddressInterface(t, 2, "br0", "172.19.0.1/16", "10.0.0.2/24", "2001:db8::5/64", "fe80::1/64"),
		duplicateAddressInterface(t, 3, "docker1", "172.19.0.1/16"),
	)

	ifaces, addrs, err := localInterfaces(n, nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}

	got := make([]string, 0, len(addrs))
	for _, info := range addrs {
		got = append(got, info.addr.String()+" on "+info.iface)
	}
	want := []string{
		"172.19.0.1 on tun0",
		"2001:db8::5 on tun0",
		"fe80::1%tun0 on tun0",
		"10.0.0.2 on br0",
		"fe80::1%br0 on br0",
	}
	if len(got) != len(want) {
		t.Fatalf("addresses = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("addresses = %v, want %v", got, want)
		}
	}

	names := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		names = append(names, iface.Name)
	}
	sort.Strings(names)
	if len(names) != 3 || names[0] != "br0" || names[1] != "docker1" || names[2] != "tun0" {
		t.Fatalf("interfaces = %v, want br0, docker1 and tun0", names)
	}
}

// Gathering on two interfaces that carry the same address opens one socket
// and offers one host candidate on it.
func TestDuplicateLocalAddressGathersOneHostCandidate(t *testing.T) {
	agent, err := NewAgent(&AgentConfig{
		Net: duplicateAddressTestNet(t,
			duplicateAddressInterface(t, 1, "tun0", "127.0.0.1/32"),
			duplicateAddressInterface(t, 2, "br0", "127.0.0.1/8"),
		),
		IncludeLoopback:  true,
		NetworkTypes:     []NetworkType{NetworkTypeUDP4},
		CandidateTypes:   []CandidateType{CandidateTypeHost},
		MulticastDNSMode: MulticastDNSModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })

	done := make(chan struct{})
	var hosts []string
	if err := agent.OnCandidate(func(c Candidate) {
		if c == nil {
			close(done)

			return
		}
		hosts = append(hosts, c.String())
	}); err != nil {
		t.Fatal(err)
	}
	if err := agent.GatherCandidates(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("gathering did not complete")
	}

	if len(hosts) != 1 {
		t.Fatalf("host candidates = %v, want one on 127.0.0.1", hosts)
	}
}
