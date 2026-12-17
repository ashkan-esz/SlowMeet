package webrtc

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
)

// audioLossHintMaxFraction caps the hint, as an RTCP fraction lost (x/256):
// 26/256 is about 10 %. It is what a listener's download needs from the
// publisher's Opus in-band FEC, and it stays under the 20 % libwebrtc clamps
// the encoder's loss rate to.
const audioLossHintMaxFraction = 26

// audioLossHint raises the loss the SFU reports to a participant for that
// participant's microphone, so its browser's Opus encoder adds in-band FEC
// for listeners whose download loses packets.
//
// The browser's Opus encoder takes its packet loss rate from the fraction
// lost of the receiver report block for its audio SSRC, and from nothing
// else (libwebrtc audio/channel_send.cc ChannelSend::OnReportBlockDataUpdated
// calls OnReceivedUplinkPacketLossFraction with report_block.fraction_lost();
// audio_encoder_opus.cc smooths it over about 10 s and passes it to libopus
// as OPUS_SET_PACKET_LOSS_PERC, which turns FEC on above 0). The only
// receiver reports a publisher gets for its audio come from this peer's
// report interceptor, which measures publisher-to-SFU loss: the listeners'
// own reports are not relayed (media.routeRTCPFeedback). A listener on a
// lossy download then got no FEC, and FEC is the only repair audio has (no
// audio NACK, no RED).
//
// The hint is the worst download loss among the publication's listeners,
// as the SFU measures it from their transport-cc feedback (downlinkMeter),
// set by the router (media.Router.RefreshAudioLossHints). This interceptor
// raises only the 8-bit FractionLost of report blocks for the peer's audio
// SSRCs to max(measured, hint). The cumulative lost count, the highest
// sequence number and LSR/DLSR are left as measured: the browser's
// send-side bandwidth estimate uses only the cumulative fields
// (call/rtp_transport_controller_send.cc OnReport), so video BWE and the
// audio target bitrate do not move, and the client's uplink loss display
// reads packetsLost, not fractionLost.
//
// It must be registered before pion's report interceptors: the last
// interceptor added wraps the others, so the receiver report writer's output
// then passes through this writer. Without a hint the writer passes every
// packet on untouched with one atomic load.
type audioLossHint struct {
	interceptor.NoOp
	// fraction is the hint as an RTCP fraction lost (x/256), 0 without one.
	fraction atomic.Uint32
	// audio is the set of the participant's audio SSRCs, copied on write:
	// streams are bound and unbound rarely, reports read it every second.
	audio   atomic.Pointer[[]uint32]
	audioMu sync.Mutex
}

func newAudioLossHint() *audioLossHint {
	return &audioLossHint{}
}

// NewInterceptor makes the hint its own factory: a registry is built for one
// peer connection, so the hint is that peer's.
func (h *audioLossHint) NewInterceptor(string) (interceptor.Interceptor, error) {
	return h, nil
}

// set stores the hint from a download loss in tenths of a percent; a
// negative or zero loss clears it.
func (h *audioLossHint) set(loss10 int) {
	h.fraction.Store(uint32(audioLossFraction(loss10)))
}

// audioLossFraction converts a loss in tenths of a percent to an RTCP
// fraction lost, rounded and capped at audioLossHintMaxFraction.
func audioLossFraction(loss10 int) uint8 {
	if loss10 <= 0 {
		return 0
	}
	fraction := (loss10*256 + 500) / 1000
	return uint8(min(fraction, audioLossHintMaxFraction))
}

// BindRemoteStream notes the participant's audio SSRCs.
func (h *audioLossHint) BindRemoteStream(info *interceptor.StreamInfo, reader interceptor.RTPReader) interceptor.RTPReader {
	if strings.HasPrefix(strings.ToLower(info.MimeType), "audio/") {
		h.updateAudio(func(ssrcs []uint32) []uint32 {
			for _, ssrc := range ssrcs {
				if ssrc == info.SSRC {
					return ssrcs
				}
			}
			return append(ssrcs, info.SSRC)
		})
	}
	return reader
}

// UnbindRemoteStream forgets an audio SSRC that ended.
func (h *audioLossHint) UnbindRemoteStream(info *interceptor.StreamInfo) {
	h.updateAudio(func(ssrcs []uint32) []uint32 {
		kept := ssrcs[:0]
		for _, ssrc := range ssrcs {
			if ssrc != info.SSRC {
				kept = append(kept, ssrc)
			}
		}
		return kept
	})
}

// updateAudio replaces the audio SSRC set with change applied to a copy.
func (h *audioLossHint) updateAudio(change func([]uint32) []uint32) {
	h.audioMu.Lock()
	defer h.audioMu.Unlock()
	var current []uint32
	if stored := h.audio.Load(); stored != nil {
		current = *stored
	}
	next := change(append([]uint32(nil), current...))
	h.audio.Store(&next)
}

func (h *audioLossHint) isAudio(ssrc uint32) bool {
	stored := h.audio.Load()
	if stored == nil {
		return false
	}
	for _, audio := range *stored {
		if audio == ssrc {
			return true
		}
	}
	return false
}

// BindRTCPWriter raises the fraction lost of the audio report blocks the
// peer sends. pion's receiver report interceptor builds a new report for
// every write, so the block is changed in place.
func (h *audioLossHint) BindRTCPWriter(writer interceptor.RTCPWriter) interceptor.RTCPWriter {
	return interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, attributes interceptor.Attributes) (int, error) {
		if hint := uint8(h.fraction.Load()); hint != 0 {
			for _, packet := range packets {
				if report, ok := packet.(*rtcp.ReceiverReport); ok {
					h.raise(report.Reports, hint)
				}
			}
		}
		return writer.Write(packets, attributes)
	})
}

func (h *audioLossHint) raise(blocks []rtcp.ReceptionReport, hint uint8) {
	for i := range blocks {
		if blocks[i].FractionLost < hint && h.isAudio(blocks[i].SSRC) {
			blocks[i].FractionLost = hint
		}
	}
}
