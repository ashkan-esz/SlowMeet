package config

import "testing"

func TestICEUDPPortsNeeded(t *testing.T) {
	tests := []struct {
		name        string
		cfg         Config
		wantPorts   int
		wantNeeded  int
		wantWarning bool
	}{
		{"any port", Config{MaxParticipants: 100}, 0, 0, false},
		{"default range, default room", Config{ICEUDPPortMin: 50000, ICEUDPPortMax: 50100, MaxParticipants: 5},
			101, 10, false},
		{"default range, largest room", Config{ICEUDPPortMin: 50000, ICEUDPPortMax: 50100, MaxParticipants: 100},
			101, 200, true},
		{"exactly enough", Config{ICEUDPPortMin: 50000, ICEUDPPortMax: 50199, MaxParticipants: 100},
			200, 200, false},
		{"a STUN URL adds a socket per peer", Config{ICEUDPPortMin: 50000, ICEUDPPortMax: 50100, MaxParticipants: 30,
			STUNServers: []string{"stun:stun.example.org:3478"}}, 101, 120, true},
		{"the SFU skips STUN when ICE_PUBLIC_IP is set", Config{ICEUDPPortMin: 50000, ICEUDPPortMax: 50100, MaxParticipants: 30,
			STUNServers: []string{"stun:stun.example.org:3478"}, ICEPublicIP: "203.0.113.7"}, 101, 60, false},
		{"relay-only binds outside the range", Config{ICEUDPPortMin: 50000, ICEUDPPortMax: 50000, MaxParticipants: 100,
			ICETransportPolicy: "relay"}, 1, 0, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ports, needed := test.cfg.ICEUDPPortsNeeded()
			if ports != test.wantPorts || needed != test.wantNeeded {
				t.Fatalf("ICEUDPPortsNeeded() = %d, %d; want %d, %d", ports, needed, test.wantPorts, test.wantNeeded)
			}
			if warn := needed > ports; warn != test.wantWarning {
				t.Fatalf("short = %t, want %t", warn, test.wantWarning)
			}
		})
	}
}
