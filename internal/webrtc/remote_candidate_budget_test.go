package webrtc

import (
	"fmt"
	"strings"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
)

// maxRemoteCandidatesPerICEGeneration mirrors maxSignaledRemoteCandidates in
// third_party/pion-ice/remote_candidate_budget.go.
const maxRemoteCandidatesPerICEGeneration = 100

// withHostCandidates appends one a=candidate line per port to an SDP with a
// single media section, so they belong to it.
func withHostCandidates(sdp string, ports []int) string {
	var lines strings.Builder
	lines.WriteString(sdp)
	for index, port := range ports {
		fmt.Fprintf(&lines, "a=candidate:%d 1 udp 2130706431 127.0.0.1 %d typ host\r\n", index+1, port)
	}
	return lines.String()
}

func portRange(first, count int) []int {
	ports := make([]int, count)
	for i := range ports {
		ports[i] = first + i
	}
	return ports
}

func remoteCandidateCount(peer *Peer) int {
	count := 0
	for _, stat := range peer.Connection().GetStats() {
		if candidate, ok := stat.(pion.ICECandidateStats); ok && candidate.Type == pion.StatsTypeRemoteCandidate {
			count++
		}
	}
	return count
}

// waitForRemoteCandidates waits until the agent holds at least want remote
// candidates, then gives any surplus the same time to show up, and returns
// the count. The agent adds each candidate on a goroutine of its own (the
// forked ice agent.go:1002 in AddRemoteCandidate).
func waitForRemoteCandidates(t *testing.T, peer *Peer, want int) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for remoteCandidateCount(peer) < want {
		if time.Now().After(deadline) {
			t.Fatalf("remote candidates = %d, want %d", remoteCandidateCount(peer), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	return remoteCandidateCount(peer)
}

// Every remote candidate is paired with the SFU's local ones and probed with
// STUN from the media port until a pair is selected, so the ICE agent holds a
// bounded number per ICE generation whichever way they arrive: inside an
// offer, trickled after it, or queued by the hub and applied after it (the
// same AddICECandidate call). Candidates a same-ufrag renegotiation repeats
// are not charged again, and an ICE restart starts a fresh budget.
func TestPeerBoundsRemoteCandidatesPerICEGeneration(t *testing.T) {
	t.Parallel()
	// A loopback public address keeps loopback candidates, so the agent's
	// Binding Requests stay on this host.
	sfu, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, true, "127.0.0.1")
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
	negotiate := func(sdp string) {
		t.Helper()
		if err := sfu.SetRemoteOffer(sdp); err != nil {
			t.Fatalf("set remote offer: %v", err)
		}
		if _, err := sfu.CreateAnswer(); err != nil {
			t.Fatalf("create answer: %v", err)
		}
	}
	trickle := func(ports []int) {
		t.Helper()
		for _, port := range ports {
			candidate := fmt.Sprintf("candidate:%d 1 udp 2130706431 127.0.0.1 %d typ host", port, port)
			if err := sfu.AddICECandidate(candidate, nil, uint16Pointer(0)); err != nil {
				t.Fatalf("add candidate %d: %v", port, err)
			}
		}
	}

	// 200 candidates in the offer and 150 trickled after it.
	negotiate(withHostCandidates(offer.SDP, portRange(40000, 200)))
	trickle(portRange(41000, 150))
	if got := waitForRemoteCandidates(t, sfu, maxRemoteCandidatesPerICEGeneration); got != maxRemoteCandidatesPerICEGeneration {
		t.Fatalf("first ICE generation holds %d remote candidates, want %d", got, maxRemoteCandidatesPerICEGeneration)
	}

	// A browser-initiated ICE restart (new credentials) gets a fresh budget.
	restarted := strings.NewReplacer(
		"a=ice-ufrag:", "a=ice-ufrag:rst",
		"a=ice-pwd:", "a=ice-pwd:rst",
	).Replace(offer.SDP)
	restartOffer := withHostCandidates(restarted, portRange(42000, 30))
	negotiate(restartOffer)
	if got := waitForRemoteCandidates(t, sfu, 30); got != 30 {
		t.Fatalf("restarted ICE generation holds %d remote candidates, want 30", got)
	}

	// Renegotiations with the same credentials repeat the 30 candidates, as a
	// browser's description does for every candidate it already gathered. They
	// take no further slots: 70 of the next 100 trickled candidates still fit.
	for range 5 {
		negotiate(restartOffer)
	}
	trickle(portRange(43000, 100))
	if got := waitForRemoteCandidates(t, sfu, maxRemoteCandidatesPerICEGeneration); got != maxRemoteCandidatesPerICEGeneration {
		t.Fatalf("restarted ICE generation holds %d remote candidates after renegotiations, want %d",
			got, maxRemoteCandidatesPerICEGeneration)
	}
}
