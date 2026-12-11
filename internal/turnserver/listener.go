package turnserver

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// tlsHandshakeTimeout bounds a TURN-over-TLS handshake. It is the limit the
// TURN library applies itself.
const tlsHandshakeTimeout = 10 * time.Second

// retryListener keeps a stream listener accepting after a transient failure.
// The TURN library's accept loop ends on the first Accept error, which would
// leave TURN over TCP or TLS dead until the process restarts because the host
// was, say, out of file descriptors for a moment. Accept here only returns an
// error once the listener is closed.
type retryListener struct {
	net.Listener
	name   string
	logger *slog.Logger
}

func (l *retryListener) Accept() (net.Conn, error) {
	delay := 5 * time.Millisecond
	for {
		conn, err := l.Listener.Accept()
		if err == nil {
			return conn, nil
		}
		if errors.Is(err, net.ErrClosed) {
			return nil, err
		}
		l.logger.Warn("turn_server_accept_failed",
			"listener", l.name, "error", err.Error(), "retry_in", delay.String())
		time.Sleep(delay)
		delay = min(2*delay, time.Second)
	}
}

// streamConns are the connections one stream listener (TURN over TCP or TURN
// over TLS) holds open: everything it accepted and has not closed yet, which
// for TLS includes connections still in their handshake. These are the
// connections the listener's limit counts, so the set shows how close the
// listener is to it, and it is what Server.Close closes: the TURN library
// closes only its listeners and would keep serving connected clients.
//
// A nil *streamConns is a listener that does not run.
type streamConns struct {
	transport string
	limit     int
	logger    *slog.Logger
	// atLimit keeps the warning about a full listener from repeating with
	// every connection accepted while it stays full.
	atLimit warningGate

	mu     sync.Mutex
	open   map[*streamConn]struct{}
	closed bool
}

func newStreamConns(transport string, limit int, logger *slog.Logger) *streamConns {
	return &streamConns{
		transport: transport,
		limit:     limit,
		logger:    logger,
		open:      map[*streamConn]struct{}{},
	}
}

// add registers an accepted connection and returns it wrapped, so that closing
// it takes it off the set. After closeAll it closes the connection instead and
// reports false.
func (s *streamConns) add(conn net.Conn) (net.Conn, bool) {
	tracked := &streamConn{Conn: conn, conns: s}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = conn.Close()
		return nil, false
	}
	s.open[tracked] = struct{}{}
	count := len(s.open)
	s.mu.Unlock()
	if count >= s.limit && s.atLimit.open(time.Now()) {
		s.logger.Warn("turn_server_connection_limit_reached",
			"transport", s.transport, "limit", s.limit,
			"hint", "new TURN connections over this transport wait until one closes")
	}
	return tracked, true
}

func (s *streamConns) remove(conn *streamConn) {
	s.mu.Lock()
	delete(s.open, conn)
	s.mu.Unlock()
}

// count returns the number of open connections.
func (s *streamConns) count() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}

// closeAll closes every open connection and makes add refuse later ones.
func (s *streamConns) closeAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	open := make([]*streamConn, 0, len(s.open))
	for conn := range s.open {
		open = append(open, conn)
	}
	s.mu.Unlock()
	for _, conn := range open {
		_ = conn.Close()
	}
}

// streamConn is a connection registered in a streamConns until it is closed.
type streamConn struct {
	net.Conn
	conns *streamConns
}

func (c *streamConn) Close() error {
	c.conns.remove(c)
	return c.Conn.Close()
}

// streamListener registers every connection it accepts in conns. With framed
// set it also returns them as framedConn: that is TURN over TCP, where TURN
// frames start with the first byte. Under TLS the frames are inside the TLS
// stream, so tlsListener frames those connections after the handshake.
type streamListener struct {
	net.Listener
	conns  *streamConns
	framed bool
	// idle bounds how long a framed connection may stay silent.
	idle streamIdleTimeouts
}

func (l *streamListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	tracked, ok := l.conns.add(conn)
	if !ok {
		// The relay is closing; add closed the connection.
		return nil, net.ErrClosed
	}
	if l.framed {
		return newFramedConn(tracked, l.idle), nil
	}
	return tracked, nil
}

const (
	// turnFrameLimit is the frame size from which the TURN library drops a
	// frame instead of handling it (its inbound MTU).
	turnFrameLimit = 1600
	// turnFrameHeaderSize is what both kinds of frame start with: two bytes of
	// message type or channel number, then a two-byte length.
	turnFrameHeaderSize = 4
	stunHeaderSize      = 20
	// stunMagicCookie follows the first four bytes of every STUN message.
	stunMagicCookie = 0x2112A442
	stunCookieEnd   = turnFrameHeaderSize + 4
	// stunTransactionIDSize is the length of the transaction ID that ends
	// the STUN header.
	stunTransactionIDSize = stunHeaderSize - stunCookieEnd
	// framedReadSize is how much a framedConn reads from its connection at a
	// time: enough for a frame of any size it passes on.
	framedReadSize = 2048
)

var errNotATURNFrame = errors.New("stream data is neither a STUN message nor TURN ChannelData")

// framedConn splits a TURN stream connection (TURN over TCP or TLS) into
// frames, so that the TURN library reads whole frames of a bounded size only.
//
// The library frames a stream itself, in a way any client can turn against
// the process, without credentials. It adds a frame's length to the header
// size in 16 bits, so a length near 65535 wraps around to a frame of no bytes
// that is never consumed, and the connection's read loop spins for good. And
// it reads a frame recursively, once more for every chunk that arrives, so a
// large frame sent a byte at a time costs megabytes of stack per connection.
// Handed one whole frame per Read, each smaller than what it would drop
// anyway, it does neither.
//
// A frame is a STUN message (first byte 0x00-0x3F; a 20-byte header whose
// bytes 2-3 give the length of what follows it, and the magic cookie in bytes
// 4-7) or ChannelData (first byte 0x40-0x7F; a 4-byte header whose bytes 2-3
// give the length of the data, which is padded to a multiple of four).
// Anything else is an error, on which the library closes the connection. So
// is ChannelData whose data starts with the magic cookie: the library tells
// the two kinds apart by the cookie alone, would measure such a frame as a
// STUN message and lose track of where frames begin. Nothing a browser sends
// through a relay starts with those bytes.
//
// A frame of turnFrameLimit bytes or more is read past without being stored,
// and Read goes on with the frame after it.
//
// It also closes idle connections, through a read deadline (see
// streamIdleTimeouts): the TURN library never times out a stream connection,
// so connections that send nothing would hold every slot of the listener's
// connection limit for good.
type framedConn struct {
	net.Conn
	reader *bufio.Reader
	// frame is where every frame is assembled. pending is the part of the
	// current one Read has not returned yet.
	frame   [turnFrameLimit]byte
	pending []byte

	idle streamIdleTimeouts
	// start is when the connection was accepted (after the handshake, for
	// TLS). allocationEnds counts from it, which keeps that on the monotonic
	// clock in a value an atomic can hold.
	start time.Time
	// allocateBy is when a connection that has no allocation yet is closed.
	allocateBy time.Time
	// allocationEnds is when the allocation on this connection runs out, in
	// nanoseconds after start, or 0 while it has none. The relay's Allocate
	// and Refresh success responses set it from their LIFETIME. Written by
	// whichever goroutine writes the response, read by the read loop.
	//
	// The TURN library deletes an allocation whose lifetime ran out without
	// telling the connection, and the deletion frees the subject's quota. A
	// sticky "allocated" flag would then keep the connection on the long
	// idle timeout with nothing behind it, so a single credential could hold
	// every slot of the listener's limit.
	allocationEnds atomic.Int64
	// allocateMu guards allocateID, the transaction ID of the last Allocate
	// success response written. The library answers a retransmitted Allocate
	// with a copy of that response, LIFETIME and all, without extending the
	// allocation, so the copy must not move allocationEnds.
	allocateMu sync.Mutex
	allocateID [stunTransactionIDSize]byte
}

// streamIdleTimeouts are how long a TURN stream connection may go without
// sending a frame before the relay closes it.
type streamIdleTimeouts struct {
	// allocate is how long after it is accepted (after the handshake, for
	// TLS) a connection has to obtain an allocation. Frames do not extend it:
	// a browser allocates within its first round trips, and a client that
	// only sends Binding requests must not hold a slot.
	//
	// Once an allocation's lifetime has run out, the connection has this long
	// again, counted from the end of the lifetime and not extended by frames,
	// to obtain a new one.
	allocate time.Duration
	// allocated is how long a connection holding an allocation may stay
	// silent. A client refreshes its allocation within the allocation's
	// lifetime, at most maximumAllocationLifetime, or loses it; consent checks
	// and media over a relay in use come far more often.
	allocated time.Duration
}

const (
	// streamAllocateTimeout is streamIdleTimeouts.allocate in production.
	streamAllocateTimeout = 30 * time.Second
	// maximumAllocationLifetime is the longest allocation lifetime the TURN
	// library grants (its internal/server maximumAllocationLifetime).
	maximumAllocationLifetime = time.Hour
	// streamAllocatedIdleTimeout is streamIdleTimeouts.allocated in
	// production, a minute past the longest lifetime a refresh can ask for.
	streamAllocatedIdleTimeout = maximumAllocationLifetime + time.Minute
)

var defaultStreamIdleTimeouts = streamIdleTimeouts{
	allocate:  streamAllocateTimeout,
	allocated: streamAllocatedIdleTimeout,
}

// stunAllocateSuccess is the STUN message type of an Allocate success
// response (method 0x003, success class).
const stunAllocateSuccess = 0x0103

// stunRefreshSuccess is the STUN message type of a Refresh success response
// (method 0x004, success class). A LIFETIME of zero in it deallocates.
const stunRefreshSuccess = 0x0104

// stunAttrLifetime is the STUN LIFETIME attribute type.
const stunAttrLifetime = 0x000D

// stunLifetime returns the seconds of a STUN message's LIFETIME attribute,
// and false when it has none. The message must be at least stunHeaderSize
// long.
func stunLifetime(msg []byte) (uint32, bool) {
	attrs := msg[stunHeaderSize:]
	for len(attrs) >= 4 {
		attrType := binary.BigEndian.Uint16(attrs)
		length := int(binary.BigEndian.Uint16(attrs[2:]))
		padded := 4 + (length+3)&^3
		if 4+length > len(attrs) {
			return 0, false
		}
		if attrType == stunAttrLifetime && length == 4 {
			return binary.BigEndian.Uint32(attrs[4:]), true
		}
		if padded > len(attrs) {
			return 0, false
		}
		attrs = attrs[padded:]
	}
	return 0, false
}

func newFramedConn(conn net.Conn, idle streamIdleTimeouts) *framedConn {
	c := &framedConn{Conn: conn, reader: bufio.NewReaderSize(conn, framedReadSize), idle: idle, start: time.Now()}
	if idle.allocate > 0 {
		c.allocateBy = c.start.Add(idle.allocate)
	}
	return c
}

// Write passes data to the connection and notes the lifetime of an
// allocation the relay granted or refreshed; a Refresh with LIFETIME 0
// deallocates. The TURN library writes every message to a stream connection
// with one Write.
func (c *framedConn) Write(data []byte) (int, error) {
	n, err := c.Conn.Write(data)
	if err != nil || len(data) < stunHeaderSize ||
		binary.BigEndian.Uint32(data[turnFrameHeaderSize:stunCookieEnd]) != stunMagicCookie {
		return n, err
	}
	messageType := binary.BigEndian.Uint16(data)
	if messageType != stunAllocateSuccess && messageType != stunRefreshSuccess {
		return n, err
	}
	now := time.Since(c.start)
	if messageType == stunAllocateSuccess && !c.grantsAllocation(data, now) {
		return n, err
	}
	seconds, ok := stunLifetime(data)
	if !ok {
		// The library always sends one; without it, assume the longest
		// lifetime it grants.
		seconds = uint32(maximumAllocationLifetime / time.Second)
	}
	if seconds == 0 {
		c.allocationEnds.Store(0)
	} else {
		// Counted from now, a little after the library started the
		// lifetime, so the connection never runs out before the allocation
		// does.
		c.allocationEnds.Store(int64(now + time.Duration(seconds)*time.Second))
	}
	return n, err
}

// grantsAllocation reports whether an Allocate success response, written now
// (after start), granted an allocation rather than repeating the response to
// a retransmitted Allocate, and remembers its transaction ID.
//
// The library repeats the response only while the allocation it created
// exists, which is no longer than allocationEnds. Without this check a client
// could resend its Allocate just before the lifetime ran out and keep the
// connection open for another lifetime after the allocation was deleted.
func (c *framedConn) grantsAllocation(msg []byte, now time.Duration) bool {
	var id [stunTransactionIDSize]byte
	copy(id[:], msg[stunCookieEnd:stunHeaderSize])
	c.allocateMu.Lock()
	defer c.allocateMu.Unlock()
	if id == c.allocateID && now < time.Duration(c.allocationEnds.Load()) {
		return false
	}
	c.allocateID = id
	return true
}

// armReadDeadline sets the read deadline for the next frame.
func (c *framedConn) armReadDeadline() error {
	ends := time.Duration(c.allocationEnds.Load())
	if ends == 0 {
		return c.Conn.SetReadDeadline(c.allocateBy)
	}
	// Past the end of its lifetime the allocation is gone and can no longer
	// be refreshed, so this deadline is fixed: frames do not extend it.
	var deadline time.Time
	if c.idle.allocate > 0 {
		deadline = c.start.Add(ends + c.idle.allocate)
	}
	// Until then, a frame keeps the connection open for the idle timeout.
	if now := time.Now(); c.idle.allocated > 0 && now.Before(c.start.Add(ends)) {
		if idle := now.Add(c.idle.allocated); deadline.IsZero() || idle.Before(deadline) {
			deadline = idle
		}
	}
	return c.Conn.SetReadDeadline(deadline)
}

// Read returns one whole frame, or as much of it as buffer holds; the rest
// then comes with the next calls.
func (c *framedConn) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if len(c.pending) == 0 {
		if err := c.armReadDeadline(); err != nil {
			return 0, err
		}
		if err := c.readFrame(); err != nil {
			return 0, err
		}
	}
	n := copy(buffer, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}

// readFrame reads the next frame the TURN library can handle into c.pending.
func (c *framedConn) readFrame() error {
	for {
		header := c.frame[:turnFrameHeaderSize]
		if _, err := io.ReadFull(c.reader, header); err != nil {
			return err
		}
		length := int(binary.BigEndian.Uint16(header[2:]))
		stunMessage := header[0] < 0x40
		var size int
		switch {
		case stunMessage:
			size = stunHeaderSize + length
		case header[0] < 0x80:
			size = turnFrameHeaderSize + (length+3)&^3
		default:
			return errNotATURNFrame
		}
		read := turnFrameHeaderSize
		if size >= stunCookieEnd {
			// The cookie decides before the rest of the frame is waited for.
			cookie := c.frame[turnFrameHeaderSize:stunCookieEnd]
			if _, err := io.ReadFull(c.reader, cookie); err != nil {
				return err
			}
			read = stunCookieEnd
			if hasCookie := binary.BigEndian.Uint32(cookie) == stunMagicCookie; hasCookie != stunMessage {
				return errNotATURNFrame
			}
		}
		if size >= turnFrameLimit {
			if _, err := io.CopyN(io.Discard, c.reader, int64(size-read)); err != nil {
				return err
			}
			continue
		}
		if _, err := io.ReadFull(c.reader, c.frame[read:size]); err != nil {
			return err
		}
		c.pending = c.frame[:size]
		return nil
	}
}

// tlsListener accepts TURN-over-TLS connections and returns them with the
// handshake already done, as framedConn.
//
// The TURN library performs the handshake itself, but when it fails it returns
// without closing the connection. The connection limit under this listener
// frees a slot only when a connection is closed, so every failed handshake
// (scanners on the port, aborted clients, any attempt while the certificate is
// missing) would hold one for good, until none are left and TURN over TLS
// stops accepting. Handshakes therefore run here, each in its own goroutine so
// a slow client cannot hold up the others, and a failed one closes its
// connection. The library does not handshake again: what it receives is not a
// *tls.Conn, and it would only have done so to read a client certificate,
// which the relay does not ask for.
type tlsListener struct {
	inner   net.Listener
	config  *tls.Config
	timeout time.Duration
	// idle is passed to the framedConn of every handshaken connection.
	idle   streamIdleTimeouts
	logger *slog.Logger

	ready     chan net.Conn
	done      chan struct{}
	closeOnce sync.Once
}

// newTLSListener starts accepting from inner, which is expected to bound the
// number of open connections and so the number of handshakes in progress.
func newTLSListener(inner net.Listener, config *tls.Config, timeout time.Duration, idle streamIdleTimeouts, logger *slog.Logger) *tlsListener {
	listener := &tlsListener{
		inner:   inner,
		config:  config,
		timeout: timeout,
		idle:    idle,
		logger:  logger,
		ready:   make(chan net.Conn),
		done:    make(chan struct{}),
	}
	go listener.acceptLoop()
	return listener
}

func (l *tlsListener) acceptLoop() {
	for {
		conn, err := l.inner.Accept()
		if err != nil {
			l.shutdown()
			return
		}
		go l.handshake(conn)
	}
}

func (l *tlsListener) handshake(conn net.Conn) {
	secured := tls.Server(conn, l.config)
	ctx, cancel := context.WithTimeout(context.Background(), l.timeout)
	defer cancel()
	if err := secured.HandshakeContext(ctx); err != nil {
		if l.logger.Enabled(context.Background(), slog.LevelDebug) {
			l.logger.Debug("turn_server_tls_handshake_failed",
				"remote", conn.RemoteAddr().String(), "error", err.Error())
		}
		_ = secured.Close()
		return
	}
	select {
	case l.ready <- newFramedConn(secured, l.idle):
	case <-l.done:
		_ = secured.Close()
	}
}

func (l *tlsListener) shutdown() {
	l.closeOnce.Do(func() { close(l.done) })
}

func (l *tlsListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.ready:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *tlsListener) Close() error {
	l.shutdown()
	return l.inner.Close()
}

func (l *tlsListener) Addr() net.Addr {
	return l.inner.Addr()
}
