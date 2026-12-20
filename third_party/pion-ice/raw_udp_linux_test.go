// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build linux && (amd64 || arm64)

package ice

// Guard tests for the raw sendto and recvmsg of raw_udp_linux.go: they must
// give what net.UDPConn gives. Like legacy_pair_test.go they use no upstream
// test helpers, so they run in this directory on their own
// (go test -run RawUDP .) and next to upstream's own suite
// (scripts/test-pion-ice-patch.sh).

import (
	"bytes"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pion/transport/v5/packetio"
)

func listenRawUDPTest(t *testing.T, network, address string) *net.UDPConn {
	t.Helper()
	addr, err := net.ResolveUDPAddr(network, address)
	if err != nil {
		t.Fatalf("resolve %s %s: %v", network, address, err)
	}
	conn, err := net.ListenUDP(network, addr)
	if err != nil {
		t.Skipf("listen %s %s: %v", network, address, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err = conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}

	return conn
}

func rawUDPTestPort(conn *net.UDPConn) uint16 {
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Port() //nolint:forcetypeassert
}

// Every pairing of raw and net.UDPConn senders and readers carries the same
// bytes and reports the same source address, on IPv4, IPv6 and an IPv6
// socket that talks to an IPv4 peer.
func TestRawUDPMatchesNetUDPConn(t *testing.T) {
	cases := []struct {
		name, senderNetwork, senderAddress, readerNetwork, readerAddress, readerHost string
	}{
		{"ipv4", "udp4", "127.0.0.1:0", "udp4", "127.0.0.1:0", "127.0.0.1"},
		{"ipv6", "udp6", "[::1]:0", "udp6", "[::1]:0", "::1"},
		{"ipv4 peer on a dual-stack socket", "udp", "[::]:0", "udp4", "127.0.0.1:0", "127.0.0.1"},
		{"dual-stack reader", "udp4", "127.0.0.1:0", "udp", "[::]:0", "127.0.0.1"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			sender := listenRawUDPTest(t, test.senderNetwork, test.senderAddress)
			reader := listenRawUDPTest(t, test.readerNetwork, test.readerAddress)
			destination := netip.AddrPortFrom(netip.MustParseAddr(test.readerHost), rawUDPTestPort(reader))
			rawSend := newUDPSender(sender)
			if rawSend == nil {
				t.Fatal("no raw sender for a UDP socket")
			}
			rawRead := newUDPMessageReader(reader)
			sends := map[string]func([]byte, netip.AddrPort) (int, error){
				"raw": rawSend, "net": sender.WriteToUDPAddrPort,
			}
			reads := map[string]func([]byte, []byte) (int, int, int, netip.AddrPort, error){
				"raw": rawRead, "net": reader.ReadMsgUDPAddrPort,
			}
			var sources []netip.AddrPort
			for sendName, send := range sends {
				for readName, read := range reads {
					payload := []byte("datagram " + sendName + " to " + readName)
					n, err := send(payload, destination)
					if err != nil || n != len(payload) {
						t.Fatalf("%s send: n=%d err=%v", sendName, n, err)
					}
					buf := make([]byte, 1500)
					oob := make([]byte, 128)
					n, _, flags, source, err := read(buf, oob)
					if err != nil {
						t.Fatalf("%s read of a %s send: %v", readName, sendName, err)
					}
					if !bytes.Equal(buf[:n], payload) {
						t.Fatalf("%s read of a %s send: got %q, want %q", readName, sendName, buf[:n], payload)
					}
					if flags&(syscall.MSG_TRUNC|syscall.MSG_CTRUNC) != 0 {
						t.Fatalf("%s read of a %s send: flags %#x", readName, sendName, flags)
					}
					if source.Port() != rawUDPTestPort(sender) {
						t.Fatalf("%s read of a %s send: source %s, want port %d", readName, sendName, source, rawUDPTestPort(sender))
					}
					sources = append(sources, source)
				}
			}
			for _, source := range sources[1:] {
				if source != sources[0] {
					t.Fatalf("raw and net.UDPConn reads disagree on the source address: %v", sources)
				}
			}
		})
	}
}

// The ECN mark of a datagram reaches the candidate's reader through the raw
// recvmsg's control data, as it does through net.UDPConn's.
func TestRawUDPReaderKeepsECN(t *testing.T) {
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	const ect0 ECN = 2 // ECT(0), RFC 3168
	rawSender, err := sender.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var optionErr error
	if err = rawSender.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, int(ect0)) //nolint:gosec
	}); err != nil || optionErr != nil {
		t.Skipf("cannot mark datagrams: %v %v", err, optionErr)
	}
	readPacket, err := newECNPacketReader(reader)
	if err != nil || readPacket == nil {
		t.Fatalf("no ECN reader: %v", err)
	}
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	if _, err = newUDPSender(sender)([]byte("marked"), destination); err != nil {
		t.Fatal(err)
	}
	var attrs packetio.Attributes
	n, _, attrs, err := readPacket(make([]byte, 1500), attrs)
	if err != nil || n != len("marked") {
		t.Fatalf("read: n=%d err=%v", n, err)
	}
	if ecn, ok := attrs.Get(ecnAttributeKey).(ECN); !ok || ecn != ect0 {
		t.Fatalf("ECN attribute = %v (present %v), want ECT(0)", attrs.Get(ecnAttributeKey), ok)
	}
}

// A datagram longer than the buffer is cut the same way by both reads.
func TestRawUDPReaderTruncatesLikeNetUDPConn(t *testing.T) {
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	long := bytes.Repeat([]byte("x"), 100)
	type result struct{ n, flags int }
	var results []result
	for _, read := range []func([]byte, []byte) (int, int, int, netip.AddrPort, error){
		newUDPMessageReader(reader), reader.ReadMsgUDPAddrPort,
	} {
		if _, err := sender.WriteToUDPAddrPort(long, destination); err != nil {
			t.Fatal(err)
		}
		n, _, flags, _, err := read(make([]byte, 40), make([]byte, 128))
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, result{n, flags & syscall.MSG_TRUNC})
	}
	if results[0] != results[1] || results[0].n != 40 || results[0].flags == 0 {
		t.Fatalf("raw read %+v, net.UDPConn read %+v, want 40 bytes and MSG_TRUNC from both", results[0], results[1])
	}
}

// Closing the socket ends a waiting raw read, and later raw sends and reads,
// with net.ErrClosed: the candidate's read loop ends on it without a warning.
func TestRawUDPClosedSocket(t *testing.T) {
	conn := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	read := newUDPMessageReader(conn)
	send := newUDPSender(conn)
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(conn))
	waiting := make(chan error, 1)
	go func() {
		_, _, _, _, err := read(make([]byte, 1500), make([]byte, 128))
		waiting <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-waiting:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("waiting read ended with %v, want net.ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close did not end the waiting read")
	}
	if _, _, _, _, err := read(make([]byte, 1500), make([]byte, 128)); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("read after close: %v, want net.ErrClosed", err)
	}
	if _, err := send([]byte("late"), destination); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("send after close: %v, want net.ErrClosed", err)
	}
}

// A read deadline ends a raw read as it ends net.UDPConn's.
func TestRawUDPReadDeadline(t *testing.T) {
	conn := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	read := newUDPMessageReader(conn)
	if err := conn.SetReadDeadline(time.Now().Add(30 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	_, _, _, _, err := read(make([]byte, 1500), make([]byte, 128))
	var netErr net.Error
	if !errors.Is(err, os.ErrDeadlineExceeded) || !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("read past its deadline: %v, want a timeout", err)
	}
}

// A destination the raw path does not build an address for is left to
// net.UDPConn, with its error.
func TestRawUDPSenderLeavesOtherDestinationsToNetUDPConn(t *testing.T) {
	conn := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	send := newUDPSender(conn)
	for _, destination := range []netip.AddrPort{
		netip.MustParseAddrPort("[::1]:9"),
		netip.MustParseAddrPort("[::ffff:127.0.0.1]:9"),
		{},
	} {
		_, rawErr := send([]byte("x"), destination)
		_, netErr := conn.WriteToUDPAddrPort([]byte("x"), destination)
		if (rawErr == nil) != (netErr == nil) || (rawErr != nil && rawErr.Error() != netErr.Error()) {
			t.Fatalf("to %v: raw sender %v, net.UDPConn %v", destination, rawErr, netErr)
		}
	}
	if n, err := send(nil, netip.MustParseAddrPort("127.0.0.1:9")); err != nil || n != 0 {
		t.Fatalf("empty datagram: n=%d err=%v", n, err)
	}
}

// A send error carries the system call's error number, as net.UDPConn's does.
func TestRawUDPSendErrorNamesTheSystemCall(t *testing.T) {
	conn := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	// Larger than a UDP datagram can be.
	huge := make([]byte, 70000)
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(conn))
	_, rawErr := newUDPSender(conn)(huge, destination)
	_, netErr := conn.WriteToUDPAddrPort(huge, destination)
	if !errors.Is(rawErr, syscall.EMSGSIZE) || !errors.Is(netErr, syscall.EMSGSIZE) {
		t.Fatalf("raw sender %v, net.UDPConn %v, want EMSGSIZE from both", rawErr, netErr)
	}
	var rawOp, netOp *net.OpError
	if !errors.As(rawErr, &rawOp) || !errors.As(netErr, &netOp) || rawOp.Op != netOp.Op || rawOp.Error() != netOp.Error() {
		t.Fatalf("raw sender %v, net.UDPConn %v, want the same error", rawErr, netErr)
	}
}

// Sends from many goroutines on one socket all arrive whole (run with -race).
func TestRawUDPConcurrentSenders(t *testing.T) {
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	if err := reader.SetReadBuffer(4 << 20); err != nil {
		t.Fatal(err)
	}
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	send := newUDPSender(sender)
	read := newUDPMessageReader(reader)
	const writers, perWriter = 8, 100
	received := make(chan int, 1)
	go func() {
		count := 0
		buf := make([]byte, 1500)
		oob := make([]byte, 128)
		for count < writers*perWriter {
			n, _, _, _, err := read(buf, oob)
			if err != nil {
				break
			}
			// Each datagram is one byte value repeated, its length that value.
			if n == 0 || n != int(buf[0]) || !bytes.Equal(buf[:n], bytes.Repeat(buf[:1], n)) {
				break
			}
			count++
		}
		received <- count
	}()
	var group sync.WaitGroup
	for writer := 1; writer <= writers; writer++ {
		group.Add(1)
		go func() {
			defer group.Done()
			payload := bytes.Repeat([]byte{byte(writer * 10)}, writer*10)
			for i := 0; i < perWriter; i++ {
				if n, err := send(payload, destination); err != nil || n != len(payload) {
					t.Errorf("send: n=%d err=%v", n, err)

					return
				}
			}
		}()
	}
	group.Wait()
	if err := reader.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if count := <-received; count != writers*perWriter {
		t.Fatalf("received %d whole datagrams, want %d", count, writers*perWriter)
	}
}

// Neither direction allocates per datagram.
func TestRawUDPDoesNotAllocate(t *testing.T) {
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	send := newUDPSender(sender)
	read := newUDPMessageReader(reader)
	payload := []byte("no allocation")
	buf := make([]byte, 1500)
	oob := make([]byte, 128)
	allocations := testing.AllocsPerRun(200, func() {
		if _, err := send(payload, destination); err != nil {
			t.Fatal(err)
		}
		if _, _, _, _, err := read(buf, oob); err != nil {
			t.Fatal(err)
		}
	})
	if allocations != 0 {
		t.Fatalf("%v allocations per datagram sent and received, want 0", allocations)
	}
}

// MEDIA_RAW_SYSCALLS=0 restores net.UDPConn's own sends and reads.
func TestRawUDPSwitchedOff(t *testing.T) {
	enabled := rawUDPSyscallsEnabled
	rawUDPSyscallsEnabled = false
	t.Cleanup(func() { rawUDPSyscallsEnabled = enabled })
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	if newUDPSender(sender) != nil {
		t.Fatal("raw sender although switched off")
	}
	adapter, ok := asAddrPortReaderWriter(sender).(*udpAddrPortReaderWriter)
	if !ok || adapter.send != nil {
		t.Fatalf("adapter %+v, want net.UDPConn's write", adapter)
	}
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	if _, err := adapter.WriteToAddrPort([]byte("plain"), destination); err != nil {
		t.Fatal(err)
	}
	n, _, _, _, err := newUDPMessageReader(reader)(make([]byte, 1500), make([]byte, 128))
	if err != nil || n != len("plain") {
		t.Fatalf("read: n=%d err=%v", n, err)
	}
}

// A link-local IPv6 source needs its interface's name on every datagram.
// The names come from a table read again at most once per zoneCacheMaxAge,
// for a hit and a miss alike, not from a netlink dump per datagram.
func TestRawUDPZoneNamesAreCached(t *testing.T) {
	lists := 0
	cache := &zoneNameCache{list: func() ([]net.Interface, error) {
		lists++

		return []net.Interface{{Index: 1, Name: "lo"}, {Index: 7, Name: "eth0"}}, nil
	}}
	start := time.Now()
	for i := 0; i < 1000; i++ {
		if name, ok := cache.lookup(7, start); !ok || name != "eth0" {
			t.Fatalf("lookup(7) = %q, %v; want eth0", name, ok)
		}
		if _, ok := cache.lookup(99, start); ok {
			t.Fatal("lookup(99) found an interface that does not exist")
		}
	}
	if lists != 1 {
		t.Fatalf("listed the interfaces %d times for 2,000 lookups, want once", lists)
	}
	cache.lookup(99, start.Add(zoneCacheMaxAge))
	if lists != 2 {
		t.Fatalf("listed the interfaces %d times after the table aged out, want twice", lists)
	}
	if got := zoneName(^uint32(0)); got != "4294967295" {
		t.Fatalf("zoneName of a missing index = %q, want the index in decimal", got)
	}
}
