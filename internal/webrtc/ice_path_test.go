package webrtc

import (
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
	server.OnSelectedCandidatePairChange(func(path ICEPath) { paths <- path })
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
