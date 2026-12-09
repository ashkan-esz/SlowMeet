package signaling

import (
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
	"SlowMeet/internal/webrtc"
)

func serverICERefreshConfig() config.Config {
	return config.Config{
		STUNServers:        []string{"stun:stun.example.com:3478"},
		TURNURLs:           []string{"turn:turn.example.com:3478?transport=udp"},
		TURNUsername:       "static-user",
		TURNPassword:       "static-password",
		TURNSharedSecret:   "test-shared-secret",
		TURNCredentialTTL:  time.Hour,
		ICETransportPolicy: "relay",
	}
}

func TestServerTURNCredentialsPrefersIssuedCredentials(t *testing.T) {
	t.Parallel()
	cfg := serverICERefreshConfig()
	now := time.Unix(1_900_000_000, 0)

	username, password := serverTURNCredentials(&cfg, "sfu-p1", now)
	wantUser, wantPass, ok := cfg.TURNCredentials("sfu-p1", now)
	if !ok || username != wantUser || password != wantPass {
		t.Fatalf("serverTURNCredentials() = %q, %q; want issued %q, %q", username, password, wantUser, wantPass)
	}

	static := cfg
	static.TURNSharedSecret = ""
	username, password = serverTURNCredentials(&static, "sfu-p1", now)
	if username != "static-user" || password != "static-password" {
		t.Fatalf("serverTURNCredentials() without secret = %q, %q; want static pair", username, password)
	}
}

// TestServerICEServersMatchJoinPeer checks that a peer built from the join
// arguments carries the same ICE servers as ICEServersFor produces for the
// refresh path at the same instant.
func TestServerICEServersMatchJoinPeer(t *testing.T) {
	t.Parallel()
	cfg := serverICERefreshConfig()
	now := time.Unix(1_900_000_000, 0)
	username, password := serverTURNCredentials(&cfg, "sfu-p1", now)

	peer, err := webrtc.NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		cfg.STUNServers, cfg.ServerTURNURLs(), username, password,
		0, 0, false, cfg.ICETransportPolicy, "", nil,
	)
	if err != nil {
		t.Fatalf("join peer: %v", err)
	}
	defer peer.Close()

	want := webrtc.ICEServersFor(cfg.STUNServers, cfg.ServerTURNURLs(), username, password)
	if got := peer.Connection().GetConfiguration().ICEServers; !reflect.DeepEqual(got, want) {
		t.Fatalf("join ICEServers = %+v, want %+v", got, want)
	}
}

// TestICERestartRefreshesServerTURNCredentials checks that a restart replaces
// a peer's expired TURN credentials with ones issued at restart time.
func TestICERestartRefreshesServerTURNCredentials(t *testing.T) {
	t.Parallel()
	cfg := serverICERefreshConfig()
	joinTime := time.Now().Add(-2 * cfg.TURNCredentialTTL)
	oldUser, oldPass := serverTURNCredentials(&cfg, "sfu-p1", joinTime)

	peer, err := webrtc.NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		cfg.STUNServers, cfg.ServerTURNURLs(), oldUser, oldPass,
		0, 0, false, cfg.ICETransportPolicy, "", nil,
	)
	if err != nil {
		t.Fatalf("join peer: %v", err)
	}
	defer peer.Close()

	hub := NewHub(meeting.New(1), config.NewStore(cfg), slog.Default())
	c := &client{
		peer:        peer,
		participant: meeting.Participant{ID: "sfu-p1"},
	}
	before := time.Now()
	hub.refreshServerICEServers(c)
	after := time.Now()

	servers := peer.Connection().GetConfiguration().ICEServers
	if len(servers) != 2 {
		t.Fatalf("ICEServers = %+v, want STUN and TURN entries", servers)
	}
	turnServer := servers[1]
	if turnServer.Username == oldUser || turnServer.Credential == oldPass {
		t.Fatalf("TURN credentials were not refreshed: %+v", turnServer)
	}
	expiry, err := strconv.ParseInt(strings.SplitN(turnServer.Username, ":", 2)[0], 10, 64)
	if err != nil {
		t.Fatalf("refreshed username %q has no expiry: %v", turnServer.Username, err)
	}
	ttl := int64(cfg.TURNCredentialTTL / time.Second)
	if expiry < before.Unix()+ttl || expiry > after.Unix()+ttl {
		t.Fatalf("refreshed expiry = %d, want between %d and %d", expiry, before.Unix()+ttl, after.Unix()+ttl)
	}
	// The refreshed pair must be the one issued for that expiry.
	wantUser, wantPass, _ := cfg.TURNCredentials("sfu-p1", time.Unix(expiry-ttl, 0))
	if turnServer.Username != wantUser || turnServer.Credential != wantPass {
		t.Fatalf("refreshed TURN credentials do not match issued pair for expiry %d", expiry)
	}
}
