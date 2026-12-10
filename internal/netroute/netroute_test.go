package netroute

import (
	"net"
	"testing"
)

func TestSourceIPv4(t *testing.T) {
	t.Parallel()
	// Every Linux host routes loopback through lo, from 127.0.0.1.
	if got := SourceIPv4(net.ParseIP("127.0.0.1")); !got.Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("SourceIPv4(127.0.0.1) = %v, want 127.0.0.1", got)
	}
	// The default route is not there on every test host; when it is, the
	// address must be a usable IPv4 source and the same for a nil target and
	// an IPv6 one, which both mean "the default route".
	defaultRoute := SourceIPv4(nil)
	if defaultRoute == nil {
		t.Skip("this host has no IPv4 default route")
	}
	if defaultRoute.To4() == nil || defaultRoute.IsUnspecified() {
		t.Fatalf("SourceIPv4(nil) = %v, want a specific IPv4 address", defaultRoute)
	}
	if got := SourceIPv4(net.ParseIP("2001:db8::1")); !got.Equal(defaultRoute) {
		t.Fatalf("SourceIPv4(2001:db8::1) = %v, want the default route's %v", got, defaultRoute)
	}
}
