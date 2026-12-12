//go:build linux

package turnserver

import (
	"net"
	"reflect"
	"syscall"
	"testing"
	"time"
)

// tcpOption reads an IPPROTO_TCP option from a TCP connection.
func tcpOption(t *testing.T, conn net.Conn, option int, name string) int {
	t.Helper()
	// An accepted connection is the TCP socket inside the wrapper that makes
	// its reads and writes raw (internal/rawsock).
	raw, err := tcpConnUnder(t, conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var (
		value     int
		optionErr error
	)
	if err := raw.Control(func(fd uintptr) {
		value, optionErr = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, option)
	}); err != nil {
		t.Fatal(err)
	}
	if optionErr != nil {
		t.Fatalf("read %s: %v", name, optionErr)
	}
	return value
}

// userTimeout reads TCP_USER_TIMEOUT from a TCP connection.
func userTimeout(t *testing.T, conn net.Conn) time.Duration {
	t.Helper()
	return time.Duration(tcpOption(t, conn, tcpUserTimeout, "TCP_USER_TIMEOUT")) * time.Millisecond
}

// notSentLowat reads TCP_NOTSENT_LOWAT from a TCP connection. A socket that
// was never given one is limited by the net.ipv4.tcp_notsent_lowat sysctl,
// by default not at all; a plain TCP socket then reads as zero, and one that
// Go accepted through a Multipath TCP listener has been seen to read as -1.
func notSentLowat(t *testing.T, conn net.Conn) int {
	t.Helper()
	return tcpOption(t, conn, tcpNotSentLowat, "TCP_NOTSENT_LOWAT")
}

// tcpConnUnder returns the TCP connection inside the wrappers a listener put
// around it. The connection limit's wrapper is an unexported struct that
// embeds the net.Conn it counts, which is what this follows.
func tcpConnUnder(t *testing.T, conn net.Conn) *net.TCPConn {
	t.Helper()
	for range 8 {
		if tcp, ok := conn.(*net.TCPConn); ok {
			return tcp
		}
		value := reflect.ValueOf(conn)
		if value.Kind() == reflect.Pointer {
			value = value.Elem()
		}
		if value.Kind() != reflect.Struct {
			break
		}
		field := value.FieldByName("Conn")
		if !field.IsValid() || !field.CanInterface() {
			break
		}
		inner, ok := field.Interface().(net.Conn)
		if !ok {
			break
		}
		conn = inner
	}
	t.Fatalf("no TCP connection found under %T", conn)
	return nil
}

func TestAcceptedStreamConnectionsGiveUpOnAVanishedClient(t *testing.T) {
	listener, err := listenStream("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	client, err := net.DialTimeout("tcp", listener.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	if got := userTimeout(t, accepted); got != streamUserTimeout {
		t.Fatalf("an accepted connection gives up on unacknowledged data after %s, want %s", got, streamUserTimeout)
	}
	// The dialing side has the kernel's default, which is no limit: the
	// option comes from the listener and nowhere else.
	if got := userTimeout(t, client); got != 0 {
		t.Fatalf("a plain connection has a user timeout of %s, want none", got)
	}
}

func TestAcceptedStreamConnectionsBoundUnsentData(t *testing.T) {
	listener, err := listenStream("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	client, err := net.DialTimeout("tcp", listener.Addr().String(), testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	if got := notSentLowat(t, accepted); got != streamNotSentLowat {
		t.Fatalf("an accepted connection queues up to %d unsent bytes, want %d", got, streamNotSentLowat)
	}
	// The dialing side keeps the kernel's default: the option comes from the
	// listener and nowhere else.
	if got := notSentLowat(t, client); got == streamNotSentLowat {
		t.Fatalf("a plain connection has TCP_NOTSENT_LOWAT %d, want the kernel's default", got)
	}
}

func TestRelayStreamConnectionsCarryTheStreamOptions(t *testing.T) {
	// The user timeout and the unsent-data limit, for the connections a running relay holds: under the
	// connection limit, the registry and, for TLS, the handshake.
	cfg := withTLSListener(t, testConfig(t, 4))
	server := startRelay(t, cfg)
	for transport, conns := range map[string]*streamConns{"tcp": server.tcpConns, "tls": server.tlsConns} {
		dialStream(t, server, transport)
		eventually(t, "the "+transport+" connection is registered", func() bool { return conns.count() == 1 })
		conns.mu.Lock()
		var tracked *streamConn
		for conn := range conns.open {
			tracked = conn
		}
		conns.mu.Unlock()
		tcp := tcpConnUnder(t, tracked.Conn)
		if got := userTimeout(t, tcp); got != streamUserTimeout {
			t.Errorf("a TURN-over-%s connection has a user timeout of %s, want %s", transport, got, streamUserTimeout)
		}
		if got := notSentLowat(t, tcp); got != streamNotSentLowat {
			t.Errorf("a TURN-over-%s connection queues up to %d unsent bytes, want %d", transport, got, streamNotSentLowat)
		}
	}
}

func TestStreamOptionsLeaveOtherConnectionsAlone(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	if err := setStreamUserTimeout(server, streamUserTimeout); err != nil {
		t.Fatalf("setStreamUserTimeout() error = %v for a connection that is not a TCP socket", err)
	}
	if err := setStreamNotSentLowat(server, streamNotSentLowat); err != nil {
		t.Fatalf("setStreamNotSentLowat() error = %v for a connection that is not a TCP socket", err)
	}
}
