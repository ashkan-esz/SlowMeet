package ratelimit

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllowAttemptReservesBudgetAndRefundRestoresIt(t *testing.T) {
	current := time.Unix(0, 0)
	limiter := NewWithClock(60, 2, func() time.Time { return current })
	if !limiter.AllowAttempt("192.0.2.1") || !limiter.AllowAttempt("192.0.2.1") {
		t.Fatal("expected initial attempts to be allowed")
	}
	if limiter.AllowAttempt("192.0.2.1") {
		t.Fatal("expected exhausted attempt budget to reject before verification")
	}
	limiter.RefundAttempt("192.0.2.1")
	if !limiter.AllowAttempt("192.0.2.1") {
		t.Fatal("successful verification refund did not restore one attempt")
	}
	current = current.Add(time.Minute)
	if !limiter.AllowAttempt("192.0.2.1") {
		t.Fatal("refill did not restore attempt budget")
	}
}

func TestReportFailureAllowsBurstThenBlocks(t *testing.T) {
	limiter := New(60, 3)
	for i := 0; i < 3; i++ {
		if !limiter.ReportFailure("1.2.3.4") {
			t.Fatalf("attempt %d blocked within burst", i+1)
		}
	}
	if limiter.ReportFailure("1.2.3.4") {
		t.Fatal("attempt beyond burst was allowed")
	}
}

func TestReportFailureRefillsOverTime(t *testing.T) {
	current := time.Unix(0, 0)
	limiter := New(60, 1)
	limiter.now = func() time.Time { return current }

	if !limiter.ReportFailure("1.2.3.4") {
		t.Fatal("first attempt was blocked")
	}
	if limiter.ReportFailure("1.2.3.4") {
		t.Fatal("second attempt was allowed with an empty bucket")
	}
	current = current.Add(time.Second)
	if !limiter.ReportFailure("1.2.3.4") {
		t.Fatal("refilled token was not granted after one second")
	}
}

func TestReportFailureIsolatesKeys(t *testing.T) {
	limiter := New(60, 2)
	limiter.ReportFailure("1.2.3.4")
	limiter.ReportFailure("1.2.3.4")
	if limiter.ReportFailure("1.2.3.4") {
		t.Fatal("exhausted key was allowed")
	}
	if !limiter.ReportFailure("5.6.7.8") {
		t.Fatal("independent key was throttled by another key's failures")
	}
}

func TestAllowAttemptEvictsLeastRecentlyUsedBucketWhenFull(t *testing.T) {
	current := time.Unix(1000, 0)
	limiter := NewWithClock(60, 1, func() time.Time { return current })
	for i := 0; i < maxBuckets; i++ {
		current = current.Add(time.Millisecond)
		limiter.AllowAttempt(fmt.Sprintf("key-%d", i))
	}
	// Using key-0 again makes key-1 the least recently used bucket.
	current = current.Add(time.Millisecond)
	limiter.RefundAttempt("key-0")

	current = current.Add(time.Millisecond)
	if !limiter.AllowAttempt("new-key") {
		t.Fatal("new key was rejected while the bucket map was full")
	}
	if len(limiter.buckets) != maxBuckets {
		t.Fatalf("bucket count = %d, want %d", len(limiter.buckets), maxBuckets)
	}
	if _, ok := limiter.buckets["key-1"]; ok {
		t.Fatal("least recently used bucket was not evicted")
	}
	if _, ok := limiter.buckets["key-0"]; !ok {
		t.Fatal("recently used bucket was evicted")
	}
}

func TestClientKeyByAddressFamily(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		want       string
	}{
		{name: "IPv4 keeps its address", remoteAddr: "203.0.113.7:54321", want: "203.0.113.7"},
		{name: "IPv4-mapped IPv6 is IPv4", remoteAddr: "[::ffff:203.0.113.7]:443", want: "203.0.113.7"},
		{name: "IPv6 uses its /64 prefix", remoteAddr: "[2001:db8:1:2:3:4:5:6]:443", want: "2001:db8:1:2::/64"},
		{name: "same /64 gives same key", remoteAddr: "[2001:db8:1:2:ffff::1]:443", want: "2001:db8:1:2::/64"},
		{name: "different /64 gives different key", remoteAddr: "[2001:db8:1:3::1]:443", want: "2001:db8:1:3::/64"},
		{name: "zoned IPv6 uses its /64 prefix", remoteAddr: "[fe80:0:0:1::1%eth0]:5555", want: "fe80:0:0:1::/64"},
		{name: "zoned IPv6 ports share one key", remoteAddr: "[fe80:0:0:1::2%eth0]:6666", want: "fe80:0:0:1::/64"},
		{name: "zoned IPv6 without port uses its /64 prefix", remoteAddr: "fe80:0:0:1::1%eth0", want: "fe80:0:0:1::/64"},
		{name: "unparseable host keys on host without port", remoteAddr: "peer.example.test:5555", want: "peer.example.test"},
		{name: "unparseable zoned host keys without zone or port", remoteAddr: "peer%eth0:5555", want: "peer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/", nil)
			request.RemoteAddr = tt.remoteAddr
			if got := ClientIP(request); got != tt.want {
				t.Fatalf("ClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUntrustedForwarderFlagsALocalProxyThatIsNotTrusted(t *testing.T) {
	loopback := []string{"127.0.0.1/32", "::1/128"}
	tests := []struct {
		name    string
		remote  string
		forward string
		trusted []string
		want    bool
	}{
		{"loopback proxy, nothing trusted", "127.0.0.1:41000", "198.51.100.7", nil, true},
		{"IPv6 loopback proxy, nothing trusted", "[::1]:41000", "198.51.100.7", nil, true},
		{"docker bridge proxy, nothing trusted", "172.17.0.1:41000", "198.51.100.7", nil, true},
		{"loopback proxy, trusted", "127.0.0.1:41000", "198.51.100.7", loopback, false},
		{"loopback without a forwarded header", "127.0.0.1:41000", "", nil, false},
		{"public client sending its own header", "203.0.113.9:41000", "198.51.100.7", nil, false},
		{"unparseable peer", "not-an-address", "198.51.100.7", nil, false},
	}
	for _, test := range tests {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = test.remote
		if test.forward != "" {
			r.Header.Set("X-Forwarded-For", test.forward)
		}
		if got := UntrustedForwarder(r, test.trusted); got != test.want {
			t.Errorf("%s: UntrustedForwarder = %v, want %v", test.name, got, test.want)
		}
	}
}
