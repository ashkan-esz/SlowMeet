package signaling

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pion/sdp/v3"
)

// errApplicationSection is the reason sent back for an offer or answer with
// a data channel section.
var errApplicationSection = errors.New("description has a data channel (m=application) section, which this server does not accept")

// sdpCandidateKeys returns the distinct a=candidate lines of an offer or
// answer as remoteCandidateKey values. A browser repeats the candidates it has
// gathered in each media section and in each renegotiation of the same ICE
// generation, so each candidate is listed once and the budget counts it once.
func sdpCandidateKeys(sdp string) []string {
	var keys []string
	seen := make(map[string]struct{})
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if !strings.HasPrefix(line, "a=candidate:") {
			continue
		}
		key := remoteCandidateKey(line)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	return keys
}

// rejectApplicationSection returns an error for a browser offer or answer
// that has an m=application section. The SFU only forwards RTP, and
// SlowMeet's client never opens a data channel on its server peer (its one
// data channel is the browser-to-browser relay probe in web/js/app.js). Pion
// starts an SCTP association for any remote description with an application
// section whose port is not zero (pion/webrtc/v4@v4.2.23
// peerconnection.go:3128-3133, startSCTP at peerconnection.go:1936); that
// association, its buffers and the data channels the remote opens on it are
// state a client could make the server hold for nothing.
//
// Both remote description types reach that start. A browser offer does
// through SetRemoteOffer. So does an answer to a server renegotiation offer:
// pion does not check that an answer's media sections match the local offer,
// and on a renegotiation it is the offerer for it queues startRTP with the
// answer (peerconnection.go:1398-1406), so an answer that appends an
// application section starts SCTP although the server never offered one.
// The hub checks every remote description with this before pion sees it.
// A port-zero section is refused too: it is no use to SlowMeet either, and
// refusing every application section keeps the rule simple.
//
// Pion recognises the section by the exact media name "application"
// (constants.go:35, sdp.go:1117), so this does too. A description that does
// not parse is refused here; pion's SetRemoteDescription parses it with the
// same UnmarshalString (peerconnection.go:1247, sessiondescription.go:51) and
// would refuse it anyway.
func rejectApplicationSection(description string) error {
	var desc sdp.SessionDescription
	if err := desc.UnmarshalString(description); err != nil {
		return fmt.Errorf("parse session description: %w", err)
	}
	for _, media := range desc.MediaDescriptions {
		if media.MediaName.Media == "application" {
			return errApplicationSection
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
