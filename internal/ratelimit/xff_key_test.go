package ratelimit

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func forwardedKeyFrom(peer, forwarded string, trusted []string) string {
	request := httptest.NewRequest("POST", "/", nil)
	request.RemoteAddr = peer + ":443"
	if forwarded != "" {
		request.Header.Set("X-Forwarded-For", forwarded)
	}
	return ClientIPWithTrustedProxyCIDRs(request, trusted)
}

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
		{name: "trusted hops are skipped to the client", forwarded: "198.51.100.7, 10.0.0.8, 10.0.0.9", want: "198.51.100.7"},
		{name: "IPv6 client keys on its /64", forwarded: "garbage, 2001:db8:1:2:3::4, 10.0.0.9", want: "2001:db8:1:2::/64"},
		{name: "IPv6 client behind trusted hops keys on its /64", forwarded: "2001:db8:1:2:3::4, 10.0.0.9", want: "2001:db8:1:2::/64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := forwardedKeyFrom(proxy, tt.forwarded, trusted)
			if got == proxy {
				t.Fatalf("key = %q, the trusted proxy socket address", got)
			}
			if got != tt.want {
				t.Fatalf("key = %q, want %q", got, tt.want)
			}
		})
	}
}

// An unparseable entry behind trusted hops is the nearest untrusted hop, so it
// keys on its raw value, never on the trusted hops that sit to its right.
func TestUnparseableEntryBehindTrustedHopsKeysOnRawEntry(t *testing.T) {
	const proxy = "10.0.0.2"
	trusted := []string{"10.0.0.0/8"}
	got := forwardedKeyFrom(proxy, "198.51.100.7, garbage, 10.0.0.9", trusted)
	if got != malformedForwardedKey("garbage") {
		t.Fatalf("key = %q, want the malformed key for \"garbage\"", got)
	}
	if got == "10.0.0.9" || got == proxy {
		t.Fatalf("key = %q, a trusted address", got)
	}
}

// When even the proxy-appended entry does not parse, the key is a fixed value
// derived from that raw entry: stable for the same entry, distinct per entry,
// and never the proxy address.
func TestUnparseableRightmostForwardedEntryKeysOnRawEntry(t *testing.T) {
	trusted := []string{"10.0.0.0/8"}
	key := func(forwarded string) string {
		return forwardedKeyFrom("10.0.0.2", forwarded, trusted)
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

// Absent, empty, and whitespace-only headers from a trusted peer are all
// unusable and share one fixed key. None of them falls back to the proxy address.
func TestUnusableForwardedHeaderFromTrustedPeerIsFixedAndNeverProxyPeer(t *testing.T) {
	const proxy = "10.0.0.2"
	trusted := []string{"10.0.0.0/8"}
	absent := forwardedKeyFrom(proxy, "", trusted)
	for _, value := range []string{"", " ", "\t", " , "} {
		got := forwardedKeyFrom(proxy, value, trusted)
		if got == proxy {
			t.Fatalf("header %q keyed on the trusted proxy socket address", value)
		}
		if got != absent {
			t.Fatalf("header %q key = %q, want the same key as absent header %q", value, got, absent)
		}
	}
}

// A chain made only of trusted hops names no client, so it gets the fixed
// unidentified key rather than the last trusted address.
func TestAllTrustedChainKeysOnUnidentifiedKey(t *testing.T) {
	const proxy = "10.0.0.2"
	trusted := []string{"10.0.0.0/8"}
	for _, forwarded := range []string{"10.0.0.9", "10.0.0.8, 10.0.0.9", proxy} {
		if got := forwardedKeyFrom(proxy, forwarded, trusted); got != unidentifiedForwardedKey {
			t.Fatalf("forwarded %q key = %q, want %q", forwarded, got, unidentifiedForwardedKey)
		}
	}
}

// Trusted hops beyond maxForwardedHops are never read, so the walk stops at the
// bound and keys on the fixed unidentified key, not on the trusted address that
// sits at the bound.
func TestForwardedWalkStopsAtHopBound(t *testing.T) {
	const proxy = "10.0.0.2"
	trusted := []string{"10.0.0.0/8"}
	// Client at the far left, then more trusted hops than the bound allows.
	forwarded := "203.0.113.5" + strings.Repeat(", 10.0.0.9", maxForwardedHops)
	if got := forwardedKeyFrom(proxy, forwarded, trusted); got != unidentifiedForwardedKey {
		t.Fatalf("key = %q, want %q when the trusted run exceeds the hop bound", got, unidentifiedForwardedKey)
	}
	// Within the bound the client is still found.
	within := "203.0.113.5" + strings.Repeat(", 10.0.0.9", maxForwardedHops-1)
	if got := forwardedKeyFrom(proxy, within, trusted); got != "203.0.113.5" {
		t.Fatalf("key = %q, want 203.0.113.5 within the hop bound", got)
	}
}

// An unparseable entry far to the left, past the hop bound, is never read.
func TestForwardedEntryPastHopBoundIsIgnored(t *testing.T) {
	const proxy = "10.0.0.2"
	trusted := []string{"10.0.0.0/8"}
	forwarded := "garbage" + strings.Repeat(", 10.0.0.9", maxForwardedHops) + ", 198.51.100.7"
	if got := forwardedKeyFrom(proxy, forwarded, trusted); got != "198.51.100.7" {
		t.Fatalf("key = %q, want 198.51.100.7", got)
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

// An oversized header keeps its rightmost entries judged the same way as a
// normal one: the proxy-appended client is found, and the proxy address is not
// used.
func TestOversizedForwardedHeaderKeysOnRightmostEntry(t *testing.T) {
	request := httptest.NewRequest("POST", "/", nil)
	request.RemoteAddr = "10.0.0.2:443"
	request.Header.Set("X-Forwarded-For", strings.Repeat("x", 8193)+", 203.0.113.5")
	if got := ClientIPWithTrustedProxyCIDRs(request, []string{"10.0.0.0/8"}); got != "203.0.113.5" {
		t.Fatalf("key = %q, want 203.0.113.5", got)
	}
}

// A padded oversized header behind a two-proxy chain must still skip the
// trusted load-balancer hop. Judging only the rightmost entry would key on
// 10.0.0.9 here, letting any client force that shared key.
func TestPaddedTwoProxyChainSkipsTrustedHop(t *testing.T) {
	const proxy = "10.0.0.9"
	trusted := []string{"10.0.0.0/8"}
	padded := strings.Repeat("a", 9000) + ", 203.0.113.5, 10.0.0.9"
	if got := forwardedKeyFrom(proxy, padded, trusted); got != "203.0.113.5" {
		t.Fatalf("key = %q, want 203.0.113.5 for a padded two-proxy chain", got)
	}
	unpadded := "203.0.113.5, 10.0.0.9"
	if got := forwardedKeyFrom(proxy, unpadded, trusted); got != "203.0.113.5" {
		t.Fatalf("key = %q, want 203.0.113.5 for the unpadded chain", got)
	}
}
