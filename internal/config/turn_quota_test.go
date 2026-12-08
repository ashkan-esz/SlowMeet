package config

import (
	"strings"
	"testing"
	"time"
)

func TestBrowserTURNSubjectIsStablePerSessionAndRevealsNothing(t *testing.T) {
	cfg := Config{TURNSharedSecret: "shared-secret", TURNCredentialTTL: time.Hour}
	const session = "3f1c2a7e-6b1d-4c55-9f8e-2a1b0c9d8e7f"
	subject := cfg.BrowserTURNSubject(session)

	if again := cfg.BrowserTURNSubject(session); again != subject {
		t.Fatalf("BrowserTURNSubject is not stable for one session: %q then %q", subject, again)
	}
	if !strings.HasPrefix(subject, "browser-") || strings.Contains(subject, ":") {
		t.Fatalf("BrowserTURNSubject = %q, want a browser- subject without a colon", subject)
	}
	if strings.Contains(subject, session) || strings.Contains(subject, "shared-secret") {
		t.Fatalf("BrowserTURNSubject = %q gives away the session or the secret", subject)
	}

	tests := []struct {
		name    string
		cfg     Config
		session string
	}{
		{name: "another session", cfg: cfg, session: "another-session"},
		{name: "another secret", cfg: Config{TURNSharedSecret: "other-secret", TURNCredentialTTL: time.Hour}, session: session},
		{name: "no session", cfg: cfg, session: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.cfg.BrowserTURNSubject(test.session); got == subject {
				t.Fatalf("BrowserTURNSubject = %q, the same as for the first session", got)
			}
		})
	}

	// Credentials issued to one session at different times differ only in
	// their expiry, which is what the relay's quota relies on.
	now := time.Unix(1700000000, 0)
	first, _, _ := cfg.TURNCredentials(subject, now)
	later, _, _ := cfg.TURNCredentials(cfg.BrowserTURNSubject(session), now.Add(time.Minute))
	_, firstSubject, _ := strings.Cut(first, ":")
	_, laterSubject, _ := strings.Cut(later, ":")
	if first == later || firstSubject != laterSubject || firstSubject != subject {
		t.Fatalf("usernames %q and %q, want different expiries with subject %q", first, later, subject)
	}
}

func TestEffectiveTURNServerAllocationQuota(t *testing.T) {
	threeURLs := []string{"turn:a:3478?transport=udp", "turn:a:3478?transport=tcp", "turns:a:5349"}
	tests := []struct {
		name string
		cfg  Config
		want int
	}{
		{name: "one URL without rotation keeps the floor", cfg: Config{TURNURLs: threeURLs[:1]}, want: 32},
		{name: "no URL keeps the floor", cfg: Config{TURNTCPRotateInterval: 12 * time.Second}, want: 32},
		// Nine allocations per URL on the default 12 s rotation, three URLs,
		// three times over.
		{name: "default rotation on three URLs", cfg: Config{TURNURLs: threeURLs, TURNTCPRotateInterval: 12 * time.Second}, want: 81},
		{name: "TURN_URL alone", cfg: Config{TURNURL: threeURLs[0], TURNTCPRotateInterval: 10 * time.Second}, want: 32},
		{name: "configured", cfg: Config{TURNURLs: threeURLs, TURNTCPRotateInterval: 12 * time.Second, TURNServerAllocationQuota: 4}, want: 4},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.cfg.EffectiveTURNServerAllocationQuota(); got != test.want {
				t.Fatalf("EffectiveTURNServerAllocationQuota() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestLoadFromEnvReadsTheTURNAllocationQuota(t *testing.T) {
	turnServerEnv(t, map[string]string{"TURN_SERVER_ALLOCATION_QUOTA": "200"})
	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if cfg.TURNServerAllocationQuota != 200 || cfg.EffectiveTURNServerAllocationQuota() != 200 {
		t.Fatalf("allocation quota = %d (effective %d), want 200",
			cfg.TURNServerAllocationQuota, cfg.EffectiveTURNServerAllocationQuota())
	}
}
