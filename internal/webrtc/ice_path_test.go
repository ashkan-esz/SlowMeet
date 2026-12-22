package webrtc

import (
	"net"
	"strings"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
)

// The handler must run on the first selection and again after an ICE
// restart, describing the pair the transport reports as selected. The
// server logs the path from it, so a missed selection is a path change the
// log never shows.
func TestOnSelectedCandidatePairChangeReportsEverySelection(t *testing.T) {
	t.Parallel()
	server, err := NewPeerWithConfiguration(pion.Configuration{})
	if err != nil {
		t.Fatalf("server peer: %v", err)
	}
	client, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		_ = server.Close()
		t.Fatalf("client peer: %v", err)
	}
	pair := &restartPair{server: server, client: client, stopStreaming: make(chan struct{})}
	defer pair.close()

	paths := make(chan ICEPath, 8)
	// Set before negotiation, as the hub does, so the first selection is
	// not missed.
	server.OnSelectedCandidatePairChange(func(path ICEPath, _ bool) { paths <- path })
	if _, err := server.Connection().CreateDataChannel("path", nil); err != nil {
		t.Fatalf("data channel: %v", err)
	}

	awaitPath := func(stage string) ICEPath {
		t.Helper()
		select {
		case path := <-paths:
			return path
		case <-time.After(10 * time.Second):
			t.Fatalf("no selected pair reported %s", stage)
			return ICEPath{}
		}
	}
	wantSelected := func(stage string, got ICEPath) {
		t.Helper()
		selected, err := server.Connection().SCTP().Transport().ICETransport().GetSelectedCandidatePair()
		if err != nil || selected == nil {
			t.Fatalf("selected pair unavailable %s: %v", stage, err)
		}
		if want := newICEPath(selected); got != want {
			t.Fatalf("reported path %s = %+v, selected pair is %+v", stage, got, want)
		}
		if got.LocalType != "host" || got.RemoteType == "" || got.Protocol != "udp" ||
			(got.Family != "ipv4" && got.Family != "ipv6") || got.Relayed() {
			t.Fatalf("loopback path %s = %+v, want a direct host udp path with a known family", stage, got)
		}
	}

	pair.offerFromServer(t, false, 0)
	wantSelected("on connect", awaitPath("on connect"))
	// Only a report made for the restarted session may pass the second
	// check.
	for len(paths) > 0 {
		<-paths
	}

	pair.offerFromServer(t, true, 0)
	wantSelected("after the ICE restart", awaitPath("after the ICE restart"))
}

func TestNewICEPath(t *testing.T) {
	t.Parallel()
	candidate := func(typ pion.ICECandidateType, protocol pion.ICEProtocol, address string) *pion.ICECandidate {
		return &pion.ICECandidate{Typ: typ, Protocol: protocol, Address: address}
	}
	for _, test := range []struct {
		name    string
		pair    *pion.ICECandidatePair
		want    ICEPath
		relayed bool
	}{
		{
			name: "direct ipv4 udp",
			pair: pion.NewICECandidatePair(
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, "203.0.113.7"),
				candidate(pion.ICECandidateTypeSrflx, pion.ICEProtocolUDP, "198.51.100.9")),
			want: ICEPath{LocalType: "host", RemoteType: "srflx", Protocol: "udp", Family: "ipv4"},
		},
		{
			name: "browser relay over ipv6 tcp",
			pair: pion.NewICECandidatePair(
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolTCP, "2001:db8::1"),
				candidate(pion.ICECandidateTypeRelay, pion.ICEProtocolTCP, "2001:db8::2")),
			want:    ICEPath{LocalType: "host", RemoteType: "relay", Protocol: "tcp", Family: "ipv6"},
			relayed: true,
		},
		{
			name: "server relay",
			pair: pion.NewICECandidatePair(
				candidate(pion.ICECandidateTypeRelay, pion.ICEProtocolUDP, "203.0.113.7"),
				candidate(pion.ICECandidateTypePrflx, pion.ICEProtocolUDP, "198.51.100.9")),
			want:    ICEPath{LocalType: "relay", RemoteType: "prflx", Protocol: "udp", Family: "ipv4"},
			relayed: true,
		},
		{
			name: "ipv4-mapped local address",
			pair: pion.NewICECandidatePair(
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, "::ffff:203.0.113.7"),
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, "198.51.100.9")),
			want: ICEPath{LocalType: "host", RemoteType: "host", Protocol: "udp", Family: "ipv4"},
		},
		{
			name: "unparsable local falls back to remote",
			pair: pion.NewICECandidatePair(
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, ""),
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, "2001:db8::2")),
			want: ICEPath{LocalType: "host", RemoteType: "host", Protocol: "udp", Family: "ipv6"},
		},
		{
			name: "mdns names only",
			pair: pion.NewICECandidatePair(
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, "a.local"),
				candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, "b.local")),
			want: ICEPath{LocalType: "host", RemoteType: "host", Protocol: "udp", Family: "unknown"},
		},
		{
			name: "no pair",
			want: ICEPath{Family: "unknown"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := newICEPath(test.pair)
			if got != test.want {
				t.Fatalf("newICEPath = %+v, want %+v", got, test.want)
			}
			if got.Relayed() != test.relayed {
				t.Fatalf("Relayed = %t, want %t", got.Relayed(), test.relayed)
			}
		})
	}
}

func TestReplacesPrflxRemote(t *testing.T) {
	t.Parallel()
	candidate := func(typ pion.ICECandidateType, protocol pion.ICEProtocol, port uint16) *pion.ICECandidate {
		return &pion.ICECandidate{Typ: typ, Protocol: protocol, Address: "198.51.100.9", Port: port}
	}
	local := &pion.ICECandidate{Typ: pion.ICECandidateTypeHost, Protocol: pion.ICEProtocolUDP, Address: "203.0.113.7", Port: 50000}
	otherLocal := &pion.ICECandidate{Typ: pion.ICECandidateTypeHost, Protocol: pion.ICEProtocolUDP, Address: "203.0.113.7", Port: 50001}
	learned := candidate(pion.ICECandidateTypePrflx, pion.ICEProtocolUDP, 40000)
	signaledRelay := candidate(pion.ICECandidateTypeRelay, pion.ICEProtocolUDP, 40000)
	signaledHost := candidate(pion.ICECandidateTypeHost, pion.ICEProtocolUDP, 40000)
	for _, test := range []struct {
		name       string
		prev, next *pion.ICECandidatePair
		want       bool
	}{
		{
			name: "signaled relay replaces the prflx remote",
			prev: pion.NewICECandidatePair(local, learned),
			next: pion.NewICECandidatePair(local, signaledRelay),
			want: true,
		},
		{
			name: "signaled host replaces the prflx remote",
			prev: pion.NewICECandidatePair(local, learned),
			next: pion.NewICECandidatePair(local, signaledHost),
			want: true,
		},
		{name: "first selection", next: pion.NewICECandidatePair(local, signaledRelay)},
		{
			name: "another local candidate",
			prev: pion.NewICECandidatePair(local, learned),
			next: pion.NewICECandidatePair(otherLocal, signaledRelay),
		},
		{
			name: "previous remote was signaled",
			prev: pion.NewICECandidatePair(local, signaledHost),
			next: pion.NewICECandidatePair(local, signaledRelay),
		},
		{
			name: "another remote port",
			prev: pion.NewICECandidatePair(local, learned),
			next: pion.NewICECandidatePair(local, candidate(pion.ICECandidateTypeRelay, pion.ICEProtocolUDP, 40002)),
		},
		{
			name: "another remote protocol",
			prev: pion.NewICECandidatePair(local, learned),
			next: pion.NewICECandidatePair(local, candidate(pion.ICECandidateTypeRelay, pion.ICEProtocolTCP, 40000)),
		},
		{
			name: "remote learned again",
			prev: pion.NewICECandidatePair(local, learned),
			next: pion.NewICECandidatePair(local, candidate(pion.ICECandidateTypePrflx, pion.ICEProtocolUDP, 40000)),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := replacesPrflxRemote(test.prev, test.next); got != test.want {
				t.Fatalf("replacesPrflxRemote = %t, want %t", got, test.want)
			}
		})
	}
}

// When the browser's address is first learned from its checks and its
// candidate is signaled afterwards, the agent swaps the signaled candidate
// into the selected pair and announces the pair again. The handler must say
// so: the hub leaves a pending relay rotation's flag to the rotation's own
// pair.
func TestOnSelectedCandidatePairChangeReportsPrflxReplacement(t *testing.T) {
	t.Parallel()
	// Loopback only: a source address NAT rewrites (Docker's, for a socket on
	// one of its bridges) matches no signaled candidate, so a pair on it is
	// never replaced.
	server, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, true, "127.0.0.1")
	if err != nil {
		t.Fatalf("server peer: %v", err)
	}
	defer func() { _ = server.Close() }()
	clientSettings := pion.SettingEngine{}
	clientSettings.SetIncludeLoopbackCandidate(true)
	clientSettings.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	client, err := pion.NewAPI(pion.WithSettingEngine(clientSettings)).NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("client peer: %v", err)
	}
	defer func() { _ = client.Close() }()

	type selection struct {
		path          ICEPath
		prflxReplaced bool
	}
	selections := make(chan selection, 8)
	server.OnSelectedCandidatePairChange(func(path ICEPath, prflxReplaced bool) {
		selections <- selection{path, prflxReplaced}
	})
	awaitSelection := func(stage string) selection {
		t.Helper()
		select {
		case s := <-selections:
			return s
		case <-time.After(10 * time.Second):
			t.Fatalf("no selected pair reported %s", stage)
			return selection{}
		}
	}
	if _, err := server.Connection().CreateDataChannel("path", nil); err != nil {
		t.Fatalf("data channel: %v", err)
	}

	serverGathered := pion.GatheringCompletePromise(server.Connection())
	if _, err := server.CreateOffer(false); err != nil {
		t.Fatalf("server offer: %v", err)
	}
	<-serverGathered
	if err := client.SetRemoteDescription(*server.Connection().LocalDescription()); err != nil {
		t.Fatalf("client set offer: %v", err)
	}
	clientGathered := pion.GatheringCompletePromise(client)
	answer, err := client.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("client answer: %v", err)
	}
	if err := client.SetLocalDescription(answer); err != nil {
		t.Fatalf("client set answer: %v", err)
	}
	<-clientGathered
	// The answer goes without its candidates, which are signaled only once
	// the server has selected the pair it learned from the client's checks.
	var kept, candidates []string
	var mid string
	for _, line := range strings.Split(client.LocalDescription().SDP, "\r\n") {
		switch {
		case strings.HasPrefix(line, "a=candidate:"):
			candidates = append(candidates, strings.TrimPrefix(line, "a="))
			continue
		case line == "a=end-of-candidates":
			continue
		case strings.HasPrefix(line, "a=mid:"):
			mid = strings.TrimPrefix(line, "a=mid:")
		}
		kept = append(kept, line)
	}
	if len(candidates) == 0 {
		t.Fatal("client answer has no candidates")
	}
	if err := server.SetRemoteAnswer(strings.Join(kept, "\r\n")); err != nil {
		t.Fatalf("server set answer: %v", err)
	}

	first := awaitSelection("on connect")
	if first.path.RemoteType != "prflx" || first.prflxReplaced {
		t.Fatalf("first selection = %+v, want a learned prflx remote that replaces nothing", first)
	}
	for _, candidate := range candidates {
		if err := server.AddICECandidate(candidate, &mid, nil); err != nil {
			t.Fatalf("add client candidate %q: %v", candidate, err)
		}
	}
	replacement := awaitSelection("after the client's candidates were signaled")
	want := first.path
	want.RemoteType = "host"
	if !replacement.prflxReplaced || replacement.path != want {
		t.Fatalf("selection after signaling = %+v, want path %+v reported as a prflx replacement", replacement, want)
	}
}
