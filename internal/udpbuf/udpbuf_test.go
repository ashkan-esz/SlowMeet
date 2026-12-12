package udpbuf

import (
	"net"
	"runtime"
	"testing"
)

func TestRaiseNeverShrinksTheReadBuffer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the receive buffer size is read back on Linux only")
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	untuned := Size(conn)
	if untuned <= 0 {
		t.Fatalf("Size() = %d for a fresh socket", untuned)
	}
	// How much the kernel grants depends on net.core.rmem_max, so the one
	// thing that holds on every host is that asking did no harm.
	if raised := Raise(conn); raised < untuned {
		t.Fatalf("Raise() = %d, smaller than the default %d", raised, untuned)
	}
}
