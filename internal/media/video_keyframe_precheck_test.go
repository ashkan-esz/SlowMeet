package media

import (
	"math/rand"
	"testing"

	"github.com/pion/rtp/codecs"
)

// startsKeyFrameFullParse is the VP8 and VP9 payload check as it was before
// the header-byte prechecks were added. It is the reference the prechecked
// startsKeyFrameOfKind must agree with.
func startsKeyFrameFullParse(kind keyFrameCodec, payload []byte) bool {
	if len(payload) == 0 {
		return false
	}
	switch kind {
	case keyFrameCodecVP8:
		var packet codecs.VP8Packet
		picture, err := packet.Unmarshal(payload)
		return err == nil && payload[0]&0x48 == 0 && packet.S == 1 && packet.PID == 0 &&
			len(picture) >= 6 && picture[0]&0x01 == 0 &&
			picture[3] == 0x9d && picture[4] == 0x01 && picture[5] == 0x2a
	case keyFrameCodecVP9:
		var packet codecs.VP9Packet
		if _, err := packet.Unmarshal(payload); err != nil {
			return false
		}
		return packet.B && !packet.P && packet.SID == 0
	}
	return false
}

func TestStartsKeyFrameOfKindPrecheckMatchesFullParse(t *testing.T) {
	// Tails that follow the first byte: empty, a valid VP8 keyframe start
	// code and frame tag, and seeded random bytes of lengths 0..40.
	tails := [][]byte{
		{},
		{0x00, 0x00, 0x00, 0x9d, 0x01, 0x2a, 0x10, 0x00, 0x20, 0x00},
		{0x10, 0x02, 0x00, 0x9d, 0x01, 0x2a},
		{0x00, 0x00, 0x00, 0x9d, 0x01},
	}
	rng := rand.New(rand.NewSource(1))
	for n := 1; n <= 40; n++ {
		for i := 0; i < 4; i++ {
			tail := make([]byte, n)
			rng.Read(tail)
			tails = append(tails, tail)
		}
	}

	kinds := []keyFrameCodec{keyFrameCodecVP8, keyFrameCodecVP9}
	checked, keyframes := 0, 0
	for _, kind := range kinds {
		for first := 0; first < 256; first++ {
			for _, tail := range tails {
				payload := append([]byte{byte(first)}, tail...)
				want := startsKeyFrameFullParse(kind, payload)
				got := startsKeyFrameOfKind(kind, payload)
				if got != want {
					t.Fatalf("kind %d payload % x: prechecked = %v, full parse = %v",
						kind, payload, got, want)
				}
				checked++
				if want {
					keyframes++
				}
			}
		}
	}
	if keyframes == 0 {
		t.Fatal("no payload was classified as a keyframe; the corpus does not exercise the true branch")
	}
	t.Logf("checked %d payloads, %d classified as keyframe starts", checked, keyframes)
}
