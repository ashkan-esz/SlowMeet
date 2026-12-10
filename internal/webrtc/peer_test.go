package webrtc

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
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
