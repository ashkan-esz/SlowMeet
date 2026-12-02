package turnserver

import (
	"bytes"
	"fmt"
	"net"
	"testing"
	"time"
)

// TestRelayPacketConnReadFromMatchesUDPConn checks that relayPacketConn.ReadFrom
// returns the same count, payload and source as a plain (*net.UDPConn).ReadFrom,
// with and without address translation.
func TestRelayPacketConnReadFromMatchesUDPConn(t *testing.T) {
	loopbackIP := net.IPv4(127, 0, 0, 1).To4()
	publicIP := net.ParseIP("203.0.113.7").To4()
	for _, translate := range []bool{false, true} {
		t.Run(fmt.Sprintf("translate=%v", translate), func(t *testing.T) {
			receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopbackIP})
			if err != nil {
				t.Fatalf("listen receiver: %v", err)
			}
			defer receiver.Close()
			sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopbackIP})
			if err != nil {
				t.Fatalf("listen sender: %v", err)
			}
			defer sender.Close()
			relay := &relayPacketConn{
				PacketConn: receiver,
				addresses: relayAddresses{
					relayIP:   loopbackIP,
					publicIP:  publicIP,
					translate: translate,
				},
				openPorts: newRelayPortSet(1024, 65535),
			}
			target := receiver.LocalAddr().(*net.UDPAddr)
			payload := []byte("relay-readfrom-payload")
			buffer := make([]byte, 128)

			// The plain read is the reference for the same datagram from the
			// same sender.
			if _, err := sender.WriteToUDP(payload, target); err != nil {
				t.Fatalf("send reference datagram: %v", err)
			}
			wantN, wantSource, err := receiver.ReadFrom(buffer)
			if err != nil {
				t.Fatalf("plain ReadFrom: %v", err)
			}
			wantPayload := append([]byte(nil), buffer[:wantN]...)
			want, ok := wantSource.(*net.UDPAddr)
			if !ok {
				t.Fatalf("plain source is %T, want *net.UDPAddr", wantSource)
			}
			wantIP := want.IP
			if translate && wantIP.Equal(loopbackIP) {
				wantIP = publicIP
			}

			if _, err := sender.WriteToUDP(payload, target); err != nil {
				t.Fatalf("send datagram: %v", err)
			}
			gotN, gotSource, err := relay.ReadFrom(buffer)
			if err != nil {
				t.Fatalf("relay ReadFrom: %v", err)
			}
			if gotN != wantN {
				t.Fatalf("n = %d, want %d", gotN, wantN)
			}
			if !bytes.Equal(buffer[:gotN], wantPayload) {
				t.Fatalf("payload = %q, want %q", buffer[:gotN], wantPayload)
			}
			got, ok := gotSource.(*net.UDPAddr)
			if !ok {
				t.Fatalf("relay source is %T, want *net.UDPAddr", gotSource)
			}
			if !bytes.Equal(got.IP, wantIP) {
				t.Fatalf("IP = %v, want %v", got.IP, wantIP)
			}
			if len(got.IP) != len(wantIP) {
				t.Fatalf("len(IP) = %d, want %d", len(got.IP), len(wantIP))
			}
			if got.Port != want.Port {
				t.Fatalf("Port = %d, want %d", got.Port, want.Port)
			}
			if got.Zone != want.Zone {
				t.Fatalf("Zone = %q, want %q", got.Zone, want.Zone)
			}
		})
	}
}

// TestRelayPacketConnReadFromErrorMatchesUDPConn checks that a failed read
// returns what a plain (*net.UDPConn).ReadFrom returns: zero bytes, a nil
// address, and the same error.
func TestRelayPacketConnReadFromErrorMatchesUDPConn(t *testing.T) {
	loopbackIP := net.IPv4(127, 0, 0, 1).To4()
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopbackIP})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer receiver.Close()
	relay := &relayPacketConn{
		PacketConn: receiver,
		addresses:  relayAddresses{relayIP: loopbackIP, publicIP: net.ParseIP("203.0.113.7").To4(), translate: true},
		openPorts:  newRelayPortSet(1024, 65535),
	}
	buffer := make([]byte, 64)

	if err := receiver.SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	wantN, wantSource, wantErr := receiver.ReadFrom(buffer)
	gotN, gotSource, gotErr := relay.ReadFrom(buffer)

	if wantErr == nil {
		t.Fatal("plain ReadFrom succeeded past the deadline")
	}
	if gotN != wantN {
		t.Fatalf("n = %d, want %d", gotN, wantN)
	}
	if (gotSource == nil) != (wantSource == nil) {
		t.Fatalf("source nil = %v, want %v", gotSource == nil, wantSource == nil)
	}
	if fmt.Sprintf("%T", gotErr) != fmt.Sprintf("%T", wantErr) {
		t.Fatalf("error type %T, want %T", gotErr, wantErr)
	}
	if gotErr.Error() != wantErr.Error() {
		t.Fatalf("error = %q, want %q", gotErr, wantErr)
	}
	gotNet, ok := gotErr.(net.Error)
	wantNet, _ := wantErr.(net.Error)
	if !ok || gotNet.Timeout() != wantNet.Timeout() || gotNet.Temporary() != wantNet.Temporary() { //nolint:staticcheck
		t.Fatalf("net.Error timeout/temporary mismatch: %v", gotErr)
	}
}

// TestRelayPacketConnReadFromCachedSourceSequence reads A,A,A,B,A from two
// peers and compares each result with a plain (*net.UDPConn).ReadFrom of the
// same datagram. Between two reads from A it marks A's port as an open relay
// socket and then unmarks it, and it checks that the IP follows the mark. It
// also checks that addresses returned earlier keep their values.
func TestRelayPacketConnReadFromCachedSourceSequence(t *testing.T) {
	loopbackIP := net.IPv4(127, 0, 0, 1).To4()
	publicIP := net.ParseIP("203.0.113.7").To4()
	listen := func() *net.UDPConn {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopbackIP})
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	relayRecv := listen()
	plainRecv := listen()
	senderA := listen()
	senderB := listen()
	openPorts := newRelayPortSet(1024, 65535)
	relay := &relayPacketConn{
		PacketConn: relayRecv,
		addresses: relayAddresses{
			relayIP:   loopbackIP,
			publicIP:  publicIP,
			translate: true,
		},
		openPorts: openPorts,
	}
	payload := []byte("cached-source")
	buffer := make([]byte, 128)
	relayTarget := relayRecv.LocalAddr().(*net.UDPAddr)
	plainTarget := plainRecv.LocalAddr().(*net.UDPAddr)

	type snapshot struct {
		addr *net.UDPAddr
		text string
	}
	var snapshots []snapshot
	read := func(sender *net.UDPConn) *net.UDPAddr {
		t.Helper()
		if _, err := sender.WriteToUDP(payload, plainTarget); err != nil {
			t.Fatalf("send reference datagram: %v", err)
		}
		wantN, wantSource, err := plainRecv.ReadFrom(buffer)
		if err != nil {
			t.Fatalf("plain ReadFrom: %v", err)
		}
		wantPayload := append([]byte(nil), buffer[:wantN]...)
		want, ok := wantSource.(*net.UDPAddr)
		if !ok {
			t.Fatalf("plain source is %T, want *net.UDPAddr", wantSource)
		}
		wantIP := want.IP
		if wantIP.Equal(loopbackIP) && !openPorts.has(want.Port) {
			wantIP = publicIP
		}

		if _, err := sender.WriteToUDP(payload, relayTarget); err != nil {
			t.Fatalf("send datagram: %v", err)
		}
		gotN, gotSource, err := relay.ReadFrom(buffer)
		if err != nil {
			t.Fatalf("relay ReadFrom: %v", err)
		}
		if gotN != wantN {
			t.Fatalf("n = %d, want %d", gotN, wantN)
		}
		if !bytes.Equal(buffer[:gotN], wantPayload) {
			t.Fatalf("payload = %q, want %q", buffer[:gotN], wantPayload)
		}
		got, ok := gotSource.(*net.UDPAddr)
		if !ok {
			t.Fatalf("relay source is %T, want *net.UDPAddr", gotSource)
		}
		if !bytes.Equal(got.IP, wantIP) {
			t.Fatalf("IP = %v, want %v", got.IP, wantIP)
		}
		if len(got.IP) != len(wantIP) {
			t.Fatalf("len(IP) = %d, want %d", len(got.IP), len(wantIP))
		}
		if got.Port != want.Port {
			t.Fatalf("Port = %d, want %d", got.Port, want.Port)
		}
		if got.Zone != want.Zone {
			t.Fatalf("Zone = %q, want %q", got.Zone, want.Zone)
		}
		snapshots = append(snapshots, snapshot{addr: got, text: fmt.Sprint(got.IP, got.Port, got.Zone)})
		return got
	}

	read(senderA)
	read(senderA)
	read(senderA)
	read(senderB)
	read(senderA)

	portA := senderA.LocalAddr().(*net.UDPAddr).Port
	openPorts.mark(portA, true)
	if got := read(senderA); !got.IP.Equal(loopbackIP) {
		t.Fatalf("marked relay port: IP = %v, want relay IP %v", got.IP, loopbackIP)
	}
	openPorts.mark(portA, false)
	if got := read(senderA); !got.IP.Equal(publicIP) {
		t.Fatalf("unmarked relay port: IP = %v, want public IP %v", got.IP, publicIP)
	}

	for i, s := range snapshots {
		if text := fmt.Sprint(s.addr.IP, s.addr.Port, s.addr.Zone); text != s.text {
			t.Fatalf("address returned by read %d changed later: %s, want %s", i, text, s.text)
		}
	}
}

// BenchmarkRelayPacketConnReadFromSteadyPeer measures ReadFrom for datagrams
// from one peer, which is the usual case for a relay socket. The send is
// outside the timed and counted region.
func BenchmarkRelayPacketConnReadFromSteadyPeer(b *testing.B) {
	loopbackIP := net.IPv4(127, 0, 0, 1).To4()
	publicIP := net.ParseIP("203.0.113.7").To4()
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopbackIP})
	if err != nil {
		b.Fatalf("listen receiver: %v", err)
	}
	defer receiver.Close()
	sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopbackIP})
	if err != nil {
		b.Fatalf("listen sender: %v", err)
	}
	defer sender.Close()
	relay := &relayPacketConn{
		PacketConn: receiver,
		addresses: relayAddresses{
			relayIP:   loopbackIP,
			publicIP:  publicIP,
			translate: true,
		},
		openPorts: newRelayPortSet(1024, 65535),
	}
	target := receiver.LocalAddr().(*net.UDPAddr)
	payload := []byte("steady")
	buffer := make([]byte, 128)

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if _, err := sender.WriteToUDP(payload, target); err != nil {
			b.Fatalf("send: %v", err)
		}
		b.StartTimer()
		if _, _, err := relay.ReadFrom(buffer); err != nil {
			b.Fatalf("relay ReadFrom: %v", err)
		}
	}
}
