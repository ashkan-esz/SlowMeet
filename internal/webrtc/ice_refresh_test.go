package webrtc

import (
	"testing"
)

func TestRefreshICEServersReplacesCredentialsAndKeepsPolicy(t *testing.T) {
	t.Parallel()
	stun := []string{"stun:stun.example.com:3478"}
	turn := []string{"turn:turn.example.com:3478"}
	peer, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		stun, turn, "old-user", "old-password", 0, 0, false, "relay", "", nil,
	)
	if err != nil {
		t.Fatalf("NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP() error = %v", err)
	}
	defer peer.Close()

	if err := peer.RefreshICEServers(ICEServersFor(stun, turn, "new-user", "new-password")); err != nil {
		t.Fatalf("RefreshICEServers() error = %v", err)
	}

	got := peer.Connection().GetConfiguration()
	if len(got.ICEServers) != 2 {
		t.Fatalf("ICEServers = %+v, want STUN and TURN entries", got.ICEServers)
	}
	turnServer := got.ICEServers[1]
	if turnServer.Username != "new-user" || turnServer.Credential != "new-password" {
		t.Fatalf("TURN server = %+v, want refreshed credentials", turnServer)
	}
	if len(turnServer.URLs) != 1 || turnServer.URLs[0] != turn[0] {
		t.Fatalf("TURN URLs = %v, want %v", turnServer.URLs, turn)
	}
	if got.ICETransportPolicy.String() != "relay" {
		t.Fatalf("ICETransportPolicy = %v, want relay", got.ICETransportPolicy)
	}
}

func TestRefreshICEServersRejectsNilPeer(t *testing.T) {
	t.Parallel()
	var peer *Peer
	if err := peer.RefreshICEServers(nil); err == nil {
		t.Fatal("RefreshICEServers() on nil peer returned nil error")
	}
}

func TestICEServersForOmitsTURNWithoutURLs(t *testing.T) {
	t.Parallel()
	got := ICEServersFor([]string{"stun:stun.example.com:3478"}, nil, "user", "pass")
	if len(got) != 1 || got[0].Username != "" {
		t.Fatalf("ICEServersFor() = %+v, want only the STUN entry", got)
	}
}
