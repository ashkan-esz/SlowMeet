package ratelimit

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// A malformed X-Forwarded-For entry must never move the key to the trusted
// proxy's own socket address: any client can force that shared key.
func TestMalformedForwardedEntryNeverKeysOnProxyPeer(t *testing.T) {
	const proxy = "10.0.0.2"
	trusted := []string{"10.0.0.0/8"}
	tests := []struct {
		name      string
		forwarded string
		want      string
	}{
		{name: "bad left entry is skipped for the proxy-appended client", forwarded: "x, 203.0.113.5", want: "203.0.113.5"},
		{name: "well-formed chain keeps the client", forwarded: "198.51.100.7, 10.0.0.9", want: "198.51.100.7"},
		{name: "bad entry behind trusted hops keys on the nearest parsed hop", forwarded: "198.51.100.7, garbage, 10.0.0.9", want: "10.0.0.9"},
		{name: "bad entry behind trusted hops with IPv6 client keys on its /64", forwarded: "garbage, 2001:db8:1:2:3::4, 10.0.0.9", want: "2001:db8:1:2::/64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/", nil)
			request.RemoteAddr = proxy + ":443"
			request.Header.Set("X-Forwarded-For", tt.forwarded)
			got := ClientIPWithTrustedProxyCIDRs(request, trusted)
			if got == proxy {
				t.Fatalf("key = %q, the trusted proxy socket address", got)
			}
			if got != tt.want {
				t.Fatalf("key = %q, want %q", got, tt.want)
			}
		})
	}
}

// When even the proxy-appended entry does not parse, the key is a fixed value
// derived from that raw entry: stable for the same entry, distinct per entry,
// and never the proxy address.
func TestUnparseableRightmostForwardedEntryKeysOnRawEntry(t *testing.T) {
	trusted := []string{"10.0.0.0/8"}
	key := func(forwarded string) string {
		request := httptest.NewRequest("POST", "/", nil)
		request.RemoteAddr = "10.0.0.2:443"
		request.Header.Set("X-Forwarded-For", forwarded)
		return ClientIPWithTrustedProxyCIDRs(request, trusted)
	}

	first := key("203.0.113.5, not-an-ip")
	if first == "10.0.0.2" {
		t.Fatal("unparseable rightmost entry fell back to the proxy socket address")
	}
	if !strings.HasPrefix(first, "malformed-xff:") {
		t.Fatalf("key = %q, want a malformed-xff key", first)
	}
	if again := key("198.51.100.9, not-an-ip"); again != first {
		t.Fatalf("same raw rightmost entry gave different keys: %q and %q", first, again)
	}
	if other := key("203.0.113.5, other-junk"); other == first {
		t.Fatalf("different raw rightmost entries share key %q", first)
	}
}

// An untrusted socket peer keeps keying on its own address, even with a
// malformed header.
func TestUntrustedPeerWithMalformedForwardedKeysOnSocket(t *testing.T) {
	request := httptest.NewRequest("POST", "/", nil)
	request.RemoteAddr = "203.0.113.9:443"
	request.Header.Set("X-Forwarded-For", "x, 198.51.100.7")
	if got := ClientIPWithTrustedProxyCIDRs(request, []string{"10.0.0.0/8"}); got != "203.0.113.9" {
		t.Fatalf("key = %q, want the untrusted socket address 203.0.113.9", got)
	}
}

// An oversized header is not split; only the proxy-appended rightmost entry
// decides the key, and the proxy address is still never used.
func TestOversizedForwardedHeaderKeysOnRightmostEntry(t *testing.T) {
	request := httptest.NewRequest("POST", "/", nil)
	request.RemoteAddr = "10.0.0.2:443"
	request.Header.Set("X-Forwarded-For", strings.Repeat("x", 8193)+", 203.0.113.5")
	if got := ClientIPWithTrustedProxyCIDRs(request, []string{"10.0.0.0/8"}); got != "203.0.113.5" {
		t.Fatalf("key = %q, want 203.0.113.5", got)
	}
}
