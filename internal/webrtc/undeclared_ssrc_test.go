package webrtc

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// ssrcRewriter lets a test client send RTP on any stream id and payload type
// it likes: it replaces them in every packet it writes while they are set.
// A browser never sends on ids it did not announce; a participant running
// its own client can.
type ssrcRewriter struct {
	interceptor.NoOp
	ssrc        atomic.Uint32
	payloadType atomic.Uint32 // the type plus 0x100 while set
}

func (r *ssrcRewriter) NewInterceptor(string) (interceptor.Interceptor, error) { return r, nil }

func (r *ssrcRewriter) BindLocalStream(_ *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		ssrc, payloadType := r.ssrc.Load(), r.payloadType.Load()
		if ssrc == 0 && payloadType == 0 {
			return writer.Write(header, payload, attributes)
		}
		rewritten := *header
		if ssrc != 0 {
			rewritten.SSRC = ssrc
		}
		if payloadType != 0 {
			rewritten.PayloadType = uint8(payloadType)
		}
		return writer.Write(&rewritten, payload, attributes)
	})
}

type memorySample struct {
	heap       uint64
	goroutines int
}

func sampleMemory() memorySample {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return memorySample{heap: stats.HeapAlloc, goroutines: runtime.NumGoroutine()}
}

func (s memorySample) String() string {
	return fmt.Sprintf("heap %.1f MB, %d goroutines", float64(s.heap)/1e6, s.goroutines)
}

func megabytes(from, to memorySample) float64 {
	return (float64(to.heap) - float64(from.heap)) / 1e6
}

type pairOptions struct {
	// stripSSRCLines removes the a=ssrc lines from the client's offer. With
	// one media section and no ids, pion's server adds a transceiver for
	// every new id; with simulcast it is what Chrome sends, layers known
	// only by their RID header extension.
	stripSSRCLines bool
	// simulcast sends three layers, low, mid and high, on one sender.
	simulcast bool
	// byteBudget replaces the server's maxBufferedBytes when set.
	byteBudget int64
}

// undeclaredPair is a server Peer, built the way the application builds
// one, connected over loopback to a pion client that sends one video track.
type undeclaredPair struct {
	server   *Peer
	client   *pion.PeerConnection
	sender   *pion.RTPSender
	tracks   []*pion.TrackLocalStaticRTP
	rewriter *ssrcRewriter
	sequence uint16

	mu       sync.Mutex
	received map[uint16]bool // sequence numbers the server's tracks read
	rids     map[string]bool

	limitKind    atomic.Value // string
	limitStreams atomic.Int64
}

var ssrcLine = regexp.MustCompile(`(?m)^a=(ssrc|ssrc-group):.*\r\n`)

// newUndeclaredPair connects the two peers with the client offering, as a
// browser does, and returns once the server reads every track.
func newUndeclaredPair(t *testing.T, options pairOptions) *undeclaredPair {
	t.Helper()
	server, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "")
	if err != nil {
		t.Fatalf("server peer: %v", err)
	}
	if options.byteBudget != 0 {
		server.streams.maxBytes = options.byteBudget
	}
	mediaEngine := &pion.MediaEngine{}
	if err := mediaEngine.RegisterDefaultCodecs(); err != nil {
		t.Fatalf("client codecs: %v", err)
	}
	if err := pion.ConfigureSimulcastExtensionHeaders(mediaEngine); err != nil {
		t.Fatalf("client simulcast extensions: %v", err)
	}
	rewriter := &ssrcRewriter{}
	registry := &interceptor.Registry{}
	registry.Add(rewriter)
	client, err := pion.NewAPI(pion.WithMediaEngine(mediaEngine), pion.WithInterceptorRegistry(registry)).
		NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("client peer: %v", err)
	}
	pair := &undeclaredPair{server: server, client: client, rewriter: rewriter,
		received: map[uint16]bool{}, rids: map[string]bool{}}
	// The caller closes a pair it got; one that failed to connect is closed
	// here. No cleanup keeps a reference, so a test can drop the pair and
	// see what the collector gets back.
	connected := false
	defer func() {
		if !connected {
			pair.close()
		}
	}()
	server.OnStreamLimit(func(kind string, streams int) {
		pair.limitKind.Store(kind)
		pair.limitStreams.Store(int64(streams))
	})

	rids := []string{""}
	if options.simulcast {
		rids = []string{"low", "mid", "high"}
	}
	for _, rid := range rids {
		var trackOptions []func(*pion.TrackLocalStaticRTP)
		if rid != "" {
			trackOptions = append(trackOptions, pion.WithRTPStreamID(rid))
		}
		track, err := pion.NewTrackLocalStaticRTP(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8},
			"video", "client", trackOptions...)
		if err != nil {
			t.Fatalf("client track: %v", err)
		}
		pair.tracks = append(pair.tracks, track)
		if pair.sender == nil {
			if pair.sender, err = client.AddTrack(track); err != nil {
				t.Fatalf("client add track: %v", err)
			}
		} else if err := pair.sender.AddEncoding(track); err != nil {
			t.Fatalf("client add encoding: %v", err)
		}
	}

	server.OnTrack(func(remote *pion.TrackRemote, _ *pion.RTPReceiver) {
		pair.mu.Lock()
		pair.rids[remote.RID()] = true
		pair.mu.Unlock()
		// Read every track the way the router does, so nothing piles up in
		// a buffer the application would have emptied.
		go func() {
			buf := make([]byte, 1500)
			var header rtp.Header
			for {
				n, _, err := remote.Read(buf)
				if err != nil {
					return
				}
				if _, err := header.Unmarshal(buf[:n]); err == nil {
					pair.mu.Lock()
					pair.received[header.SequenceNumber] = true
					pair.mu.Unlock()
				}
			}
		}()
	})

	clientGathered := pion.GatheringCompletePromise(client)
	offer, err := client.CreateOffer(nil)
	if err != nil {
		t.Fatalf("client offer: %v", err)
	}
	if err := client.SetLocalDescription(offer); err != nil {
		t.Fatalf("client set offer: %v", err)
	}
	<-clientGathered
	sdp := client.LocalDescription().SDP
	if options.stripSSRCLines {
		sdp = ssrcLine.ReplaceAllString(sdp, "")
	}
	serverGathered := pion.GatheringCompletePromise(server.Connection())
	if err := server.SetRemoteOffer(sdp); err != nil {
		t.Fatalf("server set offer: %v", err)
	}
	if _, err := server.CreateAnswer(); err != nil {
		t.Fatalf("server answer: %v", err)
	}
	<-serverGathered
	if err := client.SetRemoteDescription(*server.Connection().LocalDescription()); err != nil {
		t.Fatalf("client set answer: %v", err)
	}
	// pion's sender does not stamp the MID and RID header extensions; a
	// browser does, so the layers are stamped here as it would.
	var midID, ridID uint8
	for _, extension := range pair.sender.GetParameters().HeaderExtensions {
		switch extension.URI {
		case "urn:ietf:params:rtp-hdrext:sdes:mid":
			midID = uint8(extension.ID)
		case "urn:ietf:params:rtp-hdrext:sdes:rtp-stream-id":
			ridID = uint8(extension.ID)
		}
	}
	// The declared streams flow until the server reads every one.
	deadline := time.After(10 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline:
			t.Fatalf("server read %d of %d tracks", pair.trackCount(), len(rids))
		case <-ticker.C:
			for _, track := range pair.tracks {
				pair.sequence++
				packet := pair.packet(20)
				if track.RID() != "" && midID != 0 && ridID != 0 {
					_ = packet.Header.SetExtension(midID, []byte(client.GetTransceivers()[0].Mid()))
					_ = packet.Header.SetExtension(ridID, []byte(track.RID()))
				}
				_ = track.WriteRTP(packet)
			}
			if pair.trackCount() == len(rids) {
				connected = true
				return pair
			}
		}
	}
}

func (p *undeclaredPair) trackCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.rids)
}

func (p *undeclaredPair) close() {
	_ = p.client.Close()
	_ = p.server.Close()
}

func (p *undeclaredPair) packet(payloadSize int) *rtp.Packet {
	return &rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: p.sequence, Timestamp: uint32(p.sequence) * 3000},
		Payload: make([]byte, payloadSize),
	}
}

// send writes one packet on the first track with its stream id replaced by
// ssrc. A write after the server closed the connection fails, and the
// tests judge what the server kept, so the error is returned, not fatal.
func (p *undeclaredPair) send(ssrc uint32, payloadSize int) error {
	p.rewriter.ssrc.Store(ssrc)
	p.sequence++
	err := p.tracks[0].WriteRTP(p.packet(payloadSize))
	p.rewriter.ssrc.Store(0)
	return err
}

// floodRTP sends one packet on each of count new stream ids at about rate
// packets a second.
func (p *undeclaredPair) floodRTP(count, rate, payloadSize int) {
	const batch = 10
	interval := time.Second * batch / time.Duration(rate)
	for i := 0; i < count; i++ {
		_ = p.send(0x10000000+uint32(i), payloadSize)
		if i%batch == batch-1 {
			time.Sleep(interval)
		}
	}
}

// floodRTCP sends count receiver reports at rate a second, each naming 31
// new stream ids.
func (p *undeclaredPair) floodRTCP(count, rate int) {
	interval := time.Second / time.Duration(rate)
	next := uint32(0x20000000)
	for i := 0; i < count; i++ {
		report := &rtcp.ReceiverReport{SSRC: 1}
		for range 31 {
			report.Reports = append(report.Reports, rtcp.ReceptionReport{SSRC: next})
			next++
		}
		_ = p.client.WriteRTCP([]rtcp.Packet{report})
		time.Sleep(interval)
	}
}

func (p *undeclaredPair) waitClosed(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for p.server.Connection().ConnectionState() != pion.PeerConnectionStateClosed {
		if time.Now().After(deadline) {
			t.Fatalf("server connection is %v, not closed", p.server.Connection().ConnectionState())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A participant sending every packet on a new stream id used to cost the
// server 4 KB an id (15 KB and a goroutine when its offer named no ids),
// kept until the peer was dropped: 2000 packets kept 8.2 and 29.3 MB. The
// guard counts the peer's RTP read streams and closes the connection past
// maxRTPReadStreams.
func TestUndeclaredRTPStreamsAreBounded(t *testing.T) {
	for _, variant := range []struct {
		name      string
		strip     bool
		maxGrowth float64 // MB the server may keep after the flood
	}{
		{"declared-offer", false, 4},
		{"offer-without-ssrc-lines", true, 8},
	} {
		t.Run(variant.name, func(t *testing.T) {
			before := sampleMemory()
			pair := newUndeclaredPair(t, pairOptions{stripSSRCLines: variant.strip})
			defer func() {
				if pair != nil {
					pair.close()
				}
			}()
			connected := sampleMemory()
			pair.floodRTP(2000, 1000, 20)
			pair.waitClosed(t)
			flooded := sampleMemory()
			kind, _ := pair.limitKind.Load().(string)
			peak := pair.server.streams.peakRTP.Load()
			limitStreams := pair.limitStreams.Load()
			pair.close()
			pair = nil
			time.Sleep(time.Second)
			dropped := sampleMemory()
			t.Logf("before %v; connected %v; after 2000 new ids %v (+%.1f MB, peak %d RTP streams, limit hit on %q at %d); dropped %v",
				before, connected, flooded, megabytes(connected, flooded), peak, kind, limitStreams, dropped)
			if kind != "rtp" {
				t.Fatalf("limit reported %q, want rtp", kind)
			}
			if peak > maxRTPReadStreams {
				t.Fatalf("peer held %d RTP read streams, limit %d", peak, maxRTPReadStreams)
			}
			if growth := megabytes(connected, flooded); growth > variant.maxGrowth {
				t.Fatalf("server kept %.1f MB after the flood, want at most %.0f", growth, variant.maxGrowth)
			}
			if dropped.goroutines > before.goroutines+5 {
				t.Fatalf("%d goroutines after the peers were dropped, %d before", dropped.goroutines, before.goroutines)
			}
		})
	}
}

// 3100 stream ids named in 100 receiver reports used to keep 8.5 MB.
func TestUndeclaredRTCPStreamsAreBounded(t *testing.T) {
	pair := newUndeclaredPair(t, pairOptions{})
	defer pair.close()
	connected := sampleMemory()
	pair.floodRTCP(100, 1000)
	pair.waitClosed(t)
	flooded := sampleMemory()
	kind, _ := pair.limitKind.Load().(string)
	peak := pair.server.streams.peakRTCP.Load()
	t.Logf("connected %v; after 3100 new ids in RTCP %v (+%.1f MB, peak %d RTCP streams, limit hit on %q)",
		connected, flooded, megabytes(connected, flooded), peak, kind)
	if kind != "rtcp" {
		t.Fatalf("limit reported %q, want rtcp", kind)
	}
	if peak > maxRTCPReadStreams {
		t.Fatalf("peer held %d RTCP read streams, limit %d", peak, maxRTCPReadStreams)
	}
	if growth := megabytes(connected, flooded); growth > 8 {
		t.Fatalf("server kept %.1f MB after the flood, want at most 8", growth)
	}
}

// Nothing reads a stream nobody negotiated, so each held what was sent on
// it up to 1 MB: 11 MB sent on 50 new ids kept 13.7 MB. Under the stream
// limit, the byte budget is what bounds them; the test lowers it to 2 MB.
func TestUnreadStreamsHoldNoMoreThanTheByteBudget(t *testing.T) {
	const budget = 2 << 20
	pair := newUndeclaredPair(t, pairOptions{byteBudget: budget})
	defer pair.close()
	connected := sampleMemory()
	for round := 0; round < 200; round++ {
		for id := range uint32(50) {
			_ = pair.send(0x30000000+id, 1100)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(time.Second)
	filled := sampleMemory()
	buffered := pair.server.streams.buffered.Load()
	t.Logf("connected %v; after 11 MB on 50 new ids %v (+%.1f MB, %d bytes buffered, budget %d)",
		connected, filled, megabytes(connected, filled), buffered, budget)
	if buffered > budget {
		t.Fatalf("buffers hold %d bytes, budget %d", buffered, budget)
	}
	// A buffer's storage doubles as it fills and never shrinks, so it can
	// be up to twice what it holds.
	if growth := megabytes(connected, filled); growth > 6 {
		t.Fatalf("server kept %.1f MB, want at most 6", growth)
	}
	if pair.server.streams.exceeded.Load() {
		t.Fatal("50 stream ids closed the peer")
	}
}

// Chrome announces simulcast layers by RID alone, no a=ssrc lines, so the
// server learns their ids from the first packets: those streams go through
// the guard as undeclared ones before pion hands them to a receiver.
func TestSimulcastLayersKnownOnlyByRIDStillArrive(t *testing.T) {
	pair := newUndeclaredPair(t, pairOptions{stripSSRCLines: true, simulcast: true})
	defer pair.close()
	pair.mu.Lock()
	rids := fmt.Sprint(pair.rids)
	pair.mu.Unlock()
	if !strings.Contains(rids, "low") || !strings.Contains(rids, "mid") || !strings.Contains(rids, "high") {
		t.Fatalf("server tracks %s, want low, mid and high", rids)
	}
	if pair.server.streams.exceeded.Load() {
		t.Fatal("three simulcast layers hit the stream limit")
	}
	t.Logf("open read streams: %d RTP, %d RTCP", pair.server.streams.rtp.Load(), pair.server.streams.rtcp.Load())
}

// With a buffer factory set, pion starts reading a retransmission stream
// only once the application reads its track. A resend on the negotiated
// retransmission stream must still reach the track.
func TestRetransmissionOfANegotiatedStreamStillArrives(t *testing.T) {
	pair := newUndeclaredPair(t, pairOptions{})
	defer pair.close()
	parameters := pair.sender.GetParameters()
	rtxSSRC := uint32(parameters.Encodings[0].RTX.SSRC)
	if rtxSSRC == 0 {
		t.Fatal("client negotiated no retransmission stream")
	}
	var rtxType uint8
	for _, codec := range parameters.Codecs {
		if codec.MimeType == pion.MimeTypeRTX && codec.SDPFmtpLine == fmt.Sprintf("apt=%d", parameters.Codecs[0].PayloadType) {
			rtxType = uint8(codec.PayloadType)
		}
	}
	if rtxType == 0 {
		t.Fatalf("no retransmission payload type for %v", parameters.Codecs[0])
	}
	const original = 50000
	payload := make([]byte, 2+20)
	binary.BigEndian.PutUint16(payload, original)
	pair.rewriter.ssrc.Store(rtxSSRC)
	pair.rewriter.payloadType.Store(uint32(rtxType) | 0x100)
	pair.sequence++
	err := pair.tracks[0].WriteRTP(&rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: 7, Timestamp: uint32(pair.sequence) * 3000},
		Payload: payload,
	})
	pair.rewriter.ssrc.Store(0)
	pair.rewriter.payloadType.Store(0)
	if err != nil {
		t.Fatalf("client write resend: %v", err)
	}
	// A track's Read waiting for the stream does not wake for a resend
	// (the router polls with a read deadline for that), so the stream goes
	// on as a live one would.
	deadline := time.Now().Add(3 * time.Second)
	for {
		pair.mu.Lock()
		arrived := pair.received[original]
		pair.mu.Unlock()
		if arrived {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the resend never reached the track")
		}
		_ = pair.send(0, 20)
		time.Sleep(20 * time.Millisecond)
	}
	if pair.server.streams.exceeded.Load() {
		t.Fatal("a stream and its retransmission stream hit the stream limit")
	}
}

// serverOffers runs one offer/answer round from the server, as the hub does
// when it adds or removes what a participant receives, with candidates in
// the descriptions.
func serverOffers(t *testing.T, server *Peer, client *pion.PeerConnection) {
	t.Helper()
	serverGathered := pion.GatheringCompletePromise(server.Connection())
	if _, err := server.CreateOffer(false); err != nil {
		t.Fatalf("server offer: %v", err)
	}
	<-serverGathered
	if err := client.SetRemoteDescription(*server.Connection().LocalDescription()); err != nil {
		t.Fatalf("client set offer: %v", err)
	}
	clientGathered := pion.GatheringCompletePromise(client)
	answer, err := client.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("client answer: %v", err)
	}
	if err := client.SetLocalDescription(answer); err != nil {
		t.Fatalf("client set answer: %v", err)
	}
	<-clientGathered
	if err := server.SetRemoteAnswer(client.LocalDescription().SDP); err != nil {
		t.Fatalf("server set answer: %v", err)
	}
}

// A stream the server stops sending can come back as RTCP on its old id:
// the receiver goes on reporting on it until the renegotiation reaches it,
// and pion keeps a read stream for that report for good, besides the one
// for the retransmission stream, which it never closes. Each round adds a
// track to a pion client (which sends a receiver report about every second,
// as a browser does), removes it, and renegotiates only after the client
// has had time to report on it. 30 rounds left 60 RTCP streams, two a
// track; they are on the server's own ids and must not count toward
// maxRTCPReadStreams, or a viewer in a busy meeting would be disconnected.
func TestRemovedTracksDoNotCountTowardTheStreamLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about half a minute")
	}
	server, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "")
	if err != nil {
		t.Fatalf("server peer: %v", err)
	}
	defer server.Close()
	client, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("client peer: %v", err)
	}
	defer client.Close()
	client.OnTrack(func(remote *pion.TrackRemote, _ *pion.RTPReceiver) {
		go func() {
			buf := make([]byte, 1500)
			for {
				if _, _, err := remote.Read(buf); err != nil {
					return
				}
			}
		}()
	})
	// A data channel lets the first offer connect before any track.
	if _, err := server.Connection().CreateDataChannel("keepalive", nil); err != nil {
		t.Fatalf("data channel: %v", err)
	}
	serverOffers(t, server, client)
	const rounds = 8
	var sequence uint16
	for round := 0; round < rounds; round++ {
		track, err := pion.NewTrackLocalStaticRTP(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8},
			fmt.Sprintf("video-%d", round), "server")
		if err != nil {
			t.Fatalf("server track: %v", err)
		}
		sender, err := server.AddTrack(track)
		if err != nil {
			t.Fatalf("server add track: %v", err)
		}
		serverOffers(t, server, client)
		// Long enough for the client's reports to name the stream.
		for range 75 {
			sequence++
			_ = track.WriteRTP(&rtp.Packet{
				Header:  rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: uint32(sequence) * 3000},
				Payload: make([]byte, 100),
			})
			time.Sleep(20 * time.Millisecond)
		}
		if err := server.RemoveTrack(sender); err != nil {
			t.Fatalf("server remove track: %v", err)
		}
		time.Sleep(1500 * time.Millisecond)
		serverOffers(t, server, client)
	}
	time.Sleep(2 * time.Second)
	own, counted := server.streams.ownRTCP.Load(), server.streams.rtcp.Load()
	t.Logf("after %d tracks added and removed: %d RTCP streams on the server's own ids, %d counted, %d RTP",
		rounds, own, counted, server.streams.rtp.Load())
	if own < rounds {
		t.Fatalf("%d RTCP streams on the server's own ids after %d rounds; the measurement did not reproduce", own, rounds)
	}
	if counted > 2 {
		t.Fatalf("%d RTCP streams counted toward the limit after %d rounds", counted, rounds)
	}
	if server.streams.exceeded.Load() {
		t.Fatal("coming and going hit the stream limit")
	}
}
