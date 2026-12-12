//go:build !linux

package turnserver

import (
	"net"
	"time"
)

// setStreamUserTimeout does nothing on this platform; SlowMeet is deployed on
// Linux and built elsewhere only for development.
func setStreamUserTimeout(net.Conn, time.Duration) error { return nil }

// setStreamNotSentLowat does nothing on this platform, for the same reason.
func setStreamNotSentLowat(net.Conn, int) error { return nil }
