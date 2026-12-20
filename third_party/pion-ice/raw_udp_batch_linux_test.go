// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

//go:build linux && (amd64 || arm64)

package ice

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/pion/transport/v5/packetio"
)

// withRawUDPBatch turns batched receive on with the given size for one test.
func withRawUDPBatch(t *testing.T, size int) {
	t.Helper()
	saved := rawUDPBatchSize
	rawUDPBatchSize = size
	t.Cleanup(func() { rawUDPBatchSize = saved })
}

// A burst longer than the batch, from two senders, comes out of the batched
// reader in order, each datagram whole and with its own source address, and
// the reader then waits for more as before (here until its deadline).
func TestRawUDPBatchedReceiveKeepsEveryDatagram(t *testing.T) {
	withRawUDPBatch(t, 4)
	for _, test := range []struct{ name, network, address, host string }{
		{"ipv4", "udp4", "127.0.0.1:0", "127.0.0.1"},
		{"ipv6", "udp6", "[::1]:0", "::1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := listenRawUDPTest(t, test.network, test.address)
			senders := []*net.UDPConn{
				listenRawUDPTest(t, test.network, test.address),
				listenRawUDPTest(t, test.network, test.address),
			}
			destination := netip.AddrPortFrom(netip.MustParseAddr(test.host), rawUDPTestPort(reader))
			const count = 11
			for i := range count {
				payload := bytes.Repeat([]byte{byte(i)}, 100+i*37)
				if _, err := senders[i%2].WriteToUDPAddrPort(payload, destination); err != nil {
					t.Fatal(err)
				}
			}
			read := newUDPMessageReader(reader)
			buf := make([]byte, receiveMTU)
			oob := make([]byte, 128)
			for i := range count {
				n, _, flags, source, err := read(buf, oob)
				if err != nil {
					t.Fatalf("datagram %d: %v", i, err)
				}
				want := bytes.Repeat([]byte{byte(i)}, 100+i*37)
				if !bytes.Equal(buf[:n], want) {
					t.Fatalf("datagram %d: got %d bytes of %d, want %d of %d", i, n, buf[0], len(want), i)
				}
				if flags&(syscall.MSG_TRUNC|syscall.MSG_CTRUNC) != 0 {
					t.Fatalf("datagram %d: flags %#x", i, flags)
				}
				if source.Port() != rawUDPTestPort(senders[i%2]) {
					t.Fatalf("datagram %d: source %s, want port %d", i, source, rawUDPTestPort(senders[i%2]))
				}
			}
			if err := reader.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if _, _, _, _, err := read(buf, oob); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("read on an empty socket returned %v, want the deadline", err)
			}
		})
	}
}

// The ECN mark of each datagram of a batch reaches the caller.
func TestRawUDPBatchedReceiveKeepsECN(t *testing.T) {
	withRawUDPBatch(t, 8)
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	readPacket, err := newECNPacketReader(reader)
	if err != nil || readPacket == nil {
		t.Fatalf("no ECN reader: %v", err)
	}
	raw, err := sender.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	marks := []int{1, 2, 3, 0, 2}
	for _, mark := range marks {
		if err := raw.Control(func(fd uintptr) {
			err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, mark) //nolint:gosec
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := sender.WriteToUDPAddrPort([]byte(fmt.Sprint(mark)), destination); err != nil {
			t.Fatal(err)
		}
	}
	buf := make([]byte, receiveMTU)
	for i, mark := range marks {
		var attrs packetio.Attributes
		_, _, got, err := readPacket(buf, attrs)
		if err != nil {
			t.Fatalf("datagram %d: %v", i, err)
		}
		ecn, ok := got.Get(ecnAttributeKey).(ECN)
		if !ok || int(ecn) != mark {
			t.Fatalf("datagram %d: ECN %v (%v), want %d", i, ecn, ok, mark)
		}
	}
}

// A datagram longer than the caller's buffer is cut and flagged MSG_TRUNC,
// as recvmsg does.
func TestRawUDPBatchedReceiveTruncates(t *testing.T) {
	withRawUDPBatch(t, 4)
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	sender := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	destination := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), rawUDPTestPort(reader))
	if _, err := sender.WriteToUDPAddrPort(bytes.Repeat([]byte{7}, 64), destination); err != nil {
		t.Fatal(err)
	}
	read := newUDPMessageReader(reader)
	buf := make([]byte, 16)
	n, _, flags, _, err := read(buf, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 16 || flags&syscall.MSG_TRUNC == 0 {
		t.Fatalf("read %d bytes with flags %#x, want 16 with MSG_TRUNC", n, flags)
	}
}

// A closed socket gives net.ErrClosed once its queue is empty.
func TestRawUDPBatchedReceiveClosedSocket(t *testing.T) {
	withRawUDPBatch(t, 4)
	reader := listenRawUDPTest(t, "udp4", "127.0.0.1:0")
	read := newUDPMessageReader(reader)
	_ = reader.Close()
	if _, _, _, _, err := read(make([]byte, 1500), nil); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("read on a closed socket returned %v, want net.ErrClosed", err)
	}
}

// BenchmarkRawUDPReceiveBurst reads bursts of datagrams of a video frame's
// size, queued before the reader wakes, one recvmsg each or batched.
func BenchmarkRawUDPReceiveBurst(b *testing.B) {
	for _, burst := range []int{1, 4, 12} {
		for _, size := range []int{1, 16} {
			b.Run(fmt.Sprintf("burst=%d/batch=%d", burst, size), func(b *testing.B) {
				saved := rawUDPBatchSize
				rawUDPBatchSize = size
				defer func() { rawUDPBatchSize = saved }()
				reader, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if err != nil {
					b.Fatal(err)
				}
				defer reader.Close()
				_ = reader.SetReadBuffer(4 << 20)
				sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if err != nil {
					b.Fatal(err)
				}
				defer sender.Close()
				destination := reader.LocalAddr().(*net.UDPAddr).AddrPort() //nolint:forcetypeassert
				read := newUDPMessageReader(reader)
				payload := make([]byte, 1200)
				buf := make([]byte, receiveMTU)
				oob := make([]byte, 128)
				b.SetBytes(int64(burst * len(payload)))
				b.ResetTimer()
				for range b.N {
					b.StopTimer()
					for range burst {
						if _, err := sender.WriteToUDPAddrPort(payload, destination); err != nil {
							b.Fatal(err)
						}
					}
					b.StartTimer()
					for range burst {
						if _, _, _, _, err := read(buf, oob); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
		}
	}
}
