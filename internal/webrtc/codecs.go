package webrtc

import (
	"strconv"

	pion "github.com/pion/webrtc/v4"
)

// registerForwardableCodecs registers only the codecs the router can
// forward, in place of pion's RegisterDefaultCodecs (webrtc/v4@v4.2.23
// mediaengine.go:64-236). The negotiated set is the remote offer intersected
// with this list (mediaengine.go:664-700), so a codec left out here is never
// negotiated:
//
//   - G722, PCMU and PCMA: 8 kHz audio. The audio path assumes 48 kHz Opus
//     (media.audioRebase).
//   - H.265 and VP9 profile 2: media.VideoCodecName names them "video/h265"
//     and "vp9-profile-2", which no room can allow, so a publisher that
//     picked one was never forwarded. Without them the browser falls back to
//     a codec the router forwards.
//   - H.264 packetization-mode=0: browsers send mode 1. Without a mode-0
//     entry, Bind's MIME-only fallback (track_local_static.go:95-98) cannot
//     put a mode-1 stream on a mode-0 payload type.
//   - goog-remb: nothing here generates REMB, and the router drops relayed
//     REMB (media/router.go, rtcpRelayScratch.route). Transport-cc, which
//     ConfigureTWCCSenderWithOptions adds, is the congestion feedback.
//
// Every kept entry has pion's default payload type, fmtp and relative order,
// so an exact match still lands on the same payload type as before. A video
// m-section in a server offer, and in the browser's answer to it, is about
// half its default size. TestRegisteredCodecsArePinned pins the list; check
// it against mediaengine.go when the pion version is bumped.
func registerForwardableCodecs(mediaEngine *pion.MediaEngine) error {
	opus := pion.RTPCodecParameters{
		RTPCodecCapability: pion.RTPCodecCapability{
			MimeType: pion.MimeTypeOpus, ClockRate: 48000, Channels: 2,
			SDPFmtpLine: "minptime=10;useinbandfec=1",
		},
		PayloadType: 111,
	}
	if err := mediaEngine.RegisterCodec(opus, pion.RTPCodecTypeAudio); err != nil {
		return err
	}

	video := func(mimeType, fmtp string, payloadType pion.PayloadType) pion.RTPCodecParameters {
		return pion.RTPCodecParameters{
			RTPCodecCapability: pion.RTPCodecCapability{
				MimeType: mimeType, ClockRate: 90000, SDPFmtpLine: fmtp,
				RTCPFeedback: []pion.RTCPFeedback{
					{Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"},
				},
			},
			PayloadType: payloadType,
		}
	}
	h264 := func(profileLevelID string, payloadType pion.PayloadType) pion.RTPCodecParameters {
		return video(pion.MimeTypeH264,
			"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id="+profileLevelID, payloadType)
	}
	for _, entry := range []struct {
		codec pion.RTPCodecParameters
		rtx   pion.PayloadType
	}{
		{video(pion.MimeTypeVP8, "", 96), 97},
		{h264("42001f", 102), 103},
		{h264("42e01f", 106), 107},
		{h264("4d001f", 127), 125},
		{video(pion.MimeTypeAV1, "", 45), 46},
		{video(pion.MimeTypeVP9, "profile-id=0", 98), 99},
		{h264("64001f", 112), 113},
	} {
		if err := mediaEngine.RegisterCodec(entry.codec, pion.RTPCodecTypeVideo); err != nil {
			return err
		}
		rtx := pion.RTPCodecParameters{
			RTPCodecCapability: pion.RTPCodecCapability{
				MimeType: pion.MimeTypeRTX, ClockRate: 90000,
				SDPFmtpLine: "apt=" + strconv.Itoa(int(entry.codec.PayloadType)),
			},
			PayloadType: entry.rtx,
		}
		if err := mediaEngine.RegisterCodec(rtx, pion.RTPCodecTypeVideo); err != nil {
			return err
		}
	}
	return nil
}
