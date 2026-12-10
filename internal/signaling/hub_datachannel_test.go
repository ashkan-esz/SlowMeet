package signaling

import (
	"errors"
	"strings"
	"testing"
	"time"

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

func TestRejectDataChannelOffer(t *testing.T) {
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
		{"audio, video and a data channel", withChannel, errDataChannelOffer},
		{"data channel only", browserOffer(t, nil, true), errDataChannelOffer},
		// Pion skips SCTP for a port-zero section that is not bundle-only,
		// but SlowMeet has no use for any application section.
		{"port-zero application section", strings.Replace(withChannel, "m=application 9 ", "m=application 0 ", 1), errDataChannelOffer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := rejectDataChannelOffer(tt.offer); !errors.Is(err, tt.wantErr) {
				t.Fatalf("rejectDataChannelOffer = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if err := rejectDataChannelOffer("not an sdp"); err == nil {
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
	if reply.Code != ErrorCodeOfferRejected || reply.Error != errDataChannelOffer.Error() {
		t.Fatalf("rejection = code %q error %q, want %q %q", reply.Code, reply.Error, ErrorCodeOfferRejected, errDataChannelOffer)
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
