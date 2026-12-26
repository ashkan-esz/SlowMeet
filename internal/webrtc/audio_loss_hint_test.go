package webrtc

import (
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

func TestAudioLossFraction(t *testing.T) {
	for _, tc := range []struct {
		loss10 int
		want   uint8
	}{
		{-1, 0},
		{0, 0},
		{1, 0},   // 0.1 % rounds to nothing
		{2, 1},   // 0.2 % is 0.512/256
		{20, 5},  // 2 %
		{50, 13}, // 5 %
		{100, 26},
		{101, 26}, // capped near 10 %
		{1000, 26},
	} {
		if got := audioLossFraction(tc.loss10); got != tc.want {
			t.Errorf("audioLossFraction(%d) = %d, want %d", tc.loss10, got, tc.want)
		}
	}
}

// hintedWrite binds an audio and a video stream to a fresh hint, sets loss10
// and returns what the hint's writer passes on for packets.
func hintedWrite(t *testing.T, loss10 int, packets ...rtcp.Packet) []rtcp.Packet {
	t.Helper()
	hint := newAudioLossHint()
	hint.BindRemoteStream(&interceptor.StreamInfo{SSRC: 1111, MimeType: pion.MimeTypeOpus}, nil)
	hint.BindRemoteStream(&interceptor.StreamInfo{SSRC: 2222, MimeType: pion.MimeTypeVP8}, nil)
	hint.set(loss10)
	var written []rtcp.Packet
	writer := hint.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		written = packets
		return 0, nil
	}))
	if _, err := writer.Write(packets, interceptor.Attributes{}); err != nil {
		t.Fatal(err)
	}
	return written
}

func receptionReport(ssrc uint32, fractionLost uint8) rtcp.ReceptionReport {
	return rtcp.ReceptionReport{
		SSRC: ssrc, FractionLost: fractionLost, TotalLost: 7,
		LastSequenceNumber: 70000, Jitter: 33, LastSenderReport: 0xabcd, Delay: 0x1234,
	}
}

// The hint raises only the fraction lost of the audio stream's block; the
// cumulative count, the highest sequence number, jitter and LSR/DLSR, which
// the browser's bandwidth estimate and RTT read, stay as measured.
func TestAudioLossHintRaisesOnlyAudioFractionLost(t *testing.T) {
	report := &rtcp.ReceiverReport{SSRC: 1, Reports: []rtcp.ReceptionReport{
		receptionReport(1111, 3), receptionReport(2222, 0),
	}}
	written := hintedWrite(t, 100, report)
	got := written[0].(*rtcp.ReceiverReport).Reports
	if want := receptionReport(1111, audioLossHintMaxFraction); got[0] != want {
		t.Errorf("audio block = %+v, want %+v", got[0], want)
	}
	if want := receptionReport(2222, 0); got[1] != want {
		t.Errorf("video block = %+v, want it untouched %+v", got[1], want)
	}
}

// A publisher whose own uplink loses more than its listeners keeps its own
// measurement.
func TestAudioLossHintKeepsHigherMeasuredLoss(t *testing.T) {
	report := &rtcp.ReceiverReport{Reports: []rtcp.ReceptionReport{receptionReport(1111, 60)}}
	written := hintedWrite(t, 100, report)
	if got := written[0].(*rtcp.ReceiverReport).Reports[0].FractionLost; got != 60 {
		t.Errorf("fraction lost = %d, want the measured 60", got)
	}
}

func TestAudioLossHintWithoutHintChangesNothing(t *testing.T) {
	report := &rtcp.ReceiverReport{Reports: []rtcp.ReceptionReport{receptionReport(1111, 0)}}
	written := hintedWrite(t, 0, report)
	if got := written[0].(*rtcp.ReceiverReport).Reports[0]; got != receptionReport(1111, 0) {
		t.Errorf("block = %+v, want it untouched", got)
	}
}

// Other RTCP the peer writes (congestion feedback, NACKs, PLIs, sender
// reports) passes through as it was.
func TestAudioLossHintPassesOtherPackets(t *testing.T) {
	pli := &rtcp.PictureLossIndication{MediaSSRC: 1111}
	sender := &rtcp.SenderReport{SSRC: 9, Reports: []rtcp.ReceptionReport{receptionReport(1111, 0)}}
	written := hintedWrite(t, 100, pli, sender)
	if written[0] != pli || written[1] != sender || sender.Reports[0].FractionLost != 0 {
		t.Errorf("written %+v, want the packets untouched", written)
	}
}

func TestAudioLossHintForgetsUnboundAudio(t *testing.T) {
	hint := newAudioLossHint()
	info := &interceptor.StreamInfo{SSRC: 1111, MimeType: pion.MimeTypeOpus}
	hint.BindRemoteStream(info, nil)
	hint.BindRemoteStream(info, nil)
	if !hint.isAudio(1111) {
		t.Fatal("bound audio stream not recognised")
	}
	hint.UnbindRemoteStream(info)
	if hint.isAudio(1111) {
		t.Fatal("unbound audio stream still recognised")
	}
}

// In the peer's interceptor chain the receiver reports pion writes pass
// through the hint: with a listener's 10 % download loss set, the report for
// a microphone that lost nothing on its way to the SFU says 26/256 lost and
// still counts no packet lost, and the camera's report says nothing lost.
func TestPeerChainReceiverReportsCarryAudioLossHint(t *testing.T) {
	_, registry, _, _, hint, _, err := newMediaEngineAndRegistry(&pion.SettingEngine{})
	if err != nil {
		t.Fatal(err)
	}
	built, err := registry.Build("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = built.Close() })
	reports := make(chan *rtcp.ReceiverReport, 16)
	built.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		for _, packet := range packets {
			if report, ok := packet.(*rtcp.ReceiverReport); ok {
				select {
				case reports <- report:
				default:
				}
			}
		}
		return 0, nil
	}))
	const audioSSRC, videoSSRC = 1111, 2222
	feed := func(info *interceptor.StreamInfo, step uint32) {
		var sequence uint16
		reader := built.BindRemoteStream(info, interceptor.RTPReaderFunc(func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
			sequence++
			packet := rtp.Packet{
				Header:  rtp.Header{Version: 2, PayloadType: info.PayloadType, SSRC: info.SSRC, SequenceNumber: sequence, Timestamp: uint32(sequence) * step},
				Payload: []byte{0x10, 1, 2, 3},
			}
			n, err := packet.MarshalTo(buf)
			return n, attributes, err
		}))
		buf := make([]byte, 1500)
		for range 50 {
			if _, _, err := reader.Read(buf, interceptor.Attributes{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	feed(&interceptor.StreamInfo{SSRC: audioSSRC, ClockRate: 48000, MimeType: pion.MimeTypeOpus, PayloadType: 111}, 960)
	feed(&interceptor.StreamInfo{SSRC: videoSSRC, ClockRate: 90000, MimeType: pion.MimeTypeVP8, PayloadType: 96}, 3000)
	hint.set(100)

	seen := map[uint32]rtcp.ReceptionReport{}
	deadline := time.After(3 * time.Second)
	for len(seen) < 2 {
		select {
		case report := <-reports:
			for _, block := range report.Reports {
				seen[block.SSRC] = block
			}
		case <-deadline:
			t.Fatalf("receiver reports seen for %v, want both streams", seen)
		}
	}
	if audio := seen[audioSSRC]; audio.FractionLost != audioLossHintMaxFraction || audio.TotalLost != 0 || audio.LastSequenceNumber != 50 {
		t.Errorf("audio report = %+v, want fraction lost %d with no packet counted lost and sequence 50", audio, audioLossHintMaxFraction)
	}
	if video := seen[videoSSRC]; video.FractionLost != 0 || video.TotalLost != 0 {
		t.Errorf("video report = %+v, want nothing lost", video)
	}
}
