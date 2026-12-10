package webrtc

import (
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strings"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/netroute"
)

func TestNewPeerCreatesConnection(t *testing.T) {
	t.Parallel()
	peer, err := NewPeer([]string{"stun:stun.example.com:3478"})
	if err != nil {
		t.Fatalf("NewPeer() error = %v", err)
	}
	defer peer.Close()
	if peer.Connection() == nil {
		t.Fatal("Connection() returned nil")
	}
}

func TestNewPeerWithTURNCreatesConnection(t *testing.T) {
	t.Parallel()
	peer, err := NewPeerWithTURN(
		[]string{"stun:stun.example.com:3478"},
		"turn:turn.example.com:3478",
		"turn-user",
		"turn-password",
	)
	if err != nil {
		t.Fatalf("NewPeerWithTURN() error = %v", err)
	}
	defer peer.Close()
	if peer.Connection() == nil {
		t.Fatal("Connection() returned nil")
	}
}

func TestNewPeerWithTURNAndPortRangeCreatesConnection(t *testing.T) {
	t.Parallel()
	peer, err := NewPeerWithTURNAndPortRange(nil, "", "", "", 50000, 50010)
	if err != nil {
		t.Fatalf("NewPeerWithTURNAndPortRange() error = %v", err)
	}
	defer peer.Close()
}

func TestNewPeerWithTURNURLsAndIPv4OnlyCreatesConnection(t *testing.T) {
	t.Parallel()
	peer, err := NewPeerWithTURNURLsAndPortRange(
		nil,
		[]string{"turn:turn.example.com:3478?transport=udp", "turns:turn.example.com:443?transport=tcp"},
		"turn-user",
		"turn-password",
		50000,
		50010,
		true,
	)
	if err != nil {
		t.Fatalf("NewPeerWithTURNURLsAndPortRange() error = %v", err)
	}
	defer peer.Close()
}

func TestNewPeerWithPublicIPCreatesConnection(t *testing.T) {
	t.Parallel()
	peer, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", 50000, 50010, true, "all", "203.0.113.42", nil,
	)
	if err != nil {
		t.Fatalf("NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP() error = %v", err)
	}
	defer peer.Close()
	if peer.Connection() == nil {
		t.Fatal("Connection() returned nil")
	}
}

func TestNewPeerWithLoopbackPublicIPGathersLoopbackCandidate(t *testing.T) {
	t.Parallel()
	peer, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", 50000, 50100, true, "all", "127.0.0.1", nil,
	)
	if err != nil {
		t.Fatalf("create loopback peer: %v", err)
	}
	defer peer.Close()

	if _, err := peer.Connection().AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	gatheringComplete := pion.GatheringCompletePromise(peer.Connection())
	offer, err := peer.Connection().CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := peer.Connection().SetLocalDescription(offer); err != nil {
		t.Fatalf("set local offer: %v", err)
	}
	select {
	case <-gatheringComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("ICE candidate gathering did not complete")
	}
	sdp := peer.Connection().LocalDescription().SDP
	if !strings.Contains(sdp, "127.0.0.1") {
		t.Fatalf("loopback candidate missing from local SDP:\n%s", sdp)
	}
	if strings.Contains(sdp, "192.168.") {
		t.Fatalf("non-loopback address leaked into loopback-only SDP:\n%s", sdp)
	}
}

func TestNewPeerWithInvalidPublicIPFails(t *testing.T) {
	t.Parallel()
	if _, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", 50000, 50010, true, "all", "not-an-ip", nil,
	); err == nil {
		t.Fatal("expected invalid public IP to fail")
	}
}

func TestNewPeerWithInvalidLocalIPFails(t *testing.T) {
	t.Parallel()
	if _, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndAddresses(
		nil, nil, "", "", 50000, 50010, true, "all", "203.0.113.7", "not-an-ip", nil,
	); err == nil {
		t.Fatal("expected invalid local IP to fail")
	}
}

func TestNewPeerWithPortRangeRejectsInvalidRange(t *testing.T) {
	t.Parallel()
	if _, err := NewPeerWithPortRange(pion.Configuration{}, 50010, 50000); err == nil {
		t.Fatal("expected invalid ICE UDP port range to fail")
	}
}

func TestPeerCloseIsIdempotent(t *testing.T) {
	t.Parallel()
	peer, err := NewPeer(nil)
	if err != nil {
		t.Fatalf("NewPeer() error = %v", err)
	}
	if err := peer.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := peer.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

// Apart from the codec list (codecs.go, pinned by
// TestRegisteredCodecsArePinned), the custom interceptor registry must
// negotiate SDP content-identical to pion's default construction: the
// removed stats interceptor contributes no MediaEngine state, so
// header-extension and session-level negotiation must not shift. The codec
// lines (each m= line's payload list, a=rtpmap, a=fmtp, a=rtcp-fb) are left
// out of the comparison. Volatile per-connection fields (the o= line, ICE
// credentials, the DTLS fingerprint, and the random SSRC/CNAME and
// stream/track identifiers pion generates per connection) are stripped, and
// the remaining lines are compared as multisets: pion emits the a=extmap
// lines of an m-section in map-iteration order (mediaengine.go
// negotiatedHeaderExtensions), which is not even stable between two default
// constructions — the ID-to-URI mapping is the negotiated contract, not the
// line order.
func TestCustomRegistrySDPMatchesDefaultInterceptors(t *testing.T) {
	t.Parallel()
	normalize := func(sdp string) []string {
		var kept []string
		for _, line := range strings.Split(sdp, "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.HasPrefix(line, "o=") ||
				strings.HasPrefix(line, "a=ice-ufrag") ||
				strings.HasPrefix(line, "a=ice-pwd") ||
				strings.HasPrefix(line, "a=fingerprint") ||
				strings.HasPrefix(line, "a=ssrc") ||
				strings.HasPrefix(line, "a=msid") ||
				strings.HasPrefix(line, "a=rtpmap:") ||
				strings.HasPrefix(line, "a=fmtp:") ||
				strings.HasPrefix(line, "a=rtcp-fb:") {
				continue
			}
			if strings.HasPrefix(line, "m=") {
				// Keep the media kind and transport, drop the payload list.
				fields := strings.Fields(line)
				if len(fields) > 3 {
					line = strings.Join(fields[:3], " ")
				}
			}
			kept = append(kept, line)
		}
		return kept
	}

	defaultPC, err := pion.NewAPI(pion.WithSettingEngine(pion.SettingEngine{})).
		NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create default peer connection: %v", err)
	}
	defer defaultPC.Close()
	customPeer, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "")
	if err != nil {
		t.Fatalf("create custom-registry peer: %v", err)
	}
	defer customPeer.Close()

	for _, connection := range []*pion.PeerConnection{defaultPC, customPeer.Connection()} {
		for _, kind := range []pion.RTPCodecType{pion.RTPCodecTypeAudio, pion.RTPCodecTypeVideo} {
			if _, err := connection.AddTransceiverFromKind(kind,
				pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionSendrecv}); err != nil {
				t.Fatalf("add %s transceiver: %v", kind, err)
			}
		}
	}

	defaultOffer, err := defaultPC.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create default offer: %v", err)
	}
	customOffer, err := customPeer.Connection().CreateOffer(nil)
	if err != nil {
		t.Fatalf("create custom-registry offer: %v", err)
	}

	defaultLines := normalize(defaultOffer.SDP)
	customLines := normalize(customOffer.SDP)
	sort.Strings(defaultLines)
	sort.Strings(customLines)
	if len(defaultLines) != len(customLines) {
		t.Fatalf("custom-registry SDP has %d lines, default has %d\ncustom:\n%s\ndefault:\n%s",
			len(customLines), len(defaultLines), customOffer.SDP, defaultOffer.SDP)
	}
	for index := range defaultLines {
		if defaultLines[index] != customLines[index] {
			t.Fatalf("custom-registry SDP differs at sorted line %d\ncustom full SDP:\n%s\ndefault full SDP:\n%s",
				index, customOffer.SDP, defaultOffer.SDP)
		}
	}
}

// ICETransportPolicyRelay skips host-candidate gathering entirely, so the
// 1:1 public-IP host rewrite must not be applied: pion's ICE agent rejects
// the combination ("address rewrite for host candidate ineffective") when
// the first local description is set. This is the failure mode behind the
// November 2026 VPS relay-only deployment (docs/vps-regression-diagnostics.md).
func TestNewPeerWithRelayPolicyAndPublicIPSetsLocalDescription(t *testing.T) {
	t.Parallel()
	peer, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", 50000, 50100, true, "relay", "203.0.113.42", nil,
	)
	if err != nil {
		t.Fatalf("create relay-policy peer with public IP: %v", err)
	}
	defer peer.Close()

	if _, err := peer.Connection().AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	gatheringComplete := pion.GatheringCompletePromise(peer.Connection())
	offer, err := peer.Connection().CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := peer.Connection().SetLocalDescription(offer); err != nil {
		t.Fatalf("set local offer under relay policy: %v", err)
	}
	select {
	case <-gatheringComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("ICE candidate gathering did not complete")
	}
	if sdp := peer.Connection().LocalDescription().SDP; strings.Contains(sdp, "typ host") {
		t.Fatalf("relay-only peer gathered a host candidate:\n%s", sdp)
	}
}

func TestLocalInterfaceHasIP(t *testing.T) {
	t.Parallel()
	if !localInterfaceHasIP(net.ParseIP("127.0.0.1")) {
		t.Fatal("loopback is a local interface address")
	}
	// TEST-NET-3 is reserved for documentation and never assigned.
	if localInterfaceHasIP(net.ParseIP("203.0.113.250")) {
		t.Fatal("a documentation address must not be reported as local")
	}
}

// The 1:1 rewrite advertises every gathered IPv4 address under the public
// one, so each branch must keep only the address the public one reaches.
// Interfaces and routes are faked: 192.0.2.10 is this host's public address
// in the "local" cases and 10.0.0.5 the address the default route leaves
// from; 172.17.0.1 stands for docker0 and 100.64.0.2 for a VPN tunnel.
func TestHostGatherFilter(t *testing.T) {
	t.Parallel()
	const (
		routed  = "10.0.0.5"
		docker  = "172.17.0.1"
		tunnel  = "100.64.0.2"
		ownIPv4 = "192.0.2.10"
		pinned  = "10.0.1.9"
		ipv6    = "2001:db8::5"
	)
	isLocal := func(ip net.IP) bool {
		for _, address := range []string{routed, docker, tunnel, ownIPv4, pinned} {
			if ip.Equal(net.ParseIP(address)) {
				return true
			}
		}
		return ip.IsLoopback()
	}
	route := func(net.IP) net.IP { return net.ParseIP(routed) }
	noRoute := func(net.IP) net.IP { return nil }
	candidates := []string{"127.0.0.1", "::1", routed, docker, tunnel, ownIPv4, pinned, ipv6}
	tests := []struct {
		name     string
		public   string
		local    string
		route    func(net.IP) net.IP
		unfilter bool
		kept     []string
	}{
		{name: "loopback public address", public: "127.0.0.1", route: route, kept: []string{"127.0.0.1", "::1"}},
		{name: "public address on an interface", public: ownIPv4, route: route, kept: []string{ownIPv4}},
		{name: "public address on an interface ignores the local one", public: ownIPv4, local: pinned, route: route, kept: []string{ownIPv4}},
		{name: "1:1 NAT keeps the routed address and IPv6", public: "203.0.113.7", route: route, kept: []string{"::1", routed, ipv6}},
		{name: "1:1 NAT with a local address keeps that one", public: "203.0.113.7", local: pinned, route: noRoute, kept: []string{"::1", pinned, ipv6}},
		{name: "1:1 NAT without a route gathers everywhere", public: "203.0.113.7", route: noRoute, unfilter: true},
		// TURN_SERVER_RELAY_IP accepts loopback and any IPv4 address; the
		// agent gathers on neither one that is loopback nor one on no
		// interface, so keeping only it would leave no IPv4 candidate.
		{name: "1:1 NAT ignores a loopback local address", public: "203.0.113.7", local: "127.0.0.1", route: route, kept: []string{"::1", routed, ipv6}},
		{name: "1:1 NAT ignores a local address on no interface", public: "203.0.113.7", local: "198.51.100.4", route: route, kept: []string{"::1", routed, ipv6}},
		{name: "1:1 NAT ignores an IPv6 local address", public: "203.0.113.7", local: ipv6, route: route, kept: []string{"::1", routed, ipv6}},
		{name: "1:1 NAT with an unusable local address and no route gathers everywhere", public: "203.0.113.7", local: "127.0.0.1", route: noRoute, unfilter: true},
		{name: "IPv6 public address that is not local gathers everywhere", public: "2001:db8::1", route: route, unfilter: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var local net.IP
			if test.local != "" {
				local = net.ParseIP(test.local)
			}
			filter := hostGatherFilter(net.ParseIP(test.public), local, isLocal, test.route)
			if test.unfilter {
				if filter != nil {
					t.Fatal("got a filter, want every address gathered")
				}
				return
			}
			if filter == nil {
				t.Fatal("got no filter")
			}
			var kept []string
			for _, candidate := range candidates {
				if filter(net.ParseIP(candidate)) {
					kept = append(kept, candidate)
				}
			}
			if strings.Join(kept, " ") != strings.Join(test.kept, " ") {
				t.Fatalf("kept %v, want %v", kept, test.kept)
			}
		})
	}
}

// Behind 1:1 NAT the public address is on no interface. A peer must still
// gather only on the address the NAT delivers to, not on every container
// bridge and tunnel of the host under the public address. On a host with a
// single IPv4 interface this holds either way; it needs a second one (docker0
// is enough) to tell.
//
// Every host candidate is advertised at the public address, so the test
// counts sockets (ports). The filter sees addresses, not interfaces, and the
// agent opens a socket for each interface and address it keeps
// (third_party/pion-ice/net.go localInterfaces, gather.go
// gatherCandidatesLocal), so a host where two interfaces carry the routed
// address (a VPN tunnel reusing a container bridge's address) gets one
// socket on it per interface. Both are bound to that same address and
// reachable alike: a duplicate candidate on a misconfigured host, not a dead
// one, and not worth a fork patch or an interface filter that would also
// drop the other interface's IPv6 addresses. The test allows exactly those.
func TestNewPeerBehindNATGathersOnlyOnTheRoutedAddress(t *testing.T) {
	t.Parallel()
	const publicIP = "203.0.113.7" // TEST-NET-3, never assigned to a host
	routed := netroute.SourceIPv4(net.ParseIP(publicIP))
	if routed == nil {
		t.Skip("this host has no IPv4 route to a public address")
	}
	want := interfacesCarrying(t, routed)
	peer, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", 0, 0, true, "all", publicIP, nil,
	)
	if err != nil {
		t.Fatalf("create peer: %v", err)
	}
	defer peer.Close()
	if _, err := peer.Connection().AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	gatheringComplete := pion.GatheringCompletePromise(peer.Connection())
	offer, err := peer.Connection().CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := peer.Connection().SetLocalDescription(offer); err != nil {
		t.Fatalf("set local offer: %v", err)
	}
	select {
	case <-gatheringComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("ICE candidate gathering did not complete")
	}
	// Each gathered address has a socket of its own, so the advertised ports
	// count them (the SDP lists every candidate once per component).
	hosts := map[string]bool{}
	for _, line := range strings.Split(peer.Connection().LocalDescription().SDP, "\r\n") {
		fields := strings.Fields(line)
		if strings.HasPrefix(line, "a=candidate:") && len(fields) >= 8 && fields[7] == "host" {
			hosts[fields[4]+":"+fields[5]] = true
		}
	}
	if len(hosts) != want {
		t.Fatalf("host candidates = %v, want %d: one per interface carrying the routed address %s", hosts, want, routed)
	}
	for address := range hosts {
		if !strings.HasPrefix(address, publicIP+":") {
			t.Fatalf("host candidate %s is not advertised at %s", address, publicIP)
		}
	}
}

// interfacesCarrying counts the interfaces that are up and carry ip.
func interfacesCarrying(t *testing.T, ip net.IP) int {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatalf("list interfaces: %v", err)
	}
	count := 0
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			if network, ok := address.(*net.IPNet); ok && network.IP.Equal(ip) {
				count++
				break
			}
		}
	}
	if count == 0 {
		t.Fatalf("no interface carries the routed address %s", ip)
	}
	return count
}

// A remote candidate the agent accepts is probed with STUN from the media
// port, so addresses that can never be a browser are dropped whichever way
// they arrive. Private, unique-local and CGNAT addresses must stay: browsers
// on the server's LAN and relays on private networks use them.
func TestNewPeerDropsRemoteCandidatesThatCannotBeAPeer(t *testing.T) {
	t.Parallel()
	addresses := []struct {
		ip string
		// kept applies to a global or empty ICE_PUBLIC_IP, keptOnLoopback
		// to a loopback one.
		kept, keptOnLoopback bool
	}{
		{ip: "0.0.0.0"},
		{ip: "224.0.0.251"},
		{ip: "255.255.255.255"},
		{ip: "169.254.169.254"},
		{ip: "169.254.10.20"},
		{ip: "fe80::1"},
		{ip: "ff02::1"},
		{ip: "::"},
		{ip: "127.0.0.1", keptOnLoopback: true},
		{ip: "::1", keptOnLoopback: true},
		{ip: "192.168.1.20", kept: true, keptOnLoopback: true},
		{ip: "10.0.0.7", kept: true, keptOnLoopback: true},
		{ip: "100.64.0.9", kept: true, keptOnLoopback: true},
		{ip: "fd00::5", kept: true, keptOnLoopback: true},
		{ip: "203.0.113.5", kept: true, keptOnLoopback: true},
		{ip: "2001:db8::5", kept: true, keptOnLoopback: true},
	}
	for _, publicIP := range []string{"", "203.0.113.42", "127.0.0.1"} {
		t.Run("public IP "+publicIP, func(t *testing.T) {
			t.Parallel()
			sfu, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, publicIP)
			if err != nil {
				t.Fatalf("create SFU peer: %v", err)
			}
			defer sfu.Close()
			browser, err := pion.NewPeerConnection(pion.Configuration{})
			if err != nil {
				t.Fatalf("create browser peer: %v", err)
			}
			defer browser.Close()
			if _, err := browser.AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
				t.Fatalf("add audio transceiver: %v", err)
			}
			offer, err := browser.CreateOffer(nil)
			if err != nil {
				t.Fatalf("create offer: %v", err)
			}
			if err := sfu.SetRemoteOffer(offer.SDP); err != nil {
				t.Fatalf("set remote offer: %v", err)
			}
			if _, err := sfu.CreateAnswer(); err != nil {
				t.Fatalf("create answer: %v", err)
			}

			want := map[string]bool{}
			for index, address := range addresses {
				candidate := fmt.Sprintf("candidate:%d 1 udp 2130706431 %s %d typ host", index+1, address.ip, 40000+index)
				if err := sfu.AddICECandidate(candidate, nil, uint16Pointer(0)); err != nil {
					t.Fatalf("add candidate %s: %v", address.ip, err)
				}
				kept := address.kept
				if publicIP == "127.0.0.1" {
					kept = address.keptOnLoopback
				}
				want[net.ParseIP(address.ip).String()] = kept
			}

			// The agent adds each candidate on a goroutine of its own (the
			// forked ice agent.go:1002), so wait for the kept ones and then
			// give a dropped one the same time to show up.
			remote := func() map[string]bool {
				seen := map[string]bool{}
				for _, stat := range sfu.Connection().GetStats() {
					if candidate, ok := stat.(pion.ICECandidateStats); ok && candidate.Type == pion.StatsTypeRemoteCandidate {
						seen[net.ParseIP(candidate.IP).String()] = true
					}
				}
				return seen
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				seen := remote()
				missing := ""
				for ip, kept := range want {
					if kept && !seen[ip] {
						missing = ip
					}
				}
				if missing == "" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("remote candidate %s was dropped; remote candidates = %v", missing, seen)
				}
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(100 * time.Millisecond)
			for ip := range remote() {
				if !want[ip] {
					t.Errorf("remote candidate %s was accepted", ip)
				}
			}
		})
	}
}

func uint16Pointer(value uint16) *uint16 { return &value }

// Every SFU peer runs its ICE agent with mDNS disabled, not only one built
// with ICE_PUBLIC_IP under the "all" policy. pion's default (QueryOnly) opens
// mDNS sockets in each agent and starts a multicast query for every remote
// "<uuid>.local" candidate; disabled, the forked agent drops such a candidate
// at once with a warning (third_party/pion-ice/agent.go:1032-1035), logged
// at debug (pionFormatRules), which is what this test observes. The agent's
// own report of failing to open the mDNS sockets (mdns.go:89-114) also
// counts as a failure: it means mDNS was asked for and only the host's
// network turned it off.
func TestPeerDisablesMulticastDNSInEveryConfiguration(t *testing.T) {
	t.Parallel()
	const mdnsCandidate = "candidate:1 1 udp 2130706431 0f2c6a3e-5b1d-4f7a-9c2e-8d4b6a1e3f70.local 50000 typ host"
	tests := []struct {
		name     string
		publicIP string
		policy   string
	}{
		{name: "no public IP", publicIP: "", policy: "all"},
		{name: "no public IP relay only", publicIP: "", policy: "relay"},
		{name: "public IP", publicIP: "127.0.0.1", policy: "all"},
		{name: "public IP relay only", publicIP: "203.0.113.7", policy: "relay"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			output := &lockedBuffer{}
			logger := slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: slog.LevelDebug}))
			sfu, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
				nil, nil, "", "", 0, 0, true, test.policy, test.publicIP, logger,
			)
			if err != nil {
				t.Fatalf("create SFU peer: %v", err)
			}
			defer sfu.Close()
			browser, err := pion.NewPeerConnection(pion.Configuration{})
			if err != nil {
				t.Fatalf("create browser peer: %v", err)
			}
			defer browser.Close()
			if _, err := browser.AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
				t.Fatalf("add audio transceiver: %v", err)
			}
			offer, err := browser.CreateOffer(nil)
			if err != nil {
				t.Fatalf("create offer: %v", err)
			}
			if err := sfu.SetRemoteOffer(offer.SDP); err != nil {
				t.Fatalf("set remote offer: %v", err)
			}
			if _, err := sfu.CreateAnswer(); err != nil {
				t.Fatalf("create answer: %v", err)
			}
			if err := sfu.AddICECandidate(mdnsCandidate, nil, uint16Pointer(0)); err != nil {
				t.Fatalf("add mDNS candidate: %v", err)
			}

			// The agent opens its mDNS sockets when it is created and
			// decides about the candidate inside AddRemoteCandidate, before
			// AddICECandidate returns, so both records are already written.
			dropped := false
			for _, record := range output.records(t) {
				message, _ := record["message"].(string)
				switch {
				case strings.HasPrefix(message, "Remote mDNS candidate added, but mDNS is disabled"):
					dropped = true
					// Browsers send such a candidate routinely; it is
					// demoted from pion's warning (pionFormatRules).
					if record["level"] != "DEBUG" {
						t.Errorf("dropped mDNS candidate logged at %v, want DEBUG: %v", record["level"], record)
					}
				case strings.Contains(message, "Failed to enable mDNS"):
					t.Errorf("agent tried to open mDNS sockets: %v", record)
				}
			}
			if !dropped {
				t.Fatalf("remote .local candidate was not dropped as mDNS disabled; got %v", output.records(t))
			}
		})
	}
}

// TestPeerCapsSCTPMessageSize checks that the server peer's SCTP limits are
// in force: answering an offer with a data channel, it advertises
// sctpMaxMessageSize instead of pion's 64 KiB default.
func TestPeerCapsSCTPMessageSize(t *testing.T) {
	t.Parallel()
	server, err := NewPeer(nil)
	if err != nil {
		t.Fatalf("create server peer: %v", err)
	}
	defer server.Close()
	browser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	defer browser.Close()
	if _, err := browser.CreateDataChannel("probe", nil); err != nil {
		t.Fatalf("create data channel: %v", err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := server.SetRemoteOffer(offer.SDP); err != nil {
		t.Fatalf("set remote offer: %v", err)
	}
	answer, err := server.CreateAnswer()
	if err != nil {
		t.Fatalf("create answer: %v", err)
	}
	want := fmt.Sprintf("a=max-message-size:%d", sctpMaxMessageSize)
	if !strings.Contains(answer, want) {
		t.Fatalf("answer does not advertise %q:\n%s", want, answer)
	}
}
