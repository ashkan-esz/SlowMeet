package signaling

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
	internalwebrtc "SlowMeet/internal/webrtc"
	"github.com/gorilla/websocket"
	pion "github.com/pion/webrtc/v4"
)

// candidateString is the trickled form of the i-th distinct host candidate.
func candidateString(i int) string {
	return fmt.Sprintf("candidate:%d 1 udp 2122 192.0.2.%d %d typ host", i, i%250+1, 10000+i)
}

// candidateLines returns the a=candidate lines of the candidates from..from+count-1.
func candidateLines(from, count int) string {
	var b strings.Builder
	for i := from; i < from+count; i++ {
		fmt.Fprintf(&b, "a=%s\r\n", candidateString(i))
	}
	return b.String()
}

// TestApplyRemoteAnswerRefusesSDPCandidatesOverBudget covers the answer path:
// an answer whose a=candidate lines exceed the generation's budget is refused
// before it reaches the peer, and the generation's state is untouched.
func TestApplyRemoteAnswerRefusesSDPCandidatesOverBudget(t *testing.T) {
	t.Parallel()
	c := &client{}
	peer := &restartSignalingPeer{}
	sdp := "v=0\r\na=ice-ufrag:first\r\n" + candidateLines(0, maxRemoteCandidatesPerGeneration+1)

	if err := applyRemoteAnswer(c, peer, sdp); !errors.Is(err, errTooManyRemoteCandidates) {
		t.Fatalf("answer with %d candidates: error = %v, want %v", maxRemoteCandidatesPerGeneration+1, err, errTooManyRemoteCandidates)
	}
	if peer.remoteAnswer != "" {
		t.Fatal("refused answer reached the peer")
	}
	if c.remoteDescription || c.remoteCandidates != 0 || c.remoteICEUfrag != "" {
		t.Fatalf("refused answer changed the generation: remoteDescription=%v candidates=%d ufrag=%q",
			c.remoteDescription, c.remoteCandidates, c.remoteICEUfrag)
	}
}

// TestRemoteCandidateBudgetCountsDistinctCandidatesAcrossRoutes checks normal
// renegotiation: a browser repeats the candidates it already trickled in its
// SDP, in every media section, so duplicates must not use up the budget. It
// also checks that the SDP, trickle and renegotiation share one count.
func TestRemoteCandidateBudgetCountsDistinctCandidatesAcrossRoutes(t *testing.T) {
	t.Parallel()
	c := &client{}
	peer := &restartSignalingPeer{}
	sdpWith := func(lines string) string { return "v=0\r\na=ice-ufrag:first\r\n" + lines }

	// Sixty candidates, each listed in two media sections.
	first := sdpWith(candidateLines(0, 60) + candidateLines(0, 60))
	if err := applyRemoteAnswer(c, peer, first); err != nil {
		t.Fatalf("apply first answer: %v", err)
	}
	if c.remoteCandidates != 60 {
		t.Fatalf("candidates after the first answer = %d, want 60 distinct", c.remoteCandidates)
	}

	// A renegotiation with the same ICE credentials repeats them all.
	if err := applyRemoteAnswer(c, peer, first); err != nil {
		t.Fatalf("apply repeated renegotiation answer: %v", err)
	}
	if c.remoteCandidates != 60 {
		t.Fatalf("candidates after a repeated renegotiation = %d, want 60", c.remoteCandidates)
	}

	// A trickled duplicate of a counted candidate is still accepted and not
	// counted again.
	c.negotiationMu.Lock()
	err := addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate, Candidate: candidateString(5)})
	c.negotiationMu.Unlock()
	if err != nil {
		t.Fatalf("trickled duplicate: %v", err)
	}
	if c.remoteCandidates != 60 {
		t.Fatalf("candidates after a trickled duplicate = %d, want 60", c.remoteCandidates)
	}

	// Forty new candidates fill the generation exactly; the next is refused.
	if err := applyRemoteAnswer(c, peer, sdpWith(candidateLines(0, 100))); err != nil {
		t.Fatalf("apply renegotiation with forty new candidates: %v", err)
	}
	if c.remoteCandidates != maxRemoteCandidatesPerGeneration {
		t.Fatalf("candidates = %d, want %d", c.remoteCandidates, maxRemoteCandidatesPerGeneration)
	}
	peerBefore := peer.remoteAnswer
	if err := applyRemoteAnswer(c, peer, sdpWith(candidateLines(500, 1))); !errors.Is(err, errTooManyRemoteCandidates) {
		t.Fatalf("answer with one candidate past the budget: error = %v, want %v", err, errTooManyRemoteCandidates)
	}
	if peer.remoteAnswer != peerBefore {
		t.Fatal("refused answer reached the peer")
	}
	c.negotiationMu.Lock()
	err = addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate, Candidate: candidateString(501)})
	c.negotiationMu.Unlock()
	if !errors.Is(err, errTooManyRemoteCandidates) {
		t.Fatalf("trickle past the budget: error = %v, want %v", err, errTooManyRemoteCandidates)
	}
}

// TestQueuedCandidatesCountTowardGenerationBudget covers the queue (#11): the
// candidates queued before the description count as they are applied, after
// the description's own lines, and the rest of the queue is dropped once the
// budget is used up. The end-of-candidates marker still passes.
func TestQueuedCandidatesCountTowardGenerationBudget(t *testing.T) {
	t.Parallel()
	c := &client{}
	peer := &restartSignalingPeer{}
	const queued = 150
	for i := 0; i < queued; i++ {
		if err := addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate, Candidate: candidateString(i)}); err != nil {
			t.Fatalf("queue candidate %d: %v", i, err)
		}
	}
	if err := addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate}); err != nil {
		t.Fatalf("queue end-of-candidates: %v", err)
	}

	// Sixty candidates arrive in the description itself, so forty queued
	// candidates are the most the generation can still take.
	sdp := "v=0\r\na=ice-ufrag:first\r\n" + candidateLines(1000, 60)
	if err := applyRemoteAnswer(c, peer, sdp); err != nil {
		t.Fatalf("apply answer with queued candidates: %v", err)
	}
	if got := len(c.pendingCandidates); got != 0 {
		t.Fatalf("pending candidates after apply = %d, want 0", got)
	}
	if c.remoteCandidates != maxRemoteCandidatesPerGeneration {
		t.Fatalf("candidates after apply = %d, want %d", c.remoteCandidates, maxRemoteCandidatesPerGeneration)
	}
	var applied []string
	for _, candidate := range peer.candidates {
		if candidate != "" {
			applied = append(applied, candidate)
		}
	}
	if len(applied) != 40 {
		t.Fatalf("queued candidates applied = %d, want 40", len(applied))
	}
	if applied[0] != candidateString(0) || applied[39] != candidateString(39) {
		t.Fatalf("applied queue = %v..%v, want the first forty in order", applied[0], applied[39])
	}
	if peer.candidates[len(peer.candidates)-1] != "" {
		t.Fatal("end-of-candidates marker was not applied after the queue")
	}

	c.negotiationMu.Lock()
	err := addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate, Candidate: candidateString(2000)})
	c.negotiationMu.Unlock()
	if !errors.Is(err, errTooManyRemoteCandidates) {
		t.Fatalf("trickle after the queue used the budget: error = %v, want %v", err, errTooManyRemoteCandidates)
	}
}

// TestRemoteCandidateBudgetResetsOnNewICEGeneration checks that a new ICE
// username fragment starts an empty budget, so a restart is not refused for
// the previous generation's candidates.
func TestRemoteCandidateBudgetResetsOnNewICEGeneration(t *testing.T) {
	t.Parallel()
	c := &client{}
	peer := &restartSignalingPeer{}
	if err := applyRemoteAnswer(c, peer, "v=0\r\na=ice-ufrag:first\r\n"+candidateLines(0, maxRemoteCandidatesPerGeneration)); err != nil {
		t.Fatalf("apply first answer: %v", err)
	}
	if err := applyRemoteAnswer(c, peer, "v=0\r\na=ice-ufrag:second\r\n"+candidateLines(maxRemoteCandidatesPerGeneration, maxRemoteCandidatesPerGeneration)); err != nil {
		t.Fatalf("apply restarted answer with a full budget of new candidates: %v", err)
	}
	if c.remoteCandidates != maxRemoteCandidatesPerGeneration {
		t.Fatalf("candidates in the new generation = %d, want %d", c.remoteCandidates, maxRemoteCandidatesPerGeneration)
	}
}

// TestClientOfferWithCandidatesOverBudgetIsRefused covers the offer path with
// a real pion peer: an offer carrying more a=candidate lines than the budget
// is refused with an error, never applied to the peer, and the browser can
// offer again.
func TestClientOfferWithCandidatesOverBudgetIsRefused(t *testing.T) {
	t.Parallel()
	serverConnections := make(chan *websocket.Conn, 1)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()
	browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browserConn.Close()
	serverConn := <-serverConnections
	defer serverConn.Close()

	serverPeer, err := internalwebrtc.NewPeer(nil)
	if err != nil {
		t.Fatalf("create server peer: %v", err)
	}
	defer serverPeer.Close()

	// Extra candidate lines go right after the first m= line, so the offer
	// stays well formed and only its candidate count is over the budget.
	offer := browserOffer(t, []pion.RTPCodecType{pion.RTPCodecTypeAudio}, false)
	lines := strings.SplitAfter(offer, "\r\n")
	var b strings.Builder
	injected := false
	for _, line := range lines {
		b.WriteString(line)
		if !injected && strings.HasPrefix(line, "m=") {
			b.WriteString(candidateLines(0, maxRemoteCandidatesPerGeneration+1))
			injected = true
		}
	}
	if !injected {
		t.Fatal("browser offer has no media section to carry candidates")
	}

	hub := NewHub(meeting.New(3), config.NewStore(config.Config{}), slog.Default())
	c := &client{
		conn:             serverConn,
		peer:             serverPeer,
		negotiationReady: true,
	}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	startTestWriter(t, c)

	hub.handleWebRTCMessage(c, Message{Version: ProtocolVersion, Type: TypeOffer, SDP: b.String()})
	var reply Message
	readTestMessage(t, browserConn, &reply)
	if reply.Type != TypeError || reply.Code != ErrorCodeOfferRejected || reply.RequestType != TypeOffer {
		t.Fatalf("reply to the over-budget offer = %+v, want an offer-rejected error", reply)
	}
	if !strings.Contains(reply.Error, errTooManyRemoteCandidates.Error()) {
		t.Fatalf("error = %q, want it to name the candidate limit", reply.Error)
	}
	if serverPeer.Connection().RemoteDescription() != nil {
		t.Fatal("refused offer was applied to the server peer")
	}
	c.negotiationMu.Lock()
	remoteDescription, counted := c.remoteDescription, c.remoteCandidates
	c.negotiationMu.Unlock()
	if remoteDescription || counted != 0 {
		t.Fatalf("refused offer changed the generation: remoteDescription=%v candidates=%d", remoteDescription, counted)
	}
}
