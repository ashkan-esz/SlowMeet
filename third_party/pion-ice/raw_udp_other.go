// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

//go:build !(linux && (amd64 || arm64))

package ice

import (
	"net"
	"net/netip"
)

// newUDPSender returns nil: on this platform a candidate's socket is written
// through net.UDPConn (see raw_udp_linux.go).
func newUDPSender(*net.UDPConn) func([]byte, netip.AddrPort) (int, error) {
	return nil
}

// newUDPMessageReader reads through net.UDPConn on this platform.
func newUDPMessageReader(conn *net.UDPConn) func(payload, control []byte) (int, int, int, netip.AddrPort, error) {
	return conn.ReadMsgUDPAddrPort
}
