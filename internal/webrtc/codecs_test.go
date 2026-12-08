package webrtc

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	pion "github.com/pion/webrtc/v4"
)

// codecLines returns, per m-section of an SDP, the payload-type list of the
// m= line and the a=rtpmap and a=fmtp lines, in SDP order, plus every
// a=rtcp-fb line keyed by payload type.
func codecLines(sdp string) (payloads []string, maps []string, feedback map[string][]string) {
	feedback = map[string][]string{}
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "m="):
			fields := strings.Fields(line)
			payloads = append(payloads, fields[0]+" "+strings.Join(fields[3:], " "))
		case strings.HasPrefix(line, "a=rtpmap:"), strings.HasPrefix(line, "a=fmtp:"):
			maps = append(maps, line)
		case strings.HasPrefix(line, "a=rtcp-fb:"):
			payloadType, value, _ := strings.Cut(strings.TrimPrefix(line, "a=rtcp-fb:"), " ")
			feedback[payloadType] = append(feedback[payloadType], value)
		}
	}
	return payloads, maps, feedback
}

// The SFU offers only the codecs the router can forward (codecs.go), with
// pion's default payload types, fmtp and order. A change here changes what
// every browser can negotiate: check it against media.VideoCodecName,
// config's video codec list, and the pion version's RegisterDefaultCodecs.
func TestRegisteredCodecsArePinned(t *testing.T) {
	t.Parallel()
	peer, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "")
	if err != nil {
		t.Fatalf("create SFU peer: %v", err)
	}
	defer peer.Close()
	for _, kind := range []pion.RTPCodecType{pion.RTPCodecTypeAudio, pion.RTPCodecTypeVideo} {
		if _, err := peer.Connection().AddTransceiverFromKind(kind); err != nil {
			t.Fatalf("add %s transceiver: %v", kind, err)
		}
	}
	offer, err := peer.Connection().CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	payloads, maps, feedback := codecLines(offer.SDP)

	wantPayloads := []string{
		"m=audio 111",
		"m=video 96 97 102 103 106 107 127 125 45 46 98 99 112 113",
	}
	if !reflect.DeepEqual(payloads, wantPayloads) {
		t.Fatalf("m= payload lists = %q, want %q", payloads, wantPayloads)
	}
	h264 := "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id="
	wantMaps := []string{
		"a=rtpmap:111 opus/48000/2",
		"a=fmtp:111 minptime=10;useinbandfec=1",
		"a=rtpmap:96 VP8/90000",
		"a=rtpmap:97 rtx/90000", "a=fmtp:97 apt=96",
		"a=rtpmap:102 H264/90000", "a=fmtp:102 " + h264 + "42001f",
		"a=rtpmap:103 rtx/90000", "a=fmtp:103 apt=102",
		"a=rtpmap:106 H264/90000", "a=fmtp:106 " + h264 + "42e01f",
		"a=rtpmap:107 rtx/90000", "a=fmtp:107 apt=106",
		"a=rtpmap:127 H264/90000", "a=fmtp:127 " + h264 + "4d001f",
		"a=rtpmap:125 rtx/90000", "a=fmtp:125 apt=127",
		"a=rtpmap:45 AV1/90000",
		"a=rtpmap:46 rtx/90000", "a=fmtp:46 apt=45",
		"a=rtpmap:98 VP9/90000", "a=fmtp:98 profile-id=0",
		"a=rtpmap:99 rtx/90000", "a=fmtp:99 apt=98",
		"a=rtpmap:112 H264/90000", "a=fmtp:112 " + h264 + "64001f",
		"a=rtpmap:113 rtx/90000", "a=fmtp:113 apt=112",
	}
	if !reflect.DeepEqual(maps, wantMaps) {
		t.Fatalf("rtpmap/fmtp lines =\n%s\nwant\n%s", strings.Join(maps, "\n"), strings.Join(wantMaps, "\n"))
	}

	if strings.Contains(offer.SDP, "goog-remb") {
		t.Fatal("offer carries goog-remb, which nothing here generates or forwards")
	}
	wantVideoFeedback := []string{"ccm fir", "nack", "nack pli", "transport-cc"}
	for _, payloadType := range []string{"96", "102", "106", "127", "45", "98", "112"} {
		got := append([]string(nil), feedback[payloadType]...)
		sort.Strings(got)
		if !reflect.DeepEqual(got, wantVideoFeedback) {
			t.Fatalf("rtcp-fb for payload type %s = %q, want %q", payloadType, got, wantVideoFeedback)
		}
	}
	if got := feedback["111"]; !reflect.DeepEqual(got, []string{"transport-cc"}) {
		t.Fatalf("rtcp-fb for Opus = %q, want [transport-cc]", got)
	}
}

// A browser that prefers a codec the router cannot forward (H.265, VP9
// profile 2, H.264 packetization-mode=0, 8 kHz audio) gets an answer without
// it, so it sends one the router forwards instead.
func TestSFUAnswerDropsUnforwardableCodecs(t *testing.T) {
	t.Parallel()
	mediaEngine := &pion.MediaEngine{}
	register := func(kind pion.RTPCodecType, mimeType string, clockRate uint32, channels uint16, fmtp string, payloadType pion.PayloadType) {
		t.Helper()
		codec := pion.RTPCodecParameters{
			RTPCodecCapability: pion.RTPCodecCapability{
				MimeType: mimeType, ClockRate: clockRate, Channels: channels, SDPFmtpLine: fmtp,
			},
			PayloadType: payloadType,
		}
		if kind == pion.RTPCodecTypeVideo && mimeType != pion.MimeTypeRTX {
			codec.RTCPFeedback = []pion.RTCPFeedback{{Type: "goog-remb"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}
		}
		if err := mediaEngine.RegisterCodec(codec, kind); err != nil {
			t.Fatalf("register %s: %v", mimeType, err)
		}
	}
	// Preference order: everything the SFU must refuse first.
	register(pion.RTPCodecTypeAudio, pion.MimeTypePCMU, 8000, 0, "", 0)
	register(pion.RTPCodecTypeAudio, pion.MimeTypeG722, 8000, 0, "", 9)
	register(pion.RTPCodecTypeAudio, pion.MimeTypeOpus, 48000, 2, "minptime=10;useinbandfec=1", 111)
	register(pion.RTPCodecTypeVideo, pion.MimeTypeH265, 90000, 0, "", 116)
	register(pion.RTPCodecTypeVideo, pion.MimeTypeVP9, 90000, 0, "profile-id=2", 100)
	register(pion.RTPCodecTypeVideo, pion.MimeTypeH264, 90000, 0,
		"level-asymmetry-allowed=1;packetization-mode=0;profile-level-id=42e01f", 108)
	register(pion.RTPCodecTypeVideo, pion.MimeTypeVP8, 90000, 0, "", 96)
	register(pion.RTPCodecTypeVideo, pion.MimeTypeRTX, 90000, 0, "apt=96", 97)

	browser, err := pion.NewAPI(pion.WithMediaEngine(mediaEngine)).NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	defer browser.Close()
	for _, kind := range []pion.RTPCodecType{pion.RTPCodecTypeAudio, pion.RTPCodecTypeVideo} {
		if _, err := browser.AddTransceiverFromKind(kind,
			pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionSendonly}); err != nil {
			t.Fatalf("add %s transceiver: %v", kind, err)
		}
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create browser offer: %v", err)
	}

	sfu, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "")
	if err != nil {
		t.Fatalf("create SFU peer: %v", err)
	}
	defer sfu.Close()
	if err := sfu.SetRemoteOffer(offer.SDP); err != nil {
		t.Fatalf("set browser offer: %v", err)
	}
	answer, err := sfu.Connection().CreateAnswer(nil)
	if err != nil {
		t.Fatalf("create answer: %v", err)
	}
	payloads, _, feedback := codecLines(answer.SDP)
	want := []string{"m=audio 111", "m=video 96 97"}
	if !reflect.DeepEqual(payloads, want) {
		t.Fatalf("answer payload lists = %q, want %q\n%s", payloads, want, answer.SDP)
	}
	for _, value := range feedback["96"] {
		if value == "goog-remb" {
			t.Fatalf("answer negotiated goog-remb for VP8:\n%s", answer.SDP)
		}
	}
}
