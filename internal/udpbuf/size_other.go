//go:build !linux

package udpbuf

import "net"

// Size is not read on this platform; SlowMeet is deployed on Linux and
// built elsewhere only for development.
func Size(*net.UDPConn) int { return 0 }
