package turnserver

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"SlowMeet/internal/config"

	"github.com/pion/stun/v4"
)

// flakyListener fails Accept a number of times before handing out
// connections, the way a host briefly out of file descriptors does.
type flakyListener struct {
	net.Listener
	mu       sync.Mutex
	failures int
}

func (l *flakyListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	fail := l.failures > 0
	if fail {
		l.failures--
	}
	l.mu.Unlock()
	if fail {
		return nil, &net.OpError{Op: "accept", Net: "tcp", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

func TestRetryListenerKeepsAcceptingAfterATransientError(t *testing.T) {
	inner, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	listener := &retryListener{
		Listener: &flakyListener{Listener: inner, failures: 3},
		name:     "tcp",
		logger:   slog.New(slog.NewTextHandler(&logs, nil)),
	}
	defer listener.Close()

	client, err := net.DialTimeout("tcp4", inner.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	accepted := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
		accepted <- err
	}()
	select {
	case err := <-accepted:
		if err != nil {
			t.Fatalf("Accept() returned %v after transient failures, want a connection", err)
		}
	case <-time.After(testTimeout):
		t.Fatal("Accept() did not recover from transient failures")
	}
	if got := strings.Count(logs.String(), "turn_server_accept_failed"); got != 3 {
		t.Fatalf("logged %d accept failures, want 3:\n%s", got, logs.String())
	}

	// Closing is the one error Accept reports.
	closed := make(chan error, 1)
	go func() {
		_, err := listener.Accept()
		closed <- err
	}()
	time.Sleep(50 * time.Millisecond)
	_ = listener.Close()
	select {
	case err := <-closed:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("Accept() after Close = %v, want net.ErrClosed", err)
		}
	case <-time.After(testTimeout):
		t.Fatal("Accept() did not return after Close")
	}
}

func TestTLSListenerClosesAClientThatNeverHandshakes(t *testing.T) {
	inner, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := writeCertificate(t, t.TempDir(), "relay.test")
	certificates := newCertReloader(certFile, keyFile, quietLogger())
	listener := newTLSListener(inner, &tls.Config{GetCertificate: certificates.GetCertificate},
		200*time.Millisecond, streamIdleTimeouts{}, quietLogger())
	defer listener.Close()

	// Connected and silent: closed once the handshake time is up.
	silent, err := net.DialTimeout("tcp4", inner.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	if err := silent.SetReadDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if _, err := io.Copy(io.Discard, silent); err != nil {
		t.Fatalf("a client that never handshakes was not closed: %v", err)
	}
	if waited := time.Since(started); waited < 150*time.Millisecond {
		t.Fatalf("the silent client was closed after %v, before the handshake timeout", waited)
	}

	// A proper client meanwhile gets a connection whose handshake is done.
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	client, err := tls.DialWithDialer(&net.Dialer{Timeout: testTimeout}, "tcp4", inner.Addr().String(),
		&tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("TLS client: %v", err)
	}
	defer client.Close()
	select {
	case conn := <-accepted:
		defer conn.Close()
		framed, ok := conn.(*framedConn)
		if !ok {
			t.Fatalf("Accept() returned %T, want a connection that frames TURN", conn)
		}
		secured, ok := framed.Conn.(*tls.Conn)
		if !ok || !secured.ConnectionState().HandshakeComplete {
			t.Fatalf("the framed connection is %T, want a *tls.Conn with its handshake complete", framed.Conn)
		}
	case <-time.After(testTimeout):
		t.Fatal("Accept() did not return the connection whose handshake succeeded")
	}

	// After Close, Accept reports it and pending handshakes are dropped.
	_ = listener.Close()
	if _, err := listener.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Accept() after Close = %v, want net.ErrClosed", err)
	}
}

func TestStartWarnsWhenTheSFUPortRangeIsUnknown(t *testing.T) {
	started := func(cfg config.Config) string {
		var logs bytes.Buffer
		server, err := start(cfg, slog.New(slog.NewTextHandler(&logs, nil)), "127.0.0.1")
		if err != nil {
			t.Fatalf("start relay: %v", err)
		}
		_ = server.Close()
		return logs.String()
	}

	unrestricted := testConfig(t, 4)
	unrestricted.ICEUDPPortMin, unrestricted.ICEUDPPortMax = 0, 0
	if logs := started(unrestricted); !strings.Contains(logs, "turn_server_any_peer_port") ||
		!strings.Contains(logs, "sfu_ports=any") {
		t.Fatalf("no warning that the relay forwards to any port:\n%s", logs)
	}

	restricted := testConfig(t, 4)
	restricted.ICEUDPPortMin, restricted.ICEUDPPortMax = freeRelayRange(t, 4)
	if logs := started(restricted); strings.Contains(logs, "turn_server_any_peer_port") {
		t.Fatalf("warned although the SFU's ports are known:\n%s", logs)
	}
}

func TestFailedTLSHandshakesDoNotUseUpTheConnectionLimit(t *testing.T) {
	// The TLS port faces the internet: scanners and aborted clients fail
	// handshakes all day. Each failure must give its connection slot back, or
	// TURN over TLS stops accepting once the limit's worth have failed.
	cfg := testConfig(t, 4)
	cfg.TURNServerTLSPort = freeTCPPort(t)
	cfg.TURNServerTLSCertFile, cfg.TURNServerTLSKeyFile = writeCertificate(t, t.TempDir(), "relay.test")
	server, err := startWith(cfg, quietLogger(), startOptions{listenHost: "127.0.0.1", streamClients: 2})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()

	for attempt := range 5 {
		conn, err := net.DialTimeout("tcp", server.tls.Addr().String(), testTimeout)
		if err != nil {
			t.Fatalf("attempt %d: connect: %v", attempt, err)
		}
		if _, err := conn.Write([]byte("GET / HTTP/1.0\r\n\r\n")); err != nil {
			t.Fatalf("attempt %d: write: %v", attempt, err)
		}
		// The relay answers with a TLS alert at most, then closes.
		if err := conn.SetReadDeadline(time.Now().Add(testTimeout)); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, conn); err != nil {
			t.Fatalf("attempt %d: the relay kept a connection whose handshake failed: %v", attempt, err)
		}
		_ = conn.Close()
	}

	username, password := browserCredentials(t, cfg)
	relay, err := newTURNClient(t, server, "tls", username, password).Allocate()
	if err != nil {
		t.Fatalf("allocate over TLS after failed handshakes: %v", err)
	}
	_ = relay.Close()
}

func TestCloseDisconnectsStreamClients(t *testing.T) {
	// The TURN library closes its listeners, not the connections they
	// accepted. Without the relay closing those itself, a client that never
	// allocated would stay connected to a relay that no longer serves it.
	cfg := testConfig(t, 4)
	server := startRelay(t, cfg)
	client, err := net.DialTimeout("tcp", server.tcp.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if !stunBinding(t, client, testTimeout) {
		t.Fatal("the client was not served")
	}
	if err := server.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(testTimeout))
	_, err = client.Read(make([]byte, 1))
	var timeout net.Error
	if err == nil || (errors.As(err, &timeout) && timeout.Timeout()) {
		t.Fatalf("the relay kept a TURN-over-TCP client connected after Close: %v", err)
	}
	if got := server.Stats().TCPConnections; got != 0 {
		t.Fatalf("Stats().TCPConnections = %d after Close, want 0", got)
	}
}

// waitClosedByRelay reads from conn until the relay closes it, and fails the
// test when that does not happen within testTimeout.
func waitClosedByRelay(t *testing.T, conn net.Conn, what string) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	_, err := io.Copy(io.Discard, conn)
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatalf("the relay kept %s open", what)
	}
}

func TestStreamConnectionsWithoutAnAllocationAreClosed(t *testing.T) {
	// The TURN library never times out a stream connection, so connections
	// that never allocate would hold every slot of the connection limit and
	// lock browsers out of TURN over TCP and TLS. Frames alone, such as
	// Binding requests, must not keep such a connection open.
	cfg := testConfig(t, 4)
	cfg.TURNServerTLSPort = freeTCPPort(t)
	cfg.TURNServerTLSCertFile, cfg.TURNServerTLSKeyFile = writeCertificate(t, t.TempDir(), "relay.test")
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1", streamClients: 2,
		streamIdle: streamIdleTimeouts{allocate: 2 * time.Second, allocated: time.Hour},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()

	silent, err := net.DialTimeout("tcp", server.tcp.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	chatty, err := net.DialTimeout("tcp", server.tcp.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer chatty.Close()
	start := time.Now()
	// Binding requests keep coming for longer than the allocate window, so
	// the connection is only closed if frames do not extend it.
	for time.Since(start) < 2500*time.Millisecond {
		if !stunBinding(t, chatty, testTimeout) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	waitClosedByRelay(t, silent, "a silent TCP connection")
	waitClosedByRelay(t, chatty, "a TCP connection that only sends Binding requests")

	tlsDialer := &net.Dialer{Timeout: testTimeout}
	silentTLS, err := tls.DialWithDialer(tlsDialer, "tcp", server.tls.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("connect over TLS: %v", err)
	}
	defer silentTLS.Close()
	waitClosedByRelay(t, silentTLS, "a silent TLS connection")

	// Their slots are free again: a browser can allocate.
	username, password := browserCredentials(t, cfg)
	for _, transport := range []string{"tcp", "tls"} {
		relay, err := newTURNClient(t, server, transport, username, password).Allocate()
		if err != nil {
			t.Fatalf("allocate over %s after idle connections: %v", transport, err)
		}
		_ = relay.Close()
	}
}

func TestStreamConnectionWithAnAllocationOutlivesTheAllocateTimeout(t *testing.T) {
	cfg := testConfig(t, 4)
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1",
		streamIdle: streamIdleTimeouts{allocate: 2 * time.Second, allocated: time.Hour},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()
	username, password := browserCredentials(t, cfg)
	relay, err := newTURNClient(t, server, "tcp", username, password).Allocate()
	if err != nil {
		t.Fatalf("allocate over TCP: %v", err)
	}
	defer relay.Close()
	time.Sleep(2500 * time.Millisecond)
	if stats := server.Stats(); stats.TCPConnections != 1 || stats.Allocations != 1 {
		t.Fatalf("Stats() = %+v past the allocate timeout, want the allocated connection kept", stats)
	}
}

func TestSilentAllocatedStreamConnectionIsClosed(t *testing.T) {
	cfg := testConfig(t, 4)
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1",
		streamIdle: streamIdleTimeouts{allocate: time.Hour, allocated: 300 * time.Millisecond},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()
	username, password := browserCredentials(t, cfg)
	relay, err := newTURNClient(t, server, "tcp", username, password).Allocate()
	if err != nil {
		t.Fatalf("allocate over TCP: %v", err)
	}
	defer relay.Close()
	deadline := time.Now().Add(testTimeout)
	for stats := server.Stats(); stats.TCPConnections != 0 || stats.Allocations != 0; stats = server.Stats() {
		if time.Now().After(deadline) {
			t.Fatalf("Stats() = %+v, want the silent allocated connection and its allocation gone", stats)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stunMessage builds a STUN message of the given type and attributes.
func stunMessage(messageType uint16, attributes []byte) []byte {
	msg := make([]byte, stunHeaderSize, stunHeaderSize+len(attributes))
	binary.BigEndian.PutUint16(msg, messageType)
	binary.BigEndian.PutUint16(msg[2:], uint16(len(attributes)))
	binary.BigEndian.PutUint32(msg[4:], stunMagicCookie)
	return append(msg, attributes...)
}

// lifetimeAttribute is a STUN LIFETIME attribute of the given seconds.
func lifetimeAttribute(seconds uint32) []byte {
	attr := []byte{0, 0x0d, 0, 4, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(attr[4:], seconds)
	return attr
}

func TestFramedConnTracksTheAllocationLifetime(t *testing.T) {
	framed, client := framedPipe(t)
	defer client.Close()
	go io.Copy(io.Discard, client)
	tests := []struct {
		name    string
		message []byte
		// want is the lifetime the connection should note, 0 for none.
		want time.Duration
	}{
		{"an Allocate success", stunMessage(stunAllocateSuccess, lifetimeAttribute(600)), 600 * time.Second},
		{"a Refresh success that extends the allocation", stunMessage(stunRefreshSuccess, lifetimeAttribute(1200)), 1200 * time.Second},
		{"a Refresh success with LIFETIME 0", stunMessage(stunRefreshSuccess, lifetimeAttribute(0)), 0},
		{"an Allocate success without LIFETIME", stunMessage(stunAllocateSuccess, nil), maximumAllocationLifetime},
		{"a Refresh success with a short LIFETIME", stunMessage(stunRefreshSuccess, lifetimeAttribute(1)), time.Second},
	}
	for _, test := range tests {
		before := time.Since(framed.start)
		if _, err := framed.Write(test.message); err != nil {
			t.Fatalf("%s: write: %v", test.name, err)
		}
		after := time.Since(framed.start)
		ends := time.Duration(framed.allocationEnds.Load())
		if test.want == 0 {
			if ends != 0 {
				t.Fatalf("after %s the allocation ends %v after start, want none", test.name, ends)
			}
			continue
		}
		if ends < before+test.want || ends > after+test.want {
			t.Fatalf("after %s the allocation ends %v after start, want %v from the write (%v to %v)",
				test.name, ends, test.want, before+test.want, after+test.want)
		}
	}
}

// rawStreamTURN speaks TURN over a TCP connection without a client library,
// so a test can ask for any LIFETIME, or stop refreshing, as a misbehaving
// client would.
type rawStreamTURN struct {
	t                  *testing.T
	conn               net.Conn
	username, password string
	realm              stun.Realm
	nonce              stun.Nonce
}

func dialRawStreamTURN(t *testing.T, server *Server, username, password string) *rawStreamTURN {
	t.Helper()
	conn, err := net.DialTimeout("tcp", server.tcp.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &rawStreamTURN{t: t, conn: conn, username: username, password: password}
}

// roundTrip sends a request and returns the response to it.
func (c *rawStreamTURN) roundTrip(setters ...stun.Setter) *stun.Message {
	c.t.Helper()
	return c.exchange(c.build(setters...))
}

// build builds a request with a new transaction ID.
func (c *rawStreamTURN) build(setters ...stun.Setter) *stun.Message {
	c.t.Helper()
	request, err := stun.Build(append([]stun.Setter{stun.TransactionID}, setters...)...)
	if err != nil {
		c.t.Fatalf("build request: %v", err)
	}
	return request
}

// exchange sends a request, as is, and returns the response to it.
func (c *rawStreamTURN) exchange(request *stun.Message) *stun.Message {
	c.t.Helper()
	if _, err := c.conn.Write(request.Raw); err != nil {
		c.t.Fatalf("send request: %v", err)
	}
	if err := c.conn.SetReadDeadline(time.Now().Add(testTimeout)); err != nil {
		c.t.Fatal(err)
	}
	header := make([]byte, stunHeaderSize)
	if _, err := io.ReadFull(c.conn, header); err != nil {
		c.t.Fatalf("no answer to %v: %v", request.Type, err)
	}
	raw := append(header, make([]byte, binary.BigEndian.Uint16(header[2:]))...)
	if _, err := io.ReadFull(c.conn, raw[stunHeaderSize:]); err != nil {
		c.t.Fatalf("truncated answer to %v: %v", request.Type, err)
	}
	response := &stun.Message{Raw: raw}
	if err := response.Decode(); err != nil {
		c.t.Fatalf("decode answer to %v: %v", request.Type, err)
	}
	return response
}

// authenticated sends an authenticated request of the given method and
// returns the response to it.
func (c *rawStreamTURN) authenticated(method stun.Method, setters ...stun.Setter) *stun.Message {
	c.t.Helper()
	return c.exchange(c.buildAuthenticated(method, setters...))
}

// buildAuthenticated builds an authenticated request of the given method; the
// first one learns the realm and nonce from the relay's challenge.
func (c *rawStreamTURN) buildAuthenticated(method stun.Method, setters ...stun.Setter) *stun.Message {
	c.t.Helper()
	messageType := stun.NewType(method, stun.ClassRequest)
	if c.nonce == nil {
		challenge := c.roundTrip(append([]stun.Setter{messageType}, setters...)...)
		if err := c.realm.GetFrom(challenge); err != nil {
			c.t.Fatalf("challenge without a realm: %v", err)
		}
		if err := c.nonce.GetFrom(challenge); err != nil {
			c.t.Fatalf("challenge without a nonce: %v", err)
		}
	}
	return c.build(append(append([]stun.Setter{messageType}, setters...),
		stun.NewUsername(c.username), c.realm, c.nonce,
		stun.NewLongTermIntegrity(c.username, c.realm.String(), c.password))...)
}

func rawLifetime(seconds uint32) stun.Setter {
	return stun.RawAttribute{Type: stunAttrLifetime, Value: binary.BigEndian.AppendUint32(nil, seconds)}
}

// allocate asks for a UDP relay with the given LIFETIME and fails the test
// unless the relay grants it.
func (c *rawStreamTURN) allocate(seconds uint32) {
	c.t.Helper()
	c.sendAllocate(c.allocateRequest(seconds))
}

// allocateRequest builds an Allocate request for a UDP relay with the given
// LIFETIME, which a test can then send more than once.
func (c *rawStreamTURN) allocateRequest(seconds uint32) *stun.Message {
	c.t.Helper()
	return c.buildAuthenticated(stun.MethodAllocate,
		stun.RawAttribute{Type: stun.AttrRequestedTransport, Value: []byte{17, 0, 0, 0}},
		rawLifetime(seconds))
}

// sendAllocate sends an Allocate request and fails the test unless the relay
// answers it with success.
func (c *rawStreamTURN) sendAllocate(request *stun.Message) {
	c.t.Helper()
	if response := c.exchange(request); response.Type.Class != stun.ClassSuccessResponse {
		c.t.Fatalf("Allocate was answered with %v", response.Type)
	}
}

// refresh refreshes the allocation with the given LIFETIME and fails the
// test unless the relay accepts it.
func (c *rawStreamTURN) refresh(seconds uint32) {
	c.t.Helper()
	if response := c.authenticated(stun.MethodRefresh, rawLifetime(seconds)); response.Type.Class != stun.ClassSuccessResponse {
		c.t.Fatalf("Refresh was answered with %v", response.Type)
	}
}

// waitStats polls the relay until done accepts its Stats, and fails the test
// with what describes the wait when that does not happen within testTimeout.
func waitStats(t *testing.T, server *Server, what string, done func(Stats) bool) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for stats := server.Stats(); !done(stats); stats = server.Stats() {
		if time.Now().After(deadline) {
			t.Fatalf("Stats() = %+v, want %s", stats, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestExpiredAllocationDoesNotHoldAStreamSlot(t *testing.T) {
	// The TURN library deletes an allocation whose lifetime runs out without
	// closing its connection, and the deletion gives the subject's quota slot
	// back. If the connection stayed on the long idle timeout, one credential
	// could allocate with a short LIFETIME, let it lapse, allocate again on a
	// new connection, and so hold every slot of the connection limit while
	// the quota counts nothing. Binding requests must not keep it open.
	cfg := testConfig(t, 4)
	cfg.TURNServerAllocationQuota = 1
	const slots = 2
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1", streamClients: slots,
		streamIdle: streamIdleTimeouts{allocate: time.Second, allocated: time.Hour},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()
	username, password := browserCredentials(t, cfg)

	var lapsed []*rawStreamTURN
	for range slots {
		client := dialRawStreamTURN(t, server, username, password)
		// Allowed although the quota is one: the previous allocation lapsed.
		client.allocate(1)
		waitStats(t, server, "the 1-second allocation gone", func(stats Stats) bool { return stats.Allocations == 0 })
		lapsed = append(lapsed, client)
	}
	// Binding requests keep coming for longer than the lifetime plus the
	// allocate window, so the connections are only closed if frames do not
	// extend that.
	start := time.Now()
	open := slices.Clone(lapsed)
	for len(open) > 0 && time.Since(start) < 3*time.Second {
		// A closed connection gets no more requests: writing to it would fail.
		open = slices.DeleteFunc(open, func(client *rawStreamTURN) bool {
			return !stunBinding(t, client.conn, testTimeout)
		})
		time.Sleep(50 * time.Millisecond)
	}
	for _, client := range lapsed {
		waitClosedByRelay(t, client.conn, "a TCP connection whose allocation expired")
	}
	waitStats(t, server, "every stream slot free again", func(stats Stats) bool { return stats.TCPConnections == 0 })

	// The slots are free again: a browser can allocate.
	relay, err := newTURNClient(t, server, "tcp", username, password).Allocate()
	if err != nil {
		t.Fatalf("allocate over TCP after the expired allocations: %v", err)
	}
	_ = relay.Close()
}

func TestFramedConnIgnoresARetransmittedAllocateSuccess(t *testing.T) {
	framed, client := framedPipe(t)
	defer client.Close()
	go io.Copy(io.Discard, client)
	allocateSuccess := func(id byte) []byte {
		msg := stunMessage(stunAllocateSuccess, lifetimeAttribute(2))
		msg[stunCookieEnd] = id
		return msg
	}
	write := func(msg []byte) time.Duration {
		t.Helper()
		if _, err := framed.Write(msg); err != nil {
			t.Fatalf("write: %v", err)
		}
		return time.Duration(framed.allocationEnds.Load())
	}

	granted := write(allocateSuccess(1))
	time.Sleep(5 * time.Millisecond)
	// The library's answer to a retransmitted Allocate: the same response,
	// with the allocation's lifetime not extended.
	if ends := write(allocateSuccess(1)); ends != granted {
		t.Fatalf("a repeated Allocate success moved the end of the allocation from %v to %v", granted, ends)
	}
	// Once the lifetime is over the library has deleted the allocation, so
	// a success with the same transaction ID granted a new one.
	framed.allocationEnds.Store(1)
	if ends := write(allocateSuccess(1)); ends <= granted {
		t.Fatalf("an Allocate success after the lifetime ran out left the end at %v, want past %v", ends, granted)
	}
}

func TestRetransmittedAllocateDoesNotKeepAStreamConnection(t *testing.T) {
	// The TURN library answers a retransmitted Allocate with a copy of the
	// first success response, LIFETIME included, without extending the
	// allocation. If the copy counted as a new grant, a client could resend
	// its Allocate just before the lifetime ran out and keep the connection,
	// and its stream slot, for another lifetime after the allocation and its
	// quota slot were gone.
	cfg := testConfig(t, 4)
	cfg.TURNServerAllocationQuota = 1
	const allocateWindow = time.Second
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1", streamClients: 2,
		streamIdle: streamIdleTimeouts{allocate: allocateWindow, allocated: time.Hour},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()
	username, password := browserCredentials(t, cfg)
	client := dialRawStreamTURN(t, server, username, password)

	const lifetime = 4 * time.Second
	request := client.allocateRequest(uint32(lifetime / time.Second))
	allocated := time.Now()
	client.sendAllocate(request)
	time.Sleep(lifetime - 500*time.Millisecond)
	// The same request again, transaction ID and all: the library treats it
	// as a retransmission and repeats its success response.
	client.sendAllocate(request)
	waitStats(t, server, "the allocation gone at the end of its lifetime", func(stats Stats) bool { return stats.Allocations == 0 })

	// The connection gets the allocate window after the end of the lifetime,
	// whatever it sends, and not a new lifetime from the retransmission. A
	// second covers scheduling.
	closeBy := allocated.Add(lifetime + allocateWindow + time.Second)
	for time.Now().Before(closeBy) && stunBinding(t, client.conn, testTimeout) {
		time.Sleep(50 * time.Millisecond)
	}
	if !time.Now().Before(closeBy) {
		t.Fatalf("the relay kept the connection open %v after the allocation, past the end of its %v lifetime plus the allocate window",
			time.Since(allocated).Round(time.Millisecond), lifetime)
	}
	waitClosedByRelay(t, client.conn, "a TCP connection whose retransmitted Allocate outlived its allocation")
	waitStats(t, server, "the stream slot free again", func(stats Stats) bool { return stats.TCPConnections == 0 })
}

func TestRefreshingClientKeepsItsStreamConnection(t *testing.T) {
	// A browser refreshes its allocation before the lifetime runs out. Each
	// Refresh moves the end of the lifetime, so the connection stays open
	// well past the lifetime it first asked for.
	cfg := testConfig(t, 4)
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1",
		streamIdle: streamIdleTimeouts{allocate: time.Second, allocated: time.Hour},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()
	username, password := browserCredentials(t, cfg)
	client := dialRawStreamTURN(t, server, username, password)
	client.allocate(2)
	// Four seconds of refreshes: twice the first lifetime plus the allocate
	// window and then some.
	for range 8 {
		time.Sleep(500 * time.Millisecond)
		client.refresh(2)
	}
	if !stunBinding(t, client.conn, testTimeout) {
		t.Fatal("the relay closed a connection whose allocation was kept refreshed")
	}
	if stats := server.Stats(); stats.TCPConnections != 1 || stats.Allocations != 1 {
		t.Fatalf("Stats() = %+v, want the refreshed connection and its allocation kept", stats)
	}
}

func TestDeallocatingRefreshReleasesTheStreamConnection(t *testing.T) {
	// A Refresh with LIFETIME 0 releases the allocation at once. The
	// connection is then back under the allocate window counted from when it
	// was accepted, which has passed, so it closes.
	cfg := testConfig(t, 4)
	server, err := startWith(cfg, quietLogger(), startOptions{
		listenHost: "127.0.0.1",
		streamIdle: streamIdleTimeouts{allocate: time.Second, allocated: time.Hour},
	})
	if err != nil {
		t.Fatalf("start relay: %v", err)
	}
	defer server.Close()
	username, password := browserCredentials(t, cfg)
	client := dialRawStreamTURN(t, server, username, password)
	client.allocate(600)
	time.Sleep(1500 * time.Millisecond)
	if !stunBinding(t, client.conn, testTimeout) {
		t.Fatal("the relay closed a connection that holds an allocation")
	}
	client.refresh(0)
	waitClosedByRelay(t, client.conn, "a TCP connection whose allocation was released")
	waitStats(t, server, "the connection and its allocation gone", func(stats Stats) bool {
		return stats.TCPConnections == 0 && stats.Allocations == 0
	})
}
