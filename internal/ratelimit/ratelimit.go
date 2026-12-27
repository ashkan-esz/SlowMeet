// Package ratelimit provides a compact in-process token bucket used to slow
// down online password guessing on the meeting, roster-preview, and admin
// surfaces. Callers reserve a token before checking credentials and refund it
// after successful authentication, so failed guesses consume the budget.
package ratelimit

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxBuckets bounds memory under address-spoofing floods. When the map is full
// the least recently used bucket is evicted to admit a new key, so a flood
// cannot lock out legitimate clients by filling the map.
const maxBuckets = 4096

type bucket struct {
	key    string
	tokens float64
	last   time.Time
	// elem places the bucket in Limiter.recent, most recently used first.
	elem *list.Element
}

type Limiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	recent    list.List // *bucket values, most recently used at the front
	rate      float64   // tokens per second
	burst     float64
	now       func() time.Time
	lastSweep time.Time
}

// New creates a limiter that allows burst failures per key and refills
// continuously at failuresPerMinute.
func New(failuresPerMinute, burst int) *Limiter {
	return NewWithClock(failuresPerMinute, burst, time.Now)
}

// NewWithClock creates a limiter using now for token refill and idle sweeps.
// It is intended for deterministic tests and should normally receive time.Now.
func NewWithClock(failuresPerMinute, burst int, now func() time.Time) *Limiter {
	if failuresPerMinute <= 0 {
		failuresPerMinute = 1
	}
	if burst <= 0 {
		burst = 1
	}
	if now == nil {
		now = time.Now
	}
	current := now()
	return &Limiter{
		buckets:   make(map[string]*bucket),
		rate:      float64(failuresPerMinute) / 60,
		burst:     float64(burst),
		now:       now,
		lastSweep: current,
	}
}

// AllowAttempt reserves one token before credential verification. A denied
// reservation must not be followed by a password check.
func (l *Limiter) AllowAttempt(key string) bool {
	if key == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// Sample the clock under the lock so bucket timestamps never move backwards.
	now := l.now()
	l.sweepLocked(now)
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= maxBuckets {
			l.evictLeastRecentLocked()
		}
		b = &bucket{key: key, tokens: l.burst, last: now}
		b.elem = l.recent.PushFront(b)
		l.buckets[key] = b
	} else {
		l.recent.MoveToFront(b.elem)
	}
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = min(b.tokens+elapsed*l.rate, l.burst)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// RefundAttempt returns a reserved token after successful authentication.
func (l *Limiter) RefundAttempt(key string) {
	if key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		return
	}
	l.recent.MoveToFront(b.elem)
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = min(b.tokens+elapsed*l.rate, l.burst)
	}
	b.last = now
	b.tokens = min(b.tokens+1, l.burst)
}

// ReportFailure retains the original failure-only accounting API for callers
// that cannot reserve before checking. New authentication paths should use
// AllowAttempt and RefundAttempt so verification itself is rate limited.
func (l *Limiter) ReportFailure(key string) bool {
	return l.AllowAttempt(key)
}

// sweepLocked drops buckets that have had enough idle time to refill fully,
// keeping the map bounded without a background goroutine.
func (l *Limiter) sweepLocked(now time.Time) {
	if now.Sub(l.lastSweep) < time.Minute {
		return
	}
	l.lastSweep = now
	idleLimit := 2 * time.Duration(l.burst/l.rate*float64(time.Second))
	for key, b := range l.buckets {
		if now.Sub(b.last) > idleLimit {
			delete(l.buckets, key)
			l.recent.Remove(b.elem)
		}
	}
}

// evictLeastRecentLocked drops the bucket whose last use is oldest. Every
// access moves its bucket to the front of recent, so the back is the least
// recently used key. This is O(1) instead of a scan of the whole map.
func (l *Limiter) evictLeastRecentLocked() {
	oldest := l.recent.Back()
	if oldest == nil {
		return
	}
	b := l.recent.Remove(oldest).(*bucket)
	delete(l.buckets, b.key)
}

// ClientIP returns the socket peer address without trusting proxy headers.
func ClientIP(r *http.Request) string {
	return ClientIPWithTrustedProxyCIDRs(r, nil)
}

// maxForwardedHops bounds how many X-Forwarded-For entries are examined from
// the right, so work stays bounded however long the header is. A chain that is
// still on trusted hops when the bound runs out is unidentified.
const maxForwardedHops = 32

// unidentifiedForwardedKey keys a trusted peer's request whose forwarded chain
// holds only trusted hops, so no client address was recorded. It is a fixed
// value rather than a proxy address, and it cannot collide with a
// malformedForwardedKey digest because it is not 64 hex digits.
const unidentifiedForwardedKey = "malformed-xff:no-client"

// ClientIPWithTrustedProxyCIDRs resolves an X-Forwarded-For chain only when
// the immediate socket peer matches one of trustedProxyCIDRs. It walks the chain
// from the right, the hop the trusted peer appended, skipping trusted hops, and
// stops at the first untrusted address, which is the client. Invalid proxy CIDRs
// are ignored safely. The result is the rate-limit key: IPv4 addresses as-is,
// IPv6 addresses as their /64 prefix.
//
// A trusted peer's request never keys on the peer's own socket address, which
// any client could force into a shared key. Unusable chains use fixed keys
// instead: an entry that does not parse, including an absent, empty, or
// whitespace-only header, keys on a digest of that raw entry; a chain with only
// trusted hops, or with more than maxForwardedHops trusted hops, keys on
// unidentifiedForwardedKey. Untrusted peers always key on their socket address.
func ClientIPWithTrustedProxyCIDRs(r *http.Request, trustedProxyCIDRs []string) string {
	peer := socketPeerIP(r.RemoteAddr)
	if peer == nil {
		return socketPeerKey(r.RemoteAddr)
	}
	trusted := parseTrustedProxyCIDRs(trustedProxyCIDRs)
	if !isTrusted(peer, trusted) {
		return limitKey(peer)
	}

	remaining := strings.TrimSpace(strings.Join(r.Header.Values("X-Forwarded-For"), ","))
	for hops := 1; ; hops++ {
		i := strings.LastIndexByte(remaining, ',')
		raw := strings.TrimSpace(remaining[i+1:])
		ip := net.ParseIP(raw)
		if ip == nil {
			return malformedForwardedKey(raw)
		}
		if !isTrusted(ip, trusted) {
			return limitKey(ip)
		}
		if i < 0 || hops == maxForwardedHops {
			return unidentifiedForwardedKey
		}
		remaining = remaining[:i]
	}
}

// malformedForwardedKey keys an unusable forwarded entry on its raw value. The
// prefix keeps it apart from every address key, and hashing bounds the key size.
func malformedForwardedKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return "malformed-xff:" + hex.EncodeToString(sum[:])
}

// UntrustedForwarder reports whether r looks like it came through a reverse
// proxy that trustedProxyCIDRs does not name: it carries X-Forwarded-For and
// its socket peer is a loopback or private address that is not trusted. Every
// client behind such a proxy shares the proxy's address as its rate-limit
// key, so a few wrong passwords from anyone lock everyone out.
func UntrustedForwarder(r *http.Request, trustedProxyCIDRs []string) bool {
	if len(r.Header.Values("X-Forwarded-For")) == 0 {
		return false
	}
	peer := socketPeerIP(r.RemoteAddr)
	if peer == nil || !(peer.IsLoopback() || peer.IsPrivate()) {
		return false
	}
	return !isTrusted(peer, parseTrustedProxyCIDRs(trustedProxyCIDRs))
}

// limitKey maps a client address to the key its rate-limit budget is charged
// to. One IPv6 host usually owns a whole /64, so per-address keys would let it
// multiply its budget by rotating within that prefix. IPv4-mapped IPv6
// addresses are IPv4 and keep the IPv4 form.
func limitKey(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	prefix := ip.Mask(net.CIDRMask(64, 8*net.IPv6len))
	return prefix.String() + "/64"
}

// socketPeerIP extracts the peer address from a RemoteAddr such as
// "203.0.113.7:443" or "[fe80::1%eth0]:5555". The zone is dropped: a link-local
// peer keys on its address, not on a per-connection string.
func socketPeerIP(remoteAddr string) net.IP {
	host := strings.TrimSpace(remoteAddr)
	if addrPort, err := netip.ParseAddrPort(host); err == nil {
		return net.IP(addrPort.Addr().WithZone("").AsSlice())
	}
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return net.IP(addr.WithZone("").AsSlice())
	}
	return nil
}

func socketPeerKey(remoteAddr string) string {
	if ip := socketPeerIP(remoteAddr); ip != nil {
		return ip.String()
	}
	if remoteAddr = strings.TrimSpace(remoteAddr); remoteAddr != "" {
		// Unparseable peers key on their host only, so the ephemeral port
		// cannot hand each connection a fresh budget.
		host := remoteAddr
		if parsedHost, _, err := net.SplitHostPort(remoteAddr); err == nil {
			host = parsedHost
		}
		if zone := strings.IndexByte(host, '%'); zone >= 0 {
			host = host[:zone]
		}
		return host
	}
	return "unknown"
}

// trustedProxyCache memoizes the last parsed CIDR list: the trusted-proxy
// configuration changes at admin pace, but parsing runs on every HTTP request
// and WebSocket connection.
var trustedProxyCache = struct {
	mu     sync.Mutex
	raw    []string
	parsed []*net.IPNet
}{}

// parseTrustedProxyCIDRs converts the configured CIDR strings to networks.
// The returned slice is shared between callers and must only be read.
func parseTrustedProxyCIDRs(cidrs []string) []*net.IPNet {
	if len(cidrs) == 0 {
		return []*net.IPNet{}
	}
	trustedProxyCache.mu.Lock()
	defer trustedProxyCache.mu.Unlock()
	if slices.Equal(trustedProxyCache.raw, cidrs) {
		return trustedProxyCache.parsed
	}
	parsed := make([]*net.IPNet, 0, len(cidrs))
	for _, cidr := range cidrs {
		_, network, err := net.ParseCIDR(strings.TrimSpace(cidr))
		if err == nil {
			parsed = append(parsed, network)
		}
	}
	trustedProxyCache.raw = append([]string(nil), cidrs...)
	trustedProxyCache.parsed = parsed
	return parsed
}

func isTrusted(ip net.IP, trusted []*net.IPNet) bool {
	for _, network := range trusted {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}
