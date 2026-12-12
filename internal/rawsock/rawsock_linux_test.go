//go:build linux && (amd64 || arm64)

package rawsock

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"
)

func listenUDP(t *testing.T, network, address string) *net.UDPConn {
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

func udpPort(conn *net.UDPConn) uint16 {
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Port()
}

// Every pairing of raw and net.UDPConn senders and readers carries the same
// bytes and reports the same source address, on IPv4, IPv6 and dual-stack
// sockets.
func TestUDPMatchesNetUDPConn(t *testing.T) {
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
			sender := listenUDP(t, test.senderNetwork, test.senderAddress)
			reader := listenUDP(t, test.readerNetwork, test.readerAddress)
			destination := netip.AddrPortFrom(netip.MustParseAddr(test.readerHost), udpPort(reader))
			rawSender, rawReader := NewUDP(sender), NewUDP(reader)
			if rawSender == nil || rawReader == nil {
				t.Fatal("no raw path for a UDP socket")
			}
			sends := map[string]func([]byte, netip.AddrPort) (int, error){
				"raw": rawSender.WriteToAddrPort, "net": sender.WriteToUDPAddrPort,
			}
			reads := map[string]func([]byte) (int, netip.AddrPort, error){
				"raw": rawReader.ReadFromAddrPort, "net": reader.ReadFromUDPAddrPort,
			}
			var sources []netip.AddrPort
			for sendName, send := range sends {
				for readName, read := range reads {
					payload := []byte("datagram " + sendName + " to " + readName)
					if n, err := send(payload, destination); err != nil || n != len(payload) {
						t.Fatalf("%s send: n=%d err=%v", sendName, n, err)
					}
					buffer := make([]byte, 1500)
					n, source, err := read(buffer)
					if err != nil || !bytes.Equal(buffer[:n], payload) {
						t.Fatalf("%s read of a %s send: %q, %v; want %q", readName, sendName, buffer[:n], err, payload)
					}
					sources = append(sources, source)
				}
			}
			for _, source := range sources {
				if source != sources[0] || source.Port() != udpPort(sender) {
					t.Fatalf("raw and net.UDPConn reads disagree on the source address: %v", sources)
				}
			}
		})
	}
}

// A datagram longer than the buffer is cut to the buffer by both reads.
func TestUDPReadTruncatesLikeNetUDPConn(t *testing.T) {
	sender := listenUDP(t, "udp4", "127.0.0.1:0")
	reader := listenUDP(t, "udp4", "127.0.0.1:0")
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), udpPort(reader))
	var lengths []int
	for _, read := range []func([]byte) (int, netip.AddrPort, error){
		NewUDP(reader).ReadFromAddrPort, reader.ReadFromUDPAddrPort,
	} {
		if _, err := sender.WriteToUDPAddrPort(bytes.Repeat([]byte("x"), 100), destination); err != nil {
			t.Fatal(err)
		}
		n, _, err := read(make([]byte, 40))
		if err != nil {
			t.Fatal(err)
		}
		lengths = append(lengths, n)
	}
	if lengths[0] != 40 || lengths[1] != 40 {
		t.Fatalf("raw read %d bytes, net.UDPConn read %d, want 40 from both", lengths[0], lengths[1])
	}
}

// Closing the socket ends a waiting raw read, and later raw reads and sends,
// with net.ErrClosed; a deadline ends a read with a timeout.
func TestUDPClosedSocketAndDeadline(t *testing.T) {
	conn := listenUDP(t, "udp4", "127.0.0.1:0")
	raw := NewUDP(conn)
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), udpPort(conn))
	if err := conn.SetReadDeadline(time.Now().Add(30 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	_, _, err := raw.ReadFromAddrPort(make([]byte, 1500))
	var netErr net.Error
	if !errors.Is(err, os.ErrDeadlineExceeded) || !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("read past its deadline: %v, want a timeout", err)
	}
	if err = conn.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan error, 1)
	go func() {
		_, _, readErr := raw.ReadFromAddrPort(make([]byte, 1500))
		waiting <- readErr
	}()
	time.Sleep(50 * time.Millisecond)
	if err = conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-waiting:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("waiting read ended with %v, want net.ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close did not end the waiting read")
	}
	if _, _, err = raw.ReadFromAddrPort(make([]byte, 1500)); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("read after close: %v, want net.ErrClosed", err)
	}
	if _, err = raw.WriteToAddrPort([]byte("late"), destination); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("send after close: %v, want net.ErrClosed", err)
	}
}

// Destinations and sizes the socket refuses give net.UDPConn's errors.
func TestUDPSendErrorsMatchNetUDPConn(t *testing.T) {
	conn := listenUDP(t, "udp4", "127.0.0.1:0")
	raw := NewUDP(conn)
	for _, destination := range []netip.AddrPort{
		netip.MustParseAddrPort("[::1]:9"), netip.MustParseAddrPort("[::ffff:127.0.0.1]:9"), {},
	} {
		_, rawErr := raw.WriteToAddrPort([]byte("x"), destination)
		_, netErr := conn.WriteToUDPAddrPort([]byte("x"), destination)
		if (rawErr == nil) != (netErr == nil) || (rawErr != nil && rawErr.Error() != netErr.Error()) {
			t.Fatalf("to %v: raw %v, net.UDPConn %v", destination, rawErr, netErr)
		}
	}
	huge := make([]byte, 70000)
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), udpPort(conn))
	_, rawErr := raw.WriteToAddrPort(huge, destination)
	_, netErr := conn.WriteToUDPAddrPort(huge, destination)
	if !errors.Is(rawErr, syscall.EMSGSIZE) || rawErr.Error() != netErr.Error() {
		t.Fatalf("too large a datagram: raw %v, net.UDPConn %v, want the same EMSGSIZE error", rawErr, netErr)
	}
}

// Many goroutines send and two read on the same sockets; every datagram
// arrives whole (run with -race).
func TestUDPConcurrentUse(t *testing.T) {
	sender := listenUDP(t, "udp4", "127.0.0.1:0")
	reader := listenUDP(t, "udp4", "127.0.0.1:0")
	if err := reader.SetReadBuffer(4 << 20); err != nil {
		t.Fatal(err)
	}
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), udpPort(reader))
	rawSender, rawReader := NewUDP(sender), NewUDP(reader)
	const writers, perWriter = 8, 100
	var received sync.WaitGroup
	var mu sync.Mutex
	count, broken := 0, 0
	for range 2 {
		received.Add(1)
		go func() {
			defer received.Done()
			buffer := make([]byte, 1500)
			for {
				n, _, err := rawReader.ReadFromAddrPort(buffer)
				if err != nil {
					return
				}
				mu.Lock()
				// Each datagram is one byte value repeated, its length that value.
				if n == 0 || n != int(buffer[0]) || !bytes.Equal(buffer[:n], bytes.Repeat(buffer[:1], n)) {
					broken++
				}
				count++
				done := count == writers*perWriter
				mu.Unlock()
				if done {
					_ = reader.SetReadDeadline(time.Now())
				}
			}
		}()
	}
	var sent sync.WaitGroup
	for writer := 1; writer <= writers; writer++ {
		sent.Add(1)
		go func() {
			defer sent.Done()
			payload := bytes.Repeat([]byte{byte(writer * 10)}, writer*10)
			for range perWriter {
				if n, err := rawSender.WriteToAddrPort(payload, destination); err != nil || n != len(payload) {
					t.Errorf("send: n=%d err=%v", n, err)
					return
				}
			}
		}()
	}
	sent.Wait()
	_ = reader.SetReadDeadline(time.Now().Add(3 * time.Second))
	received.Wait()
	if count != writers*perWriter || broken != 0 {
		t.Fatalf("received %d datagrams, %d of them damaged; want %d whole ones", count, broken, writers*perWriter)
	}
}

// Neither direction allocates per datagram.
func TestUDPDoesNotAllocate(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector makes sync.Pool drop items, which then are allocated again")
	}
	sender := listenUDP(t, "udp4", "127.0.0.1:0")
	reader := listenUDP(t, "udp4", "127.0.0.1:0")
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), udpPort(reader))
	rawSender, rawReader := NewUDP(sender), NewUDP(reader)
	payload, buffer := []byte("no allocation"), make([]byte, 1500)
	allocations := testing.AllocsPerRun(200, func() {
		if _, err := rawSender.WriteToAddrPort(payload, destination); err != nil {
			t.Fatal(err)
		}
		if _, _, err := rawReader.ReadFromAddrPort(buffer); err != nil {
			t.Fatal(err)
		}
	})
	if allocations != 0 {
		t.Fatalf("%v allocations per datagram sent and received, want 0", allocations)
	}
}

func TestAddrPortOf(t *testing.T) {
	for _, test := range []struct {
		addr *net.UDPAddr
		want string
	}{
		{&net.UDPAddr{IP: net.IPv4(192, 0, 2, 7).To4(), Port: 5000}, "192.0.2.7:5000"},
		{&net.UDPAddr{IP: net.IPv4(192, 0, 2, 7), Port: 5000}, "192.0.2.7:5000"},
		{&net.UDPAddr{IP: net.ParseIP("2001:db8::1"), Port: 65535}, "[2001:db8::1]:65535"},
		{&net.UDPAddr{IP: net.ParseIP("fe80::1"), Port: 1, Zone: "eth0"}, ""},
		{&net.UDPAddr{IP: net.IPv4(192, 0, 2, 7), Port: 70000}, ""},
		{&net.UDPAddr{IP: net.IPv4(192, 0, 2, 7), Port: -1}, ""},
		{&net.UDPAddr{Port: 5000}, ""},
		{nil, ""},
	} {
		got, ok := AddrPortOf(test.addr)
		if ok != (test.want != "") || (ok && got.String() != test.want) {
			t.Errorf("AddrPortOf(%v) = %v, %v; want %q", test.addr, got, ok, test.want)
		}
	}
}

// tcpPair returns the two ends of a loopback TCP connection.
func tcpPair(t *testing.T) (client, server *net.TCPConn) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	dialed, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dialed.Close(); _ = accepted.Close() })
	return dialed.(*net.TCPConn), accepted.(*net.TCPConn)
}

// Bytes pass between raw and net ends in every pairing, and a closed peer
// reads as io.EOF, unwrapped as net returns it.
func TestStreamCarriesBytesAndEOF(t *testing.T) {
	client, server := tcpPair(t)
	rawClient, rawServer := Stream(client), Stream(server)
	if rawClient == net.Conn(client) || rawServer == net.Conn(server) {
		t.Fatal("no raw path for a TCP connection")
	}
	for _, pair := range []struct {
		name           string
		writer, reader net.Conn
	}{
		{"raw to net", rawClient, server}, {"net to raw", client, rawServer}, {"raw to raw", rawServer, rawClient},
	} {
		message := []byte("stream " + pair.name)
		if n, err := pair.writer.Write(message); err != nil || n != len(message) {
			t.Fatalf("%s write: n=%d err=%v", pair.name, n, err)
		}
		buffer := make([]byte, 100)
		if _, err := io.ReadFull(pair.reader, buffer[:len(message)]); err != nil || !bytes.Equal(buffer[:len(message)], message) {
			t.Fatalf("%s read: %q, %v", pair.name, buffer[:len(message)], err)
		}
	}
	if rawClient.RemoteAddr().String() != server.LocalAddr().String() {
		t.Fatal("the wrapped connection does not report the connection's addresses")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if n, err := rawServer.Read(make([]byte, 10)); n != 0 || err != io.EOF { //nolint:errorlint // net returns io.EOF itself.
		t.Fatalf("read after the peer closed: n=%d err=%v, want io.EOF", n, err)
	}
}

// A write larger than the socket takes at once is written in full, in
// order, while the peer reads slowly.
func TestStreamWritesAllOfALargeBuffer(t *testing.T) {
	client, server := tcpPair(t)
	raw := Stream(client)
	data := make([]byte, 8<<20)
	for i := range data {
		data[i] = byte(i*7 + i>>11)
	}
	sum := make(chan [sha256.Size]byte, 1)
	go func() {
		hash := sha256.New()
		buffer := make([]byte, 16<<10)
		total := 0
		for total < len(data) {
			n, err := server.Read(buffer)
			if err != nil {
				break
			}
			hash.Write(buffer[:n])
			total += n
			if total%(1<<20) < n {
				time.Sleep(2 * time.Millisecond)
			}
		}
		var result [sha256.Size]byte
		copy(result[:], hash.Sum(nil))
		sum <- result
	}()
	if n, err := raw.Write(data); err != nil || n != len(data) {
		t.Fatalf("write: n=%d err=%v, want all %d bytes", n, err, len(data))
	}
	select {
	case got := <-sum:
		if got != sha256.Sum256(data) {
			t.Fatal("the peer read different bytes than were written")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the peer did not receive the whole write")
	}
}

// Writes from several goroutines do not interleave: the TURN library writes
// one frame with one Write from whichever goroutine has it.
func TestStreamWritesDoNotInterleave(t *testing.T) {
	client, server := tcpPair(t)
	raw := Stream(client)
	const writers, blocks, blockSize = 6, 30, 96 << 10
	broken := make(chan int, 1)
	go func() {
		block := make([]byte, blockSize)
		bad := 0
		for range writers * blocks {
			if _, err := io.ReadFull(server, block); err != nil {
				bad++
				break
			}
			if !bytes.Equal(block, bytes.Repeat(block[:1], blockSize)) {
				bad++
			}
		}
		broken <- bad
	}()
	var group sync.WaitGroup
	for writer := range writers {
		group.Add(1)
		go func() {
			defer group.Done()
			block := bytes.Repeat([]byte{byte('a' + writer)}, blockSize)
			for range blocks {
				if n, err := raw.Write(block); err != nil || n != blockSize {
					t.Errorf("write: n=%d err=%v", n, err)
					return
				}
			}
		}()
	}
	group.Wait()
	select {
	case bad := <-broken:
		if bad != 0 {
			t.Fatalf("%d blocks arrived mixed with another writer's bytes", bad)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the peer did not receive every block")
	}
}

// Deadlines end a raw read and a raw write that cannot make progress, with
// the timeout net reports, and the write reports what it had written.
func TestStreamDeadlines(t *testing.T) {
	client, _ := tcpPair(t)
	raw := Stream(client)
	if err := raw.SetReadDeadline(time.Now().Add(30 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	_, err := raw.Read(make([]byte, 10))
	var netErr net.Error
	if !errors.Is(err, os.ErrDeadlineExceeded) || !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("read past its deadline: %v, want a timeout", err)
	}
	// The peer never reads: the write fills both socket buffers and waits.
	if err = raw.SetWriteDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 64<<20)
	n, err := raw.Write(data)
	if !errors.Is(err, os.ErrDeadlineExceeded) || n <= 0 || n >= len(data) {
		t.Fatalf("write to a peer that does not read: n=%d err=%v, want a timeout after part of the data", n, err)
	}
}

// Closing the connection ends a waiting raw read and fails later calls with
// net.ErrClosed; a peer that reset the connection fails a write with the
// error net gives.
func TestStreamClosedAndReset(t *testing.T) {
	client, server := tcpPair(t)
	raw := Stream(client)
	waiting := make(chan error, 1)
	go func() {
		_, err := raw.Read(make([]byte, 10))
		waiting <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if err := raw.Close(); err != nil {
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
	if _, err := raw.Write([]byte("late")); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("write after close: %v, want net.ErrClosed", err)
	}
	_ = server.Close()

	client, server = tcpPair(t)
	raw = Stream(client)
	if err := server.SetLinger(0); err != nil {
		t.Fatal(err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	for range 50 {
		if _, err = raw.Write([]byte("to a reset peer")); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var opErr *net.OpError
	if !errors.As(err, &opErr) || opErr.Op != "write" ||
		(!errors.Is(err, syscall.ECONNRESET) && !errors.Is(err, syscall.EPIPE)) {
		t.Fatalf("write to a peer that reset the connection: %v, want a write error with ECONNRESET or EPIPE", err)
	}
}

// Reads and writes of a stream allocate nothing.
func TestStreamDoesNotAllocate(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector makes sync.Pool drop items, which then are allocated again")
	}
	client, server := tcpPair(t)
	rawClient, rawServer := Stream(client), Stream(server)
	message, buffer := []byte("no allocation"), make([]byte, 64)
	allocations := testing.AllocsPerRun(200, func() {
		if _, err := rawClient.Write(message); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(rawServer, buffer[:len(message)]); err != nil {
			t.Fatal(err)
		}
	})
	if allocations != 0 {
		t.Fatalf("%v allocations per write and read, want 0", allocations)
	}
}

// With raw calls switched off, and for anything but a TCP connection, the
// sockets are used through net.
func TestSwitchedOff(t *testing.T) {
	client, server := tcpPair(t)
	piped, _ := net.Pipe()
	defer piped.Close()
	if Stream(piped) != piped {
		t.Fatal("a connection that is not TCP was wrapped")
	}
	was := enabled
	enabled = false
	t.Cleanup(func() { enabled = was })
	if Enabled() || Stream(client) != net.Conn(client) || Stream(server) != net.Conn(server) {
		t.Fatal("a TCP connection was wrapped although raw calls are off")
	}
	if NewUDP(listenUDP(t, "udp4", "127.0.0.1:0")) != nil {
		t.Fatal("a UDP socket got a raw path although raw calls are off")
	}
}
