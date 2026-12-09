package turnserver

import (
	"errors"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

// TestRelayRefusesAllocationsBeyondTheSubjectQuota checks that one credential
// subject cannot hold more relay ports than its quota, however many times it
// asks for fresh credentials, while other subjects still allocate, and that a
// released allocation gives its slot back.
func TestRelayRefusesAllocationsBeyondTheSubjectQuota(t *testing.T) {
	cfg := testConfig(t, 6)
	cfg.TURNServerAllocationQuota = 2
	server := startRelay(t, cfg)
	subject := cfg.BrowserTURNSubject("greedy-session")
	now := time.Now()
	// credentials issues subject's credentials as if requested offset later:
	// a later request carries a later expiry and so another username.
	credentials := func(subject string, offset time.Duration) (string, string) {
		t.Helper()
		username, password, ok := cfg.TURNCredentials(subject, now.Add(offset))
		if !ok {
			t.Fatal("the test configuration issues no TURN credentials")
		}
		return username, password
	}

	username, password := credentials(subject, 0)
	first, err := newTURNClient(t, server, "udp", username, password).Allocate()
	if err != nil {
		t.Fatalf("first allocation: %v", err)
	}
	username, password = credentials(subject, time.Second)
	second, err := newTURNClient(t, server, "tcp", username, password).Allocate()
	if err != nil {
		t.Fatalf("second allocation: %v", err)
	}
	defer second.Close()

	username, password = credentials(subject, 2*time.Second)
	var turnError *stun.TurnError
	if relay, err := newTURNClient(t, server, "udp", username, password).Allocate(); err == nil {
		_ = relay.Close()
		t.Fatal("the relay allocated beyond the subject's quota with freshly issued credentials")
	} else if !errors.As(err, &turnError) || turnError.ErrorCodeAttr.Code != stun.CodeAllocQuotaReached {
		t.Fatalf("allocation beyond the quota failed with %v, want 486 Allocation Quota Reached", err)
	}
	if got := server.Stats().QuotaRejections; got != 1 {
		t.Fatalf("Stats().QuotaRejections = %d, want 1", got)
	}

	username, password = credentials(cfg.BrowserTURNSubject("other-session"), 0)
	other, err := newTURNClient(t, server, "udp", username, password).Allocate()
	if err != nil {
		t.Fatalf("another subject's allocation: %v", err)
	}
	defer other.Close()

	// Closing a client allocation deallocates it (a Refresh with a zero
	// lifetime), which frees one slot of the subject's quota.
	if err := first.Close(); err != nil {
		t.Fatalf("release the first allocation: %v", err)
	}
	eventually(t, "the released allocation is gone", func() bool { return server.AllocationCount() == 2 })
	username, password = credentials(subject, 3*time.Second)
	again, err := newTURNClient(t, server, "udp", username, password).Allocate()
	if err != nil {
		t.Fatalf("allocation after one was released: %v", err)
	}
	defer again.Close()
	if got := server.Stats().QuotaRejections; got != 1 {
		t.Fatalf("Stats().QuotaRejections = %d, want 1", got)
	}
}

func TestCredentialSubject(t *testing.T) {
	tests := []struct {
		username string
		want     string
	}{
		{"1700003600:browser-abc", "browser-abc"},
		{"1700003600:sfu:p1", "sfu:p1"},
		{"1700003600:", ""},
		{"no-expiry", "no-expiry"},
	}
	for _, test := range tests {
		if got := credentialSubject(test.username); got != test.want {
			t.Errorf("credentialSubject(%q) = %q, want %q", test.username, got, test.want)
		}
	}
}
