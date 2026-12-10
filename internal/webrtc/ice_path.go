package webrtc

import (
	"net/netip"

	pion "github.com/pion/webrtc/v4"
)

// ICEPath is what the server logs about a selected candidate pair: the kind
// of path, without the addresses and ports. Participant addresses stay out
// of the server log; the path kind is what tells a direct connection from
// one through a TURN relay.
type ICEPath struct {
	// LocalType and RemoteType are the candidate types: host, srflx, prflx
	// or relay. A remote prflx candidate was learned from a connectivity
	// check before (or instead of) the browser signaling it, so it can be
	// the browser's relay address.
	LocalType  string
	RemoteType string
	// Protocol is the transport between the server and the remote
	// candidate: udp or tcp.
	Protocol string
	// Family is ipv4 or ipv6, or unknown when the address does not parse.
	Family string
}

// Relayed reports whether either end of the pair is a known TURN relay
// candidate.
func (p ICEPath) Relayed() bool {
	return p.LocalType == pion.ICECandidateTypeRelay.String() ||
		p.RemoteType == pion.ICECandidateTypeRelay.String()
}

// iceAddressFamily names the family of a candidate address. The server never
// gathers mDNS host candidates (it never sets MulticastDNSModeQueryAndGather;
// pion/webrtc/v4@v4.2.23 icegatherer.go:237-243), so its local candidates
// carry an IP; a remote mDNS name does not parse and reads as unknown.
func iceAddressFamily(address string) string {
	addr, err := netip.ParseAddr(address)
	switch {
	case err != nil:
		return "unknown"
	case addr.Unmap().Is4():
		return "ipv4"
	default:
		return "ipv6"
	}
}

func newICEPath(pair *pion.ICECandidatePair) ICEPath {
	path := ICEPath{Family: "unknown"}
	if pair == nil || pair.Local == nil || pair.Remote == nil {
		return path
	}
	path.LocalType = pair.Local.Typ.String()
	path.RemoteType = pair.Remote.Typ.String()
	path.Protocol = pair.Local.Protocol.String()
	// pion/ice only pairs candidates of one network type, udp4 with udp4 and
	// tcp6 with tcp6 (third_party/pion-ice/agent.go:1354), so the local
	// address names the family of the pair; the remote one is the fallback
	// for a local address that does not parse.
	path.Family = iceAddressFamily(pair.Local.Address)
	if path.Family == "unknown" {
		path.Family = iceAddressFamily(pair.Remote.Address)
	}
	return path
}

// OnSelectedCandidatePairChange sets what runs each time ICE selects a
// candidate pair: on the first connection and again on every ICE restart
// and renomination. The patched pion/ice keeps one agent across restarts
// (third_party/pion-ice/agent.go:2166) and announces every selection
// (agent.go:812), and pion/webrtc forwards each one to this handler
// (pion/webrtc/v4@v4.2.23 icetransport.go:132-141, 280-288), so registering
// once covers the whole connection. The library calls it one selection at a
// time on its own goroutine (third_party/pion-ice/agent_handlers.go:159), so
// the handler should only log or store, not block.
//
// The ICE transport is reached through the SCTP transport because pion
// exposes it nowhere else; it exists from NewPeerConnection on, whether or
// not a data channel is ever opened.
func (p *Peer) OnSelectedCandidatePairChange(handler func(ICEPath)) {
	p.connection.SCTP().Transport().ICETransport().OnSelectedCandidatePairChange(func(pair *pion.ICECandidatePair) {
		handler(newICEPath(pair))
	})
}
