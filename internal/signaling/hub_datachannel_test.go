package signaling

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
	internalwebrtc "SlowMeet/internal/webrtc"
	"github.com/gorilla/websocket"
	pion "github.com/pion/webrtc/v4"
)

// browserOffer builds the offer of a pion peer standing in for a browser,
// with one transceiver per kind and, when dataChannel is set, a data channel.
func browserOffer(t *testing.T, kinds []pion.RTPCodecType, dataChannel bool) string {
	t.Helper()
	browser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	t.Cleanup(func() { _ = browser.Close() })
	for _, kind := range kinds {
		if _, err := browser.AddTransceiverFromKind(kind); err != nil {
			t.Fatalf("add %s transceiver: %v", kind, err)
		}
	}
	if dataChannel {
		if _, err := browser.CreateDataChannel("chat", nil); err != nil {
			t.Fatalf("create data channel: %v", err)
		}
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	return offer.SDP
}

func TestRejectApplicationSection(t *testing.T) {
	t.Parallel()
	audioVideo := []pion.RTPCodecType{pion.RTPCodecTypeAudio, pion.RTPCodecTypeVideo}
	withChannel := browserOffer(t, audioVideo, true)
	if !strings.Contains(withChannel, "m=application ") {
		t.Fatalf("pion offer with a data channel has no application section:\n%s", withChannel)
	}
	tests := []struct {
		name    string
		offer   string
		wantErr error
	}{
		{"audio and video", browserOffer(t, audioVideo, false), nil},
		{"audio only", browserOffer(t, []pion.RTPCodecType{pion.RTPCodecTypeAudio}, false), nil},
		{"audio, video and a data channel", withChannel, errApplicationSection},
		{"data channel only", browserOffer(t, nil, true), errApplicationSection},
		// Pion skips SCTP for a port-zero section that is not bundle-only,
		// but SlowMeet has no use for any application section.
		{"port-zero application section", strings.Replace(withChannel, "m=application 9 ", "m=application 0 ", 1), errApplicationSection},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := rejectApplicationSection(tt.offer); !errors.Is(err, tt.wantErr) {
				t.Fatalf("rejectApplicationSection = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if err := rejectApplicationSection("not an sdp"); err == nil {
		t.Fatal("an unparseable offer was accepted")
	}
}

// awaitOfferReply returns the first answer or offer error the participant
// receives after mark.
func (p *testParticipant) awaitOfferReply(t *testing.T, mark int) Message {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		for _, msg := range p.events[mark:] {
			if msg.Type == TypeAnswer || (msg.Type == TypeError && msg.RequestType == TypeOffer) {
				p.mu.Unlock()
				return msg
			}
		}
		p.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no reply to the offer")
	return Message{}
}

// TestHubRejectsDataChannelOffer sends the hub a browser offer with a data
// channel: it is refused with the offer_rejected error instead of answered,
// so the server never starts SCTP, and a later audio/video offer on the same
// connection is still answered.
func TestHubRejectsDataChannelOffer(t *testing.T) {
	t.Parallel()
	_, socketURL := newFourSeatHub(t, time.Minute)
	participant := joinTestParticipant(t, socketURL, "Ada", "")
	audioVideo := []pion.RTPCodecType{pion.RTPCodecTypeAudio, pion.RTPCodecTypeVideo}

	mark := participant.mark()
	if err := participant.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeOffer, SDP: browserOffer(t, audioVideo, true)}); err != nil {
		t.Fatalf("send data channel offer: %v", err)
	}
	reply := participant.awaitOfferReply(t, mark)
	if reply.Type != TypeError {
		t.Fatalf("data channel offer was answered:\n%s", reply.SDP)
	}
	if reply.Code != ErrorCodeOfferRejected || reply.Error != errApplicationSection.Error() {
		t.Fatalf("rejection = code %q error %q, want %q %q", reply.Code, reply.Error, ErrorCodeOfferRejected, errApplicationSection)
	}

	mark = participant.mark()
	if err := participant.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeOffer, SDP: browserOffer(t, audioVideo, false)}); err != nil {
		t.Fatalf("send audio/video offer: %v", err)
	}
	reply = participant.awaitOfferReply(t, mark)
	if reply.Type != TypeAnswer {
		t.Fatalf("audio/video offer after the refused one = %+v, want an answer", reply)
	}
	if strings.Contains(reply.SDP, "m=application") {
		t.Fatalf("answer has an application section:\n%s", reply.SDP)
	}
}

// bundleGroup matches the BUNDLE group line of an SDP.
var bundleGroup = regexp.MustCompile(`(?m)^a=group:BUNDLE[^\r\n]*`)

// withAppendedApplicationSection returns an answer with a data channel
// section appended and added to the BUNDLE group, as a client that controls
// its own SDP could send in reply to an offer that has none.
func withAppendedApplicationSection(t *testing.T, answer string) string {
	t.Helper()
	if !bundleGroup.MatchString(answer) {
		t.Fatalf("answer has no BUNDLE group:\n%s", answer)
	}
	answer = bundleGroup.ReplaceAllStringFunc(answer, func(line string) string { return line + " dc" })
	return answer + "m=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\n" +
		"c=IN IP4 0.0.0.0\r\n" +
		"a=mid:dc\r\n" +
		"a=sctp-port:5000\r\n" +
		"a=setup:active\r\n"
}

// TestHubRejectsDataChannelAnswer answers a server renegotiation offer with
// an answer that appends a data channel section. Pion does not check an
// answer's sections against its offer and would start SCTP for it, so the
// hub must refuse the answer before pion sees it: the client gets the answer
// error and the server peer keeps its offer pending, with no application
// section in its remote description. Like any answer pion itself refuses,
// the refusal leaves that offer pending; a browser never sends such an
// answer, so only the client that sent it is affected.
func TestHubRejectsDataChannelAnswer(t *testing.T) {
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
	browser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	defer browser.Close()
	if _, err := browser.AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add browser audio transceiver: %v", err)
	}

	hub := NewHub(meeting.New(2), config.NewStore(config.Config{}), slog.Default())
	c := &client{
		conn:             serverConn,
		peer:             serverPeer,
		participant:      meeting.Participant{ID: "receiver"},
		negotiationReady: true,
	}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	startTestWriter(t, c)

	// The browser's first offer, answered by the server.
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create browser offer: %v", err)
	}
	if err := browser.SetLocalDescription(offer); err != nil {
		t.Fatalf("set browser offer: %v", err)
	}
	<-pion.GatheringCompletePromise(browser)
	hub.handleWebRTCMessage(c, Message{Version: ProtocolVersion, Type: TypeOffer, SDP: browser.LocalDescription().SDP})
	var answer Message
	readTestMessage(t, browserConn, &answer)
	if answer.Type != TypeAnswer {
		t.Fatalf("reply to the browser offer = %+v, want an answer", answer)
	}
	if err := browser.SetRemoteDescription(pion.SessionDescription{Type: pion.SDPTypeAnswer, SDP: answer.SDP}); err != nil {
		t.Fatalf("set server answer: %v", err)
	}

	// The server renegotiates, and the browser's answer gets a data channel
	// section appended.
	if err := hub.sendOffer(c, false); err != nil {
		t.Fatalf("send server offer: %v", err)
	}
	var serverOffer Message
	readTestMessage(t, browserConn, &serverOffer)
	if serverOffer.Type != TypeOffer {
		t.Fatalf("server negotiation message = %+v, want an offer", serverOffer)
	}
	if err := browser.SetRemoteDescription(pion.SessionDescription{Type: pion.SDPTypeOffer, SDP: serverOffer.SDP}); err != nil {
		t.Fatalf("set server offer: %v", err)
	}
	reply, err := browser.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("create answer to server offer: %v", err)
	}
	if err := browser.SetLocalDescription(reply); err != nil {
		t.Fatalf("set browser answer: %v", err)
	}
	<-pion.GatheringCompletePromise(browser)
	munged := withAppendedApplicationSection(t, browser.LocalDescription().SDP)
	hub.handleWebRTCMessage(c, Message{Version: ProtocolVersion, Type: TypeAnswer, SDP: munged})
	var refusal Message
	readTestMessage(t, browserConn, &refusal)
	if refusal.Type != TypeError || refusal.RequestType != TypeAnswer || refusal.Error != errApplicationSection.Error() {
		t.Fatalf("reply to the data channel answer = %+v, want the %q answer error", refusal, errApplicationSection)
	}
	connection := serverPeer.Connection()
	if remote := connection.RemoteDescription(); remote == nil || strings.Contains(remote.SDP, "m=application") {
		t.Fatalf("server remote description after the refused answer has an application section:\n%v", remote)
	}
	if state := connection.SignalingState(); state != pion.SignalingStateHaveLocalOffer {
		t.Fatalf("server signaling state after the refused answer = %s, want %s", state, pion.SignalingStateHaveLocalOffer)
	}
}
