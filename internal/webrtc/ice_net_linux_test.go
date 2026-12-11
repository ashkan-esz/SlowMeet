//go:build linux

package webrtc

import (
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/udpbuf"
)

// raisedReadBuffer returns the receive buffer size the kernel reports for a
// fresh UDP socket, and for one that asked for udpbuf.ReadBuffer.
func raisedReadBuffer(t *testing.T) (untuned, raised int) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	untuned = udpbuf.Size(conn)
	return untuned, udpbuf.Raise(conn)
}

// udpSocketReadBuffer finds this process's UDP socket bound to port and
// returns the receive buffer size the kernel reports for it, or -1 if there
// is none.
func udpSocketReadBuffer(t *testing.T, port int) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("cannot list this process's sockets: %v", err)
	}
	for _, entry := range entries {
		fd, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		// A descriptor other tests close and reuse meanwhile only fails to
		// match.
		if kind, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE); err != nil || kind != syscall.SOCK_DGRAM {
			continue
		}
		address, err := syscall.Getsockname(fd)
		if err != nil {
			continue
		}
		bound, ok := address.(*syscall.SockaddrInet4)
		if !ok || bound.Port != port || bound.Addr != [4]byte{127, 0, 0, 1} {
			continue
		}
		size, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_RCVBUF)
		if err != nil {
			t.Fatalf("read the receive buffer of the socket on port %d: %v", port, err)
		}
		return size
	}
	return -1
}

// The socket a peer gathers its host candidate on carries the participant's
// whole uplink, so it must get the larger receive buffer, as far as the
// host's net.core.rmem_max allows.
func TestPeerHostCandidateSocketAsksForALargerReadBuffer(t *testing.T) {
	t.Parallel()
	untuned, raised := raisedReadBuffer(t)
	if raised <= untuned {
		t.Skipf("this host does not let a socket raise its receive buffer above %d bytes", untuned)
	}
	// A loopback public address gathers on loopback only.
	sfu, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, true, "127.0.0.1")
	if err != nil {
		t.Fatalf("create SFU peer: %v", err)
	}
	defer sfu.Close()
	browser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	defer browser.Close()
	if _, err := browser.AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := sfu.SetRemoteOffer(offer.SDP); err != nil {
		t.Fatalf("set remote offer: %v", err)
	}
	gathered := pion.GatheringCompletePromise(sfu.Connection())
	if _, err := sfu.CreateAnswer(); err != nil {
		t.Fatalf("create answer: %v", err)
	}
	select {
	case <-gathered:
	case <-time.After(10 * time.Second):
		t.Fatal("ICE gathering did not complete")
	}

	checked := 0
	for _, line := range strings.Split(sfu.Connection().LocalDescription().SDP, "\r\n") {
		// a=candidate:<foundation> 1 udp <priority> <address> <port> typ host
		fields := strings.Fields(line)
		if len(fields) < 8 || !strings.HasPrefix(fields[0], "a=candidate:") ||
			!strings.EqualFold(fields[2], "udp") || fields[4] != "127.0.0.1" || fields[7] != "host" {
			continue
		}
		port, err := strconv.Atoi(fields[5])
		if err != nil {
			t.Fatalf("candidate %q has no port", line)
		}
		size := udpSocketReadBuffer(t, port)
		if size < 0 {
			t.Fatalf("no socket of this process is bound to the host candidate's port %d", port)
		}
		if size < raised {
			t.Fatalf("host candidate socket on port %d has a %d-byte receive buffer, want %d (default %d)",
				port, size, raised, untuned)
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("the answer has no loopback UDP host candidate:\n%s", sfu.Connection().LocalDescription().SDP)
	}
}
