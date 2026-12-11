package webrtc

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
)

// A client's "tcptype passive" candidate must not make the SFU dial out
// over TCP, also with IPv6 enabled (ipv4Only false), where the peer does
// not limit the network types to IPv4: each such candidate would become a
// TCP connection, from every local address, to an address the client
// chose. pion/webrtc leaves TCP out of its default network types today, so
// this guards against that default changing; with TCP4 and TCP6 configured
// and active ICE-TCP left on, the SFU dials.
func TestPeerDoesNotDialARemotePassiveTCPCandidate(t *testing.T) {
	t.Parallel()
	// The candidate names this listener, so a dial stays on this host and
	// shows up as an accepted connection.
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	dialed := make(chan struct{}, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
		dialed <- struct{}{}
	}()

	// A loopback public address keeps loopback candidates on both sides.
	sfu, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "127.0.0.1")
	if err != nil {
		t.Fatalf("create SFU peer: %v", err)
	}
	defer sfu.Close()
	var mu sync.Mutex
	var tcpCandidates []string
	sfu.OnICECandidate(func(candidate pion.ICECandidateInit) {
		if strings.Contains(strings.ToLower(candidate.Candidate), " tcp ") {
			mu.Lock()
			tcpCandidates = append(tcpCandidates, candidate.Candidate)
			mu.Unlock()
		}
	})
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
	gathered := pion.GatheringCompletePromise(sfu.Connection())
	if _, err := sfu.CreateAnswer(); err != nil {
		t.Fatalf("create answer: %v", err)
	}
	select {
	case <-gathered:
	case <-time.After(10 * time.Second):
		t.Fatal("ICE gathering did not complete")
	}

	port := listener.Addr().(*net.TCPAddr).Port
	candidate := fmt.Sprintf("candidate:1 1 tcp 1518280447 127.0.0.1 %d typ host tcptype passive", port)
	if err := sfu.AddICECandidate(candidate, nil, uint16Pointer(0)); err != nil {
		t.Fatalf("add candidate: %v", err)
	}
	// Without the fix the agent dials as soon as it adds the candidate, on
	// a goroutine of its own; a second is ample on loopback.
	select {
	case <-dialed:
		t.Fatal("the SFU opened a TCP connection to the client's passive TCP candidate")
	case <-time.After(time.Second):
	}
	mu.Lock()
	defer mu.Unlock()
	if len(tcpCandidates) != 0 {
		t.Fatalf("the SFU created local TCP candidates: %q", tcpCandidates)
	}
	if answer := sfu.Connection().LocalDescription().SDP; strings.Contains(strings.ToLower(answer), " tcp ") {
		t.Fatalf("the SFU's answer has a TCP candidate:\n%s", answer)
	}
}
