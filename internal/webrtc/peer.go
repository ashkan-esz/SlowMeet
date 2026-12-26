package webrtc

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	ice "github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/report"
	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/logging"
	"github.com/pion/rtcp"
	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/netroute"
	"SlowMeet/internal/tickgrid"
)

// MaxNacksPerLostPacket is how often the server asks a publisher again for
// one packet it did not get. The library's generator asks every 100 ms for as
// long as the packet is among the last 512 it expects, without limit, and it
// does not see the resend arrive (that comes on the retransmission stream),
// so it kept asking for packets it already had. Measured with three cameras
// of about 110 kbps on 10 % upload loss: each sender resent 839 to 898 kbps
// and the viewer got 10 of 45 frames a second with 62 s of frozen picture in
// 30 s; and when a camera went off afterwards the last missing packets were
// asked for ten times a second for good (49 to 1332 kbps of resends from a
// participant sending no video, for the two minutes watched). With a limit
// of 2, 3, 4 or 8 that tail is gone; during the loss a sender resent 14 to
// 25 kbps at 2, 24 to 53 at 4, 60 to 108 at 8, and the viewer's picture was
// not worse than without a limit in any run (15.5 fps and 29 s frozen at 2;
// 10 fps and 51 s at 8). Runs of 2, 3 and 4 could not be told apart by
// picture then, and it was 2. That was a camera of a packet a frame, before
// the server passed resends on (B26, B28). With a camera of 650 kbps, five
// packets a frame, the packets that two requests leave unrepaired (one lost
// packet in a hundred at 10 % loss) each freeze a viewer for about three
// seconds, until its browser asks for a keyframe. Three cameras, what the
// viewer got of 45 frames a second: at 10 % loss 34 to 37 with 2, 42 to 43
// with 3, 45 with 4 (20 to 27 s, 10 to 14 s, 7 to 10 s frozen); at 20 %
// loss 22 with 2 and 42 with 3. A sender resent 119 to 142 kbps at 2, 155
// to 208 at 3, 217 to 256 at 4 of a stream of about 1000. On a link that
// is full (300 kbit and 8 %) the three could not be told apart. It was 3
// then: most of the gain for a third more resends, every further request
// being mostly duplicates.
//
// The server's own generator (nack_generator.go) is told when a resend has
// arrived and asks again only for what is still missing, so a further
// request costs something only when it is needed (B30). With it a sender
// on 10 % loss resent 65 to 92 kbps whether the limit was 3, 4 or 5, and
// the viewer got 42 to 43 frames a second at 3, 43 to 45 at 4, 45 at 5 with
// no keyframe asked for; on a round trip of 160 ms 40 at 3 and 45 at 5; at
// 20 % loss 33 at 3 and 40 at 5. It is 5. The limit itself stays for the
// packets that never come: the last ones of a camera that was turned off.
const MaxNacksPerLostPacket = 5

type Peer struct {
	connection *pion.PeerConnection
	closeOnce  sync.Once
	ciphers    *cipherReport
	// downlink measures what reaches the participant of what this peer
	// sends (downlink_meter.go).
	downlink *downlinkMeter
	// nacks asks the participant again for the packets of its streams that
	// did not arrive (nack_generator.go). Nil in a peer built without it.
	nacks *nackGenerator
	// audioLoss raises the loss reported for the participant's microphone
	// to its listeners' download loss (audio_loss_hint.go). Nil in a peer
	// built without it.
	audioLoss *audioLossHint
	// rtxWake wakes a track's reader when a resend comes on its
	// retransmission stream (rtx_wake.go). Nil in a peer built without it.
	rtxWake *rtxWake
	// resendLimit bounds the resends the participant can draw
	// (resend_limit.go). Nil in a peer built without it.
	resendLimit *resendLimiter
	// streams is the buffer factory that bounds the read streams the
	// library keeps for the participant (stream_guard.go). Nil in a peer
	// built without it.
	streams       *streamGuard
	onStreamLimit atomic.Pointer[func(kind string, streams int)]
	// logger is the participant's logger (never nil in a peer built by
	// newPeerWithAddresses).
	logger *slog.Logger
	// closedByServer is set by Close before the connection is closed, so a
	// connection-state handler that sees PeerConnectionStateClosed can tell
	// a close this server asked for from one the library made on its own
	// when the participant sent DTLS close_notify.
	closedByServer atomic.Bool
	// dtlsFailed latches a failed DTLS handshake. The transport's own state
	// cannot be read for this afterwards: the library closes the connection
	// right after a failed handshake (see watchDTLS), which moves it on to
	// closed.
	dtlsFailed    atomic.Bool
	onDTLSFailure atomic.Pointer[func(iceConnected bool)]
}

func NewPeer(iceServers []string) (*Peer, error) {
	configuration := pion.Configuration{}
	for _, server := range iceServers {
		configuration.ICEServers = append(configuration.ICEServers, pion.ICEServer{URLs: []string{server}})
	}
	return NewPeerWithConfiguration(configuration)
}

func NewPeerWithTURN(iceServers []string, turnURL, username, password string) (*Peer, error) {
	return NewPeerWithTURNAndPortRange(iceServers, turnURL, username, password, 0, 0)
}

func NewPeerWithTURNAndPortRange(iceServers []string, turnURL, username, password string, portMin, portMax int) (*Peer, error) {
	var turnURLs []string
	if turnURL != "" {
		turnURLs = []string{turnURL}
	}
	return NewPeerWithTURNURLsAndPortRange(iceServers, turnURLs, username, password, portMin, portMax, false)
}

func NewPeerWithTURNURLsAndPortRange(iceServers, turnURLs []string, username, password string, portMin, portMax int, ipv4Only bool) (*Peer, error) {
	return NewPeerWithTURNURLsAndPortRangeAndPolicy(iceServers, turnURLs, username, password, portMin, portMax, ipv4Only, "all")
}

func NewPeerWithTURNURLsAndPortRangeAndPolicy(iceServers, turnURLs []string, username, password string, portMin, portMax int, ipv4Only bool, transportPolicy string) (*Peer, error) {
	return NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		iceServers, turnURLs, username, password, portMin, portMax, ipv4Only, transportPolicy, "", nil,
	)
}

// NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP builds the SFU's peer
// for one participant. What pion logs for it goes to logger, which should
// carry the participant's id (pion_logging.go); nil uses slog.Default().
func NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(iceServers, turnURLs []string, username, password string, portMin, portMax int, ipv4Only bool, transportPolicy, publicIP string, logger *slog.Logger) (*Peer, error) {
	return NewPeerWithTURNURLsAndPortRangeAndPolicyAndAddresses(
		iceServers, turnURLs, username, password, portMin, portMax, ipv4Only, transportPolicy, publicIP, "", logger,
	)
}

// NewPeerWithTURNURLsAndPortRangeAndPolicyAndAddresses also takes localIP, the
// address behind publicIP when publicIP is not one of this host's own (1:1
// NAT): the peer then gathers IPv4 candidates only there. Empty asks the
// routing table which address that is (hostGatherFilter).
func NewPeerWithTURNURLsAndPortRangeAndPolicyAndAddresses(iceServers, turnURLs []string, username, password string, portMin, portMax int, ipv4Only bool, transportPolicy, publicIP, localIP string, logger *slog.Logger) (*Peer, error) {
	configuration := pion.Configuration{}
	switch transportPolicy {
	case "", "all":
		configuration.ICETransportPolicy = pion.ICETransportPolicyAll
	case "relay":
		configuration.ICETransportPolicy = pion.ICETransportPolicyRelay
	default:
		return nil, fmt.Errorf("ICE transport policy must be all or relay")
	}
	configuration.ICEServers = ICEServersFor(iceServers, turnURLs, username, password)
	return newPeerWithAddresses(configuration, portMin, portMax, ipv4Only, publicIP, localIP, logger)
}

// ICEServersFor builds the ICE server list a peer is configured with: one
// entry per STUN URL, then one TURN entry carrying the credentials when there
// are TURN URLs. Peer construction and RefreshICEServers both use it, so a
// refreshed list matches what the peer was created with.
func ICEServersFor(stunURLs, turnURLs []string, username, password string) []pion.ICEServer {
	var servers []pion.ICEServer
	for _, server := range stunURLs {
		servers = append(servers, pion.ICEServer{URLs: []string{server}})
	}
	if len(turnURLs) > 0 {
		servers = append(servers, pion.ICEServer{
			URLs:       append([]string(nil), turnURLs...),
			Username:   username,
			Credential: password,
		})
	}
	return servers
}

// RefreshICEServers replaces the peer's ICE servers, for example with TURN
// credentials issued after the peer was created, so that the next ICE restart
// gathers relay candidates with them. Every other configuration field is kept,
// as pion requires them to stay unchanged.
func (p *Peer) RefreshICEServers(iceServers []pion.ICEServer) error {
	if p == nil || p.connection == nil {
		return fmt.Errorf("refresh ICE servers: no peer connection")
	}
	configuration := p.connection.GetConfiguration()
	configuration.ICEServers = iceServers
	if err := p.connection.SetConfiguration(configuration); err != nil {
		return fmt.Errorf("refresh ICE servers: %w", err)
	}
	return nil
}

func NewPeerWithConfiguration(configuration pion.Configuration) (*Peer, error) {
	return NewPeerWithPortRange(configuration, 0, 0)
}

func NewPeerWithPortRange(configuration pion.Configuration, portMin, portMax int) (*Peer, error) {
	return newPeerWithPortRange(configuration, portMin, portMax, false, "")
}

// newMediaEngineAndRegistry registers the codecs the router can forward
// (codecs.go) and replicates pion's RegisterDefaultInterceptors
// (webrtc/v4@v4.2.30 interceptor.go:33-74, including its logger wiring and
// the default logger fallback of api.go:40-42) minus the stats interceptor
// (interceptor.go:69). The recorder data the stats interceptor collects is
// consumed only by PeerConnection.GetStats, which nothing in this application
// calls (the SR/RR report interceptors keep their own per-stream state), while
// it adds a full rtp.Header clone plus a mutex critical section to every
// outgoing packet, mutex-and-counter work to every inbound packet, and an
// O(streams) walk under a shared mutex to every RTCP batch. The skipped step
// touches no MediaEngine state, so header extensions and feedback
// negotiation are unchanged; TestCustomRegistrySDPMatchesDefaultInterceptors
// pins every non-codec SDP line against a default-construction peer, and
// TestRegisteredCodecsArePinned pins the codec lines. Re-verify this recipe
// against interceptor.go if the pion version is ever bumped.
func newMediaEngineAndRegistry(settingEngine *pion.SettingEngine) (*pion.MediaEngine, *interceptor.Registry, *downlinkMeter, *nackGenerator, *audioLossHint, *resendLimiter, error) {
	loggerFactory := settingEngine.LoggerFactory
	if loggerFactory == nil {
		loggerFactory = logging.NewDefaultLoggerFactory()
	}
	mediaEngine := &pion.MediaEngine{}
	if err := registerForwardableCodecs(mediaEngine); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	registry := &interceptor.Registry{}
	// ConfigureTWCCSenderWithOptions (below) only generates feedback for what
	// this peer receives; it negotiates the transport-cc header extension but
	// stamps nothing on what it sends. A forwarded packet then kept its
	// publisher's transport-wide sequence number, so every receiver saw its
	// senders' unrelated counters interleaved as one transport. As those
	// counters drifted apart (an impaired publisher sends less), each packet
	// read as a huge jump or reorder and the browsers' transport-cc feedback
	// grew to thousands of packets a second, enough to saturate a 20 mbit
	// link. The header extension interceptor gives each of this peer's
	// transports its own sequence (media.egressHeaderExtensions drops the
	// publisher's extensions first, on a copy of each packet per receiver).
	//
	// The last interceptor added wraps the others and sees each outgoing
	// packet before them, so these three come before the NACK responder, which
	// resends through the interceptors added before it: a resend is stamped
	// and metered as a packet of its own. Added after the responder, a resend
	// repeated the lost packet's number, the browser reported that number as
	// arrived, and the loss disappeared from the download measurement. The
	// meter reads the numbers the stamper writes, so it comes first of all.
	// The sender reports stay after the responder: they must not count
	// resends. The stamper is pion's twcc.HeaderExtensionInterceptor, except
	// that a resend on a stream without RTX keeps the transport number it was
	// first sent with (transport_stamper.go); on the RTX stream the cloner
	// gives each resend a sequence number of its own (resend_header.go).
	downlink := newDownlinkMeter()
	registry.Add(downlink)
	registry.Add(transportStamperFactory{})
	registry.Add(resendHeaderCloner{})
	// The limiter is the writer the responder resends through, so a resend
	// it refuses costs nothing further down (resend_limit.go).
	resendLimit := &resendLimiter{}
	registry.Add(resendLimit)
	// What pion.ConfigureNackWithOptions does, with the generator replaced
	// by one that can be told a resend arrived (nack_generator.go) and the
	// responder, which answers the receivers' requests, by one that lets go
	// of packets no request can still name (nack_responder.go).
	mediaEngine.RegisterFeedback(pion.RTCPFeedback{Type: "nack"}, pion.RTPCodecTypeVideo)
	mediaEngine.RegisterFeedback(pion.RTCPFeedback{Type: "nack", Parameter: "pli"}, pion.RTPCodecTypeVideo)
	registry.Add(nackResponderFactory{meter: downlink, loggerFactory: loggerFactory})
	nacks := newNackGenerator(MaxNacksPerLostPacket)
	registry.Add(nacks)
	// Before the report interceptors, so the receiver reports they write
	// pass through it (audio_loss_hint.go).
	audioLoss := newAudioLossHint()
	registry.Add(audioLoss)
	// The sender reports' ticker is on the process's grid, like the
	// congestion feedback's below. The receiver reports' cannot be replaced.
	if err := pion.ConfigureRTCPReportsWithOptions(registry,
		[]report.ReceiverOption{report.WithReceiverLoggerFactory(loggerFactory)},
		report.WithSenderLoggerFactory(loggerFactory),
		report.SenderTicker(func(interval time.Duration) report.Ticker {
			return tickgrid.NewTicker(interval)
		})); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	if err := pion.ConfigureSimulcastExtensionHeaders(mediaEngine); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	// The feedback ticker is on the process's grid: every peer's feedback
	// still goes out every 100 ms, at the same moments as the other peers'
	// instead of at a phase of its own, so the server wakes for all of them
	// at once (internal/tickgrid).
	if err := pion.ConfigureTWCCSenderWithOptions(mediaEngine, registry,
		twcc.WithLoggerFactory(loggerFactory),
		twcc.SendTicker(func(interval time.Duration) twcc.Ticker {
			return tickgrid.NewTicker(interval)
		})); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	return mediaEngine, registry, downlink, nacks, audioLoss, resendLimit, nil
}

// SCTP limits for the server peer (see newPeerWithAddresses). Both are far
// above what the data channels in this repository's tests send.
const (
	// sctpMaxReceiveBufferSize caps an SCTP association's receive buffer.
	sctpMaxReceiveBufferSize = 64 * 1024
	// sctpMaxMessageSize is the largest data channel message the server
	// advertises (a=max-message-size) and accepts. A channel's read buffer
	// starts at the smaller of this and 64 KiB and doubles up to it for a
	// longer message; a message longer still closes the channel
	// (webrtc/v4@v4.2.30 datachannel.go:417-444).
	sctpMaxMessageSize = 16 * 1024
)

// inboundSRTPReplayWindow is how far, in packets, an inbound SRTP packet may
// trail the newest one of its SSRC and still be decrypted. pion's default is
// 64 (srtp/v3@v3.1.3 session_srtp.go), and an older packet is rejected as a
// replay before decryption and logged only at debug (session.go), so the
// router never sees it, although the router forwards late video for up to
// videoRepairWindow (internal/media/video_repair.go).
// Such packets are originals still queued on the path ICE just left: the
// legacy pair after a restart, a TURN-TCP connection being rotated out, or a
// relay after failback to a direct pair (third_party/README.md). On a
// high-rate screen share 64 packets are a few tens of milliseconds, less
// than that queue can hold. Each inbound SSRC has a window of its own, and
// RTX resends come on their own SSRC, so only those late originals are
// affected. Replay protection stays on; the window is a 1024-bit set per
// SSRC instead of 64, and the shift on each new packet stays
// allocation-free. SRTCP keeps pion's default: RTCP comes at a few packets
// a second.
const inboundSRTPReplayWindow = 1024

// dtlsRetransmissionInterval is the server's first DTLS flight retransmit
// timeout, instead of dtls' 1 s (see newPeerWithAddresses).
const dtlsRetransmissionInterval = 250 * time.Millisecond

// dtlsHandshakeTimeout bounds the server's DTLS handshake (see
// newPeerWithAddresses). A variable only so tests can shorten it; a peer
// reads it once, when it is created.
var dtlsHandshakeTimeout = 20 * time.Second

func newPeerWithPortRange(configuration pion.Configuration, portMin, portMax int, ipv4Only bool, publicIP string) (*Peer, error) {
	return newPeerWithAddresses(configuration, portMin, portMax, ipv4Only, publicIP, "", nil)
}

func newPeerWithAddresses(configuration pion.Configuration, portMin, portMax int, ipv4Only bool, publicIP, localIP string, logger *slog.Logger) (*Peer, error) {
	settingEngine := pion.SettingEngine{}
	// Set before newMediaEngineAndRegistry, which hands it to the
	// interceptors; pion.NewAPI takes it from the same SettingEngine for the
	// PeerConnection, ICE, DTLS, SRTP and SCTP (webrtc/v4@v4.2.30
	// api.go:40-42 builds its own default factory only when it is nil).
	settingEngine.LoggerFactory = newPionLoggerFactory(logger)
	setICEAcceptanceWaits(&settingEngine)
	setICETimeouts(&settingEngine)
	settingEngine.SetSRTPProtectionProfiles(srtpProfileOrder(hardwareAES)...)
	settingEngine.SetSRTPReplayProtectionWindow(inboundSRTPReplayWindow)
	// The DTLS server's preference picks the SRTP profile. Browsers send the
	// first offer, which would make the answering SFU the DTLS client and
	// leave the choice to the browser; answer as the server instead so the
	// order above is the one that applies.
	if err := settingEngine.SetAnsweringDTLSRole(pion.DTLSRoleServer); err != nil {
		return nil, fmt.Errorf("configure DTLS role: %w", err)
	}
	// The DTLS cookie exchange (HelloVerifyRequest) guards a server against
	// ClientHellos from spoofed source addresses. Here DTLS starts only once
	// ICE has selected a pair, and the ICE agent sends only to that pair and
	// accepts non-STUN packets only from known remote candidates, so a
	// spoofed ClientHello gets no reply. Skipping the exchange saves one
	// round trip on every new connection, and two flights that a lossy link
	// could drop, each costing a retransmission backoff of a second or more.
	// RFC 6347 4.2.1 makes the cookie optional, and the libwebrtc DTLS server
	// (Chrome, Safari) never sends one, so every browser client handles a
	// handshake without it.
	settingEngine.SetDTLSInsecureSkipHelloVerify(true)
	// Without the cookie exchange the server answers the ClientHello with
	// flight 4 (ServerHello to ServerHelloDone; dtls/v3@v3.1.16
	// flight0handler.go:61-64) and then waits for the client's flight 5. If
	// flight 4 is lost, two things send it again. One is a repeated
	// ClientHello from the browser, which retransmits on its own RTT-scaled
	// timer: the first repeat is answered at once, later ones only 1 s or
	// more after the last resend (handshaker.go:347-352, 427-448). The other
	// is this server's retransmit timer, which does not depend on another
	// packet from the browser getting through. It starts at 1 s
	// (conn.go:34, 177-180) and doubles on every expiry
	// (handshaker.go:380-393, 421-425), so when the repeat is lost or late
	// too, a lost flight 4 would delay first media by a second. DTLS starts
	// only after ICE has selected a pair, so the round trip is known to be
	// short; on a path slower than 250 ms (a relayed TURN leg across
	// continents) the cost is one redundant flight 4 before the doubling
	// takes the interval past the round trip. pion/webrtc applies this as dtls.WithFlightInterval
	// (webrtc/v4@v4.2.30 dtlstransport.go:480-485).
	settingEngine.SetDTLSRetransmissionInterval(dtlsRetransmissionInterval)
	// Without a connect context maker pion/webrtc runs the handshake with
	// context.Background() (webrtc/v4@v4.2.30 dtlstransport.go:631-634), and
	// pion/dtls has no overall timeout of its own: SetDTLSConnectContextMaker's
	// doc mentions a 30 s default that dtls/v3@v3.1.16 does not have. Its only
	// timer is the flight retransmit, which caps at 60 s and repeats forever
	// (handshaker.go:380-398, 421-425). So with ICE up and DTLS blocked (a middlebox
	// that passes STUN but drops DTLS) the transport never fails, watchDTLS
	// never reports it, and the participant sits on "Connecting media..."
	// until they reload. With a deadline the handshake returns an error, the
	// transport goes to failed (dtlstransport.go:419-424, 680-692) and the hub
	// ends the session, so the client reconnects with a fresh peer.
	//
	// The context is made when the handshake starts (dtlstransport.go:631-641),
	// which is after ICE has selected a pair (peerconnection.go:3193-3228), so
	// the deadline adds nothing to a healthy join and does not count gathering
	// or connectivity checks. With the 250 ms first retransmit, flight 4 goes
	// out at 0 s and again at 0.25, 0.75, 1.75, 3.75, 7.75 and 15.75 s: 20 s
	// lets six retransmissions through, and the next would wait until 31.75 s.
	// A path that loses seven copies of a flight in a row will not carry the
	// call, and a reconnect may move it to the TURN/TLS relay.
	handshakeTimeout := dtlsHandshakeTimeout
	settingEngine.SetDTLSConnectContextMaker(func() (context.Context, func()) {
		return context.WithTimeout(context.Background(), handshakeTimeout)
	})
	ciphers := &cipherReport{}
	settingEngine.SetDTLSServerHelloMessageHook(ciphers.serverHello)
	// Which simulcast layers run is the publisher's choice. pion otherwise
	// repeats the pause marks (`~rid`) of the browser's first offer in every
	// later `a=simulcast:recv`, and Chrome applies them to its encodings, so
	// each renegotiation switched off a layer the publisher had enabled since
	// (B12 in docs/network-testing.md).
	settingEngine.SetIgnoreRidPauseForRecv(true)
	// SlowMeet carries no data channels to the SFU, and the signaling hub
	// refuses every offer and answer with an application section before it
	// reaches the peer. Should an SCTP association start anyway, these keep
	// what it can make the server hold small: the association's receive
	// buffer is 64 KiB instead of pion's 1 MiB, and the advertised
	// a=max-message-size is 16 KiB instead of 64 KiB, which also stops a
	// data channel's read buffer from growing past its first 64 KiB.
	settingEngine.SetSCTPMaxReceiveBufferSize(sctpMaxReceiveBufferSize)
	settingEngine.SetSCTPMaxMessageSize(sctpMaxMessageSize)
	// Larger kernel receive buffers on the agent's UDP sockets (ice_net.go).
	network, err := newICENet()
	if err != nil {
		return nil, fmt.Errorf("create ICE network: %w", err)
	}
	settingEngine.SetNet(network)
	if portMin != 0 || portMax != 0 {
		if portMin < 1 || portMin > 65535 || portMax < 1 || portMax > 65535 || portMin > portMax {
			return nil, fmt.Errorf("ICE UDP port range must be between 1 and 65535 with minimum <= maximum")
		}
		if err := settingEngine.SetEphemeralUDPPortRange(uint16(portMin), uint16(portMax)); err != nil {
			return nil, fmt.Errorf("configure ICE UDP port range: %w", err)
		}
	}
	// The SFU carries media over UDP only, and says so instead of relying on
	// pion/webrtc's default. That default is UDP4 and UDP6 today (webrtc/v4@
	// v4.2.30 networktype.go lists TCP as not supported yet), but the ice
	// agent's own default adds TCP4 and TCP6 with active ICE-TCP on. With
	// those, every remote "tcptype passive" candidate a client signals makes
	// the agent dial a TCP connection to it from each local address (the
	// forked ice agent.go, addRemotePassiveTCPCandidate): a connection to an
	// address the client names, which an ICE restart does not cancel
	// (active_tcp.go). The SFU has no TCP mux, so such a pair through a
	// browser's NAT would practically never succeed. Turning active ICE-TCP
	// off alone prevents the dials whatever the network types. TURN over TCP
	// and TLS is not affected: relay candidates are of the UDP types, and the
	// transport to the TURN server is chosen from its URL.
	settingEngine.DisableActiveTCP(true)
	if ipv4Only {
		settingEngine.SetNetworkTypes([]pion.NetworkType{pion.NetworkTypeUDP4})
	} else {
		settingEngine.SetNetworkTypes([]pion.NetworkType{pion.NetworkTypeUDP4, pion.NetworkTypeUDP6})
	}
	// Every remote candidate the agent accepts is paired with each local
	// candidate and probed with STUN Binding Requests from the media port, so
	// a client could otherwise aim them at any address. The filter covers
	// trickled candidates, those inside an offer or answer and peer-reflexive
	// sources alike (in the forked ice agent.go, addRemoteCandidate checks
	// shouldAcceptRemoteCandidate on every path). The filter limits which
	// addresses; how many is bounded per ICE generation by the agent's
	// candidate budget on the same path
	// (third_party/pion-ice/remote_candidate_budget.go). A loopback public
	// address is the single-host and netns test setup, where loopback
	// candidates are the real ones.
	publicAddress := net.ParseIP(publicIP)
	allowLoopback := publicAddress != nil && publicAddress.IsLoopback()
	settingEngine.SetRemoteIPFilter(func(remoteIP net.IP) bool {
		return acceptRemoteCandidateIP(remoteIP, allowLoopback)
	})
	// mDNS is off for every peer, whatever ICE_PUBLIC_IP and the transport
	// policy. pion's default is QueryOnly (webrtc/v4@v4.2.30
	// icegatherer.go:249-255, the forked ice agent.go setupMDNSConfig): each
	// agent then opens its own udp4 and udp6 sockets on the mDNS port
	// (third_party/pion-ice mdns.go, createMulticastDNS), and every remote
	// "<uuid>.local" host candidate a client sends starts a goroutine that
	// multicasts a query on the server's LAN and waits up to the STUN gather
	// timeout for an answer (agent.go addRemoteMulticastCandidate and
	// resolveAndAddMulticastCandidate). Such a name resolves only on the
	// browser's own LAN, and a browser that does share the server's LAN still
	// connects directly: its checks arrive from its real address and are
	// learned as peer-reflexive candidates, which ice_acceptance.go accepts
	// without a wait. With mDNS disabled the agent opens no socket and drops
	// a .local candidate at once with a warning (agent.go
	// addRemoteMulticastCandidate), which pionFormatRules logs at debug:
	// browsers send one routinely.
	settingEngine.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	if publicIP != "" && configuration.ICETransportPolicy != pion.ICETransportPolicyRelay {
		// The 1:1 host-candidate rewrite only applies when the agent gathers
		// host candidates; under ICETransportPolicyRelay pion rejects the
		// combination ("address rewrite for host candidate ineffective"), and
		// a relay-only deployment sources its public address from the TURN
		// server's relayed candidates instead.
		if publicAddress == nil {
			return nil, fmt.Errorf("ICE public IP must be a valid IP address")
		}
		var localAddress net.IP
		if localIP != "" {
			if localAddress = net.ParseIP(localIP); localAddress == nil {
				return nil, fmt.Errorf("ICE local IP must be a valid IP address")
			}
		}
		settingEngine.SetNAT1To1IPs([]string{publicIP}, pion.ICECandidateTypeHost)
		if publicAddress.IsLoopback() {
			settingEngine.SetIncludeLoopbackCandidate(true)
		}
		if filter := hostGatherFilter(publicAddress, localAddress, localInterfaceHasIP, netroute.SourceIPv4); filter != nil {
			settingEngine.SetIPFilter(filter)
		}
	}
	// Every read stream the library opens takes its buffer from the guard,
	// which bounds what stream ids nobody negotiated can hold
	// (stream_guard.go). With a buffer factory set, the library starts
	// reading a retransmission stream when the application first reads its
	// track rather than at once; the router reads every track it is given.
	streams := newStreamGuard()
	settingEngine.BufferFactory = streams.newBuffer
	mediaEngine, registry, downlink, nacks, audioLoss, resendLimit, err := newMediaEngineAndRegistry(&settingEngine)
	if err != nil {
		return nil, fmt.Errorf("configure media engine and interceptors: %w", err)
	}
	// Transport-cc feedback naming one of the server's retransmission
	// streams reaches no sender's reader, so the guard hands it to the
	// meter (stream_guard.go newBuffer). Set before the connection exists,
	// so before any packet.
	streams.onFeedback = downlink.onFeedback
	// It only observes what is read, so it changes nothing that is
	// negotiated or sent, and it can come last.
	rtxWake := newRTXWake()
	registry.Add(rtxWake)
	api := pion.NewAPI(pion.WithSettingEngine(settingEngine),
		pion.WithMediaEngine(mediaEngine), pion.WithInterceptorRegistry(registry))
	connection, err := api.NewPeerConnection(configuration)
	if err != nil {
		return nil, fmt.Errorf("create peer connection: %w", err)
	}
	if logger == nil {
		logger = slog.Default()
	}
	peer := &Peer{connection: connection, ciphers: ciphers, downlink: downlink, nacks: nacks, audioLoss: audioLoss, rtxWake: rtxWake, resendLimit: resendLimit, streams: streams, logger: logger}
	// No packet reaches the guard before the connection is negotiated, so
	// the handler is in place before it can be called.
	streams.onExceeded = peer.streamLimitReached
	peer.watchDTLS()
	return peer, nil
}

// watchDTLS latches a DTLS handshake failure and reports it. A failed
// handshake sets the transport to failed (pion/webrtc/v4@v4.2.30
// dtlstransport.go:657-659, 687-689). If the handshake's fatal alert closes
// the DTLS endpoint while the handshake runs, the endpoint's close handler,
// once the failed state is published, closes the whole peer connection as
// it does for close_notify (dtlstransport.go:393-406; internal/mux/endpoint.go:24-27;
// peerconnection.go:3208-3219). So the transport may end up closed and the
// connection state may go straight to closed (as
// TestPeerReportsDTLSFailureWhileICEConnected shows). The library does not
// use the transport's state handler itself. It calls the handler in the
// library's own handshake path (dtlstransport.go:145-153), so the handler
// only stores and hands the report to a goroutine; the ICE state is an
// atomic load (peerconnection.go:536).
//
// Close during the handshake also cuts it short: the library stops the DTLS
// transport and then ICE (peerconnection.go:2986-2992). Up to v4.2.23 the
// broken handshake then set the transport to failed; since v4.2.30 a stopped
// transport stays closed (dtlstransport.go:680-686). Either way it is this
// server ending the session, so it is neither latched nor reported. Close sets
// closedByServer before it closes anything.
func (p *Peer) watchDTLS() {
	p.connection.SCTP().Transport().OnStateChange(func(state pion.DTLSTransportState) {
		if state != pion.DTLSTransportStateFailed || p.closedByServer.Load() {
			return
		}
		iceConnected := false
		switch p.connection.ICEConnectionState() {
		case pion.ICEConnectionStateConnected, pion.ICEConnectionStateCompleted:
			iceConnected = true
		}
		p.dtlsFailed.Store(true)
		if handler := p.onDTLSFailure.Load(); handler != nil && *handler != nil {
			go (*handler)(iceConnected)
		}
	})
}

// OnDTLSFailure sets what runs when the DTLS handshake fails, told whether
// ICE was connected then: if it was, DTLS itself failed; if not, the
// handshake was cut short by an ICE failure, which the ICE state already
// reports. Neither state handler can be relied on for it: ICE stays
// connected, and the connection state may skip failed for closed (see
// watchDTLS). It runs on a goroutine of its own. It does not run for a
// handshake that Close cut short.
func (p *Peer) OnDTLSFailure(handler func(iceConnected bool)) {
	p.onDTLSFailure.Store(&handler)
}

// OnStreamLimit sets what runs when the participant has opened more stream
// ids than any browser does (stream_guard.go). The peer connection is
// closed either way; the handler is told which kind went over and how many
// were open.
func (p *Peer) OnStreamLimit(handler func(kind string, streams int)) {
	p.onStreamLimit.Store(&handler)
}

func (p *Peer) streamLimitReached(kind string, streams int64) {
	if handler := p.onStreamLimit.Load(); handler != nil && *handler != nil {
		(*handler)(kind, int(streams))
	}
	_ = p.Close()
}

// acceptRemoteCandidateIP reports whether a remote ICE candidate address can
// belong to a browser at all. Unspecified, multicast and broadcast addresses
// are never a unicast peer, and link-local ones (169.254.0.0/16 with the cloud
// metadata service, fe80::/10) are not reachable across a router; probing
// them only sends Binding Requests into the server's own network segment.
// Loopback is this host itself, a peer only when the SFU is advertised there.
// Private, unique-local and shared (CGNAT) ranges stay allowed: browsers on
// the server's LAN, TURN relays on private networks and the built-in relay's
// private relay address (docs/configuration.md) all need them.
func acceptRemoteCandidateIP(ip net.IP, allowLoopback bool) bool {
	switch {
	case ip == nil, ip.IsUnspecified(), ip.IsMulticast(), ip.IsLinkLocalUnicast(), ip.Equal(net.IPv4bcast):
		return false
	case ip.IsLoopback():
		return allowLoopback
	}
	return true
}

// hostGatherFilter returns which local addresses the ICE agent gathers on
// when the SFU is advertised at publicAddress, or nil for every address. The
// 1:1 rewrite (SetNAT1To1IPs with one address and no local one) is a
// catch-all: it advertises every gathered address of that family under the
// public address (third_party/pion-ice external_ip_mapper.go,
// AddressRewriteRule.Local and evaluateRewriteRules), and the agent gathers
// on every interface that is up unless this filter says otherwise
// (third_party/pion-ice/net.go localInterfaces). Container bridges and VPN
// tunnels then become candidates
// publicIP:port on sockets nothing can reach, each taking a port of the ICE
// range, and ICE restarts stall on those dead pairs. So:
//
//   - a loopback public address is the single-host and netns test setup:
//     only loopback;
//   - a public address on one of this host's interfaces (host networking or
//     bare metal): only that address;
//   - otherwise the host is behind 1:1 NAT (cloud elastic and external IPs),
//     which delivers to the local address behind the public one:
//     localAddress when given, else the address of the route to the public
//     one, which is also where the built-in relay translates the public
//     address to (turnserver.routedLocalIPv4). A localAddress that is not an
//     IPv4 address of one of this host's interfaces, or is loopback, is
//     ignored for the route: the agent gathers on neither (loopback only with
//     a loopback public address), so keeping only it would leave no IPv4
//     host candidate at all. Only IPv4 is filtered: the
//     rewrite has no IPv6 mapping then, so IPv6 candidates keep their own
//     addresses (third_party/pion-ice gather.go,
//     applyHostAddressRewrite). Without a route no address can be singled
//     out and nothing is filtered.
//
// A public IPv6 address that is not local is left unfiltered too: the route
// lookup is IPv4 only.
//
// The filter sees addresses, not interfaces: on a host where two interfaces
// carry the kept address (a VPN tunnel reusing a container bridge's), both
// pass it. The patched agent lists an address once however many interfaces
// carry it (third_party/README.md), so that is still one socket and one
// host candidate on it.
func hostGatherFilter(publicAddress, localAddress net.IP, isLocal func(net.IP) bool, routeSource func(net.IP) net.IP) func(net.IP) bool {
	switch {
	case publicAddress.IsLoopback():
		return func(candidateIP net.IP) bool { return candidateIP.IsLoopback() }
	case isLocal(publicAddress):
		return func(candidateIP net.IP) bool { return candidateIP.Equal(publicAddress) }
	case publicAddress.To4() == nil:
		return nil
	}
	behindNAT := localAddress
	if behindNAT == nil || behindNAT.To4() == nil || behindNAT.IsLoopback() || !isLocal(behindNAT) {
		behindNAT = routeSource(publicAddress)
	}
	if behindNAT == nil {
		return nil
	}
	return func(candidateIP net.IP) bool {
		return candidateIP.To4() == nil || candidateIP.Equal(behindNAT)
	}
}

// localInterfaceHasIP reports whether ip is assigned to a local interface.
func localInterfaceHasIP(ip net.IP) bool {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// DownlinkQuality reports what the participant's download loses and queues
// of what this peer sends it, from the participant's transport-cc feedback:
// loss in tenths of a percent, RFC 3550 jitter in milliseconds, and the
// packets measured. ok is false without a recent measurement (no feedback,
// too few packets, or a peer built without the meter).
func (p *Peer) DownlinkQuality() (loss10, jitterMs, packets int, ok bool) {
	if p == nil || p.downlink == nil {
		return 0, 0, 0, false
	}
	return p.downlink.quality(time.Now())
}

// SetDownlinkOverloaded tells the peer whether the SFU measures the
// participant's download as overloaded: while it is, the participant can
// draw far fewer resends (resend_limit.go). It reports whether that changed
// what was set before.
func (p *Peer) SetDownlinkOverloaded(overloaded bool) (changed bool) {
	if p == nil || p.resendLimit == nil {
		return false
	}
	return p.resendLimit.overloaded.Swap(overloaded) != overloaded
}

// DownlinkOverloaded reports what SetDownlinkOverloaded last set.
func (p *Peer) DownlinkOverloaded() bool {
	return p != nil && p.resendLimit != nil && p.resendLimit.overloaded.Load()
}

// SetAudioLossHint sets the download loss, in tenths of a percent, of the
// worst-off listener of the participant's microphone; the receiver reports
// for that microphone then say at least that much was lost (capped near
// 10 %), so its Opus encoder adds in-band FEC. 0 or less clears it.
func (p *Peer) SetAudioLossHint(loss10 int) {
	if p == nil || p.audioLoss == nil {
		return
	}
	p.audioLoss.set(loss10)
}

// AudioLossHint is the fraction lost (x/256) the receiver reports for the
// participant's microphone are raised to, 0 without a hint.
func (p *Peer) AudioLossHint() uint8 {
	if p == nil || p.audioLoss == nil {
		return 0
	}
	return uint8(p.audioLoss.fraction.Load())
}

// DownlinkQueueDelay reports how long the participant's download holds what
// this peer sends it in a queue that does not empty, in milliseconds, from
// the participant's transport-cc feedback (downlinkMeter.queueDelay). ok is
// false without a recent measurement.
func (p *Peer) DownlinkQueueDelay() (queueMs int, ok bool) {
	if p == nil || p.downlink == nil {
		return 0, false
	}
	return p.downlink.queueDelay(time.Now())
}

// ResendArrived tells the peer that a packet of one of the participant's
// streams came as a resend, so it is not asked for again. A resend comes on
// the retransmission stream, which the request generator does not read.
func (p *Peer) ResendArrived(ssrc uint32, sequence uint16) {
	if p == nil {
		return
	}
	p.nacks.markArrived(ssrc, sequence)
}

// SetRTXWaker sets wake to run each time a resend of the participant's comes
// on the retransmission stream rtxSSRC, as it is read off the network and
// before the library queues it for the track's reader (rtx_wake.go). wake
// runs on the library's reading goroutine and must not block. A later call
// for the same SSRC replaces it. The returned function removes it again; it
// leaves a waker set by a later call alone, so the reader of a track handed
// to a new owner can remove its own without removing the new owner's.
func (p *Peer) SetRTXWaker(rtxSSRC uint32, wake func()) (remove func()) {
	if p == nil || p.rtxWake == nil || rtxSSRC == 0 || wake == nil {
		return func() {}
	}
	return p.rtxWake.set(rtxSSRC, wake)
}

func (p *Peer) Connection() *pion.PeerConnection {
	return p.connection
}

func (p *Peer) SetRemoteOffer(sdp string) error {
	return p.connection.SetRemoteDescription(pion.SessionDescription{
		Type: pion.SDPTypeOffer,
		SDP:  sdp,
	})
}

func (p *Peer) CreateAnswer() (string, error) {
	answer, err := p.connection.CreateAnswer(nil)
	if err != nil {
		return "", fmt.Errorf("create answer: %w", err)
	}
	if err := p.connection.SetLocalDescription(answer); err != nil {
		return "", fmt.Errorf("set local description: %w", err)
	}
	return answer.SDP, nil
}

func (p *Peer) SetRemoteAnswer(sdp string) error {
	return p.connection.SetRemoteDescription(pion.SessionDescription{
		Type: pion.SDPTypeAnswer,
		SDP:  sdp,
	})
}

func (p *Peer) CreateOffer(iceRestart bool) (string, error) {
	offer, err := p.connection.CreateOffer(&pion.OfferOptions{ICERestart: iceRestart})
	if err != nil {
		return "", fmt.Errorf("create offer: %w", err)
	}
	if err := p.connection.SetLocalDescription(offer); err != nil {
		return "", fmt.Errorf("set local description: %w", err)
	}
	return offer.SDP, nil
}

func (p *Peer) AddTrack(track pion.TrackLocal) (*pion.RTPSender, error) {
	sender, err := p.connection.AddTrack(track)
	if err != nil {
		return nil, fmt.Errorf("add track: %w", err)
	}
	if p.streams != nil {
		// RTCP about the server's own streams is not the participant's to
		// limit (stream_guard.go maxRTCPReadStreams), and the transport-cc
		// feedback that names a retransmission id goes to the downlink
		// meter (stream_guard.go newBuffer).
		for _, encoding := range sender.GetParameters().Encodings {
			p.streams.ownStream(uint32(encoding.SSRC), uint32(encoding.RTX.SSRC))
		}
	}
	return sender, nil
}

func (p *Peer) RemoveTrack(sender *pion.RTPSender) error {
	if sender == nil || p == nil || p.connection == nil {
		return nil
	}
	if err := p.connection.RemoveTrack(sender); err != nil {
		return fmt.Errorf("remove track: %w", err)
	}
	return nil
}

func (p *Peer) WriteRTCP(packets []rtcp.Packet) error {
	return p.connection.WriteRTCP(packets)
}

func (p *Peer) OnTrack(handler func(*pion.TrackRemote, *pion.RTPReceiver)) {
	p.connection.OnTrack(func(track *pion.TrackRemote, receiver *pion.RTPReceiver) {
		handler(track, receiver)
	})
}

func (p *Peer) AddICECandidate(candidate string, mid *string, mlineIndex *uint16) error {
	return p.connection.AddICECandidate(pion.ICECandidateInit{
		Candidate:     candidate,
		SDPMid:        mid,
		SDPMLineIndex: mlineIndex,
	})
}

func (p *Peer) OnICECandidate(handler func(pion.ICECandidateInit)) {
	p.connection.OnICECandidate(func(candidate *pion.ICECandidate) {
		if candidate != nil {
			handler(candidate.ToJSON())
		}
	})
}

func (p *Peer) OnICEConnectionStateChange(handler func(pion.ICEConnectionState)) {
	p.connection.OnICEConnectionStateChange(handler)
}

// OnConnectionStateChange sets the handler for the combined ICE and DTLS
// state. The ICE state alone misses two ends of a session: a DTLS handshake
// that fails while ICE stays connected turns only this state to failed
// (pion/webrtc/v4@v4.2.30 peerconnection.go:859, dtlstransport.go:659,659)
// or closed (see watchDTLS, and OnDTLSFailure to tell which), and a DTLS
// close_notify from the participant makes the library close the whole
// connection by itself (peerconnection.go:3208-3219). The library runs the
// handler on a goroutine of its own (peerconnection.go:553).
func (p *Peer) OnConnectionStateChange(handler func(pion.PeerConnectionState)) {
	p.connection.OnConnectionStateChange(handler)
}

// DTLSFailed reports whether the DTLS handshake of this connection failed.
// An ICE restart does not run DTLS again, so such a connection carries no
// media however often ICE reconnects.
func (p *Peer) DTLSFailed() bool {
	return p.dtlsFailed.Load()
}

// ClosedByServer reports whether Close was called on this peer, as opposed
// to the library closing the connection because the participant sent DTLS
// close_notify.
func (p *Peer) ClosedByServer() bool {
	return p.closedByServer.Load()
}

func (p *Peer) Close() error {
	var err error
	p.closeOnce.Do(func() {
		// Set before closing: the library reports the closed state from
		// inside Close (peerconnection.go:2998), and the handler must
		// already see that this server asked for it.
		p.closedByServer.Store(true)
		err = p.connection.Close()
		p.logRTXFeedback()
	})
	return err
}

// logRTXFeedback reports, once when the peer closes, how much of the
// participant's transport-cc feedback named a retransmission stream: the
// share of the downlink measurement that reached the meter only through the
// stream guard. Nothing is logged when none did.
func (p *Peer) logRTXFeedback() {
	if p.streams == nil || p.downlink == nil || p.logger == nil {
		return
	}
	onRTX := p.streams.rtxFeedback.Load()
	if onRTX == 0 {
		return
	}
	p.logger.Info("downlink feedback on retransmission streams",
		"rtx_feedback", onRTX, "feedback", p.downlink.feedbackCount())
}
