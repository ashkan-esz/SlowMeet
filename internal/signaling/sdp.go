package signaling

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pion/sdp/v3"
)

// errDataChannelOffer is the reason sent back for an offer with a data
// channel section.
var errDataChannelOffer = errors.New("offer has a data channel (m=application) section, which this server does not accept")

// rejectDataChannelOffer returns an error for a browser offer that has an
// m=application section. The SFU only forwards RTP, and SlowMeet's client
// never opens a data channel on its server peer (its one data channel is the
// browser-to-browser relay probe in web/js/app.js). Pion starts an SCTP
// association for any remote description with an application section whose
// port is not zero (pion/webrtc/v4@v4.2.23 peerconnection.go:3128-3133,
// startSCTP at peerconnection.go:1936); that association, its buffers and
// the data channels the remote opens on it are state a client could make the
// server hold for nothing. Refusing the offer before pion sees it keeps SCTP
// from ever starting. A port-zero section is refused too: it is no use to
// SlowMeet either, and refusing every application section keeps the rule
// simple.
//
// Pion recognises the section by the exact media name "application"
// (constants.go:35, sdp.go:1117), so this does too. An offer that does not
// parse is refused here; pion's SetRemoteDescription parses it with the same
// UnmarshalString (peerconnection.go:1247, sessiondescription.go:51) and
// would refuse it anyway.
func rejectDataChannelOffer(offer string) error {
	var desc sdp.SessionDescription
	if err := desc.UnmarshalString(offer); err != nil {
		return fmt.Errorf("parse offer: %w", err)
	}
	for _, media := range desc.MediaDescriptions {
		if media.MediaName.Media == "application" {
			return errDataChannelOffer
		}
	}
	return nil
}

// enableOpusDTX adds usedtx=1 to the Opus format parameters of an SDP the
// server sends to a browser. A browser applies the remote description's Opus
// parameters to its own encoder, so this makes every participant send
// discontinuous audio: about one small comfort-noise packet every 400 ms while
// silent or muted instead of 50 full packets per second.
//
// In a meeting most participants are silent most of the time, and every audio
// packet is forwarded to every other participant, so audio is most of the
// packets the SFU (and a TURN relay in front of it) handles and a large share
// of what a slow downlink has to carry.
//
// Only Opus carries useinbandfec, which is how its fmtp line is recognised
// without tracking payload types.
func enableOpusDTX(sdp string) string {
	if !strings.Contains(sdp, "useinbandfec=1") {
		return sdp
	}
	var out strings.Builder
	out.Grow(len(sdp) + 64)
	for len(sdp) > 0 {
		line := sdp
		if end := strings.IndexByte(sdp, '\n'); end >= 0 {
			line = sdp[:end+1]
		}
		sdp = sdp[len(line):]
		body := strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(body, "a=fmtp:") && strings.Contains(body, "useinbandfec=1") &&
			!strings.Contains(body, "usedtx=") {
			out.WriteString(body)
			out.WriteString(";usedtx=1")
			out.WriteString(line[len(body):])
			continue
		}
		out.WriteString(line)
	}
	return out.String()
}

// outboundSDP applies the client's SDP adjustments to a description the
// server is about to send. The server's own local description is unchanged.
func (c *client) outboundSDP(sdp string) string {
	if c.opusDTX {
		return enableOpusDTX(sdp)
	}
	return sdp
}
