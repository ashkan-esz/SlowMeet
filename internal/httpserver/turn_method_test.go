package httpserver

import "testing"

func TestTurnConnectionMethod(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "default udp", raw: "turn:host:3478", want: "turn-udp"},
		{name: "explicit tcp", raw: "turn:host:3478?transport=tcp", want: "turn-tcp"},
		{name: "turns is tls", raw: "turns:host:443?transport=tcp", want: "turn-tls"},
		{name: "empty query", raw: "turn:host?", want: "turn-udp"},
		{name: "query without equals", raw: "turn:host?foo", want: "turn-udp"},
		{name: "transport after other param", raw: "turn:host?a=b&transport=udp", want: "turn-udp"},
		{name: "uppercase scheme and parameter", raw: "TURN:HOST?TRANSPORT=TCP", want: "turn-tcp"},
		{name: "last transport wins", raw: "turn:host?transport=tcp&transport=udp", want: "turn-udp"},
		{name: "empty leading parameter", raw: "turn:host?&transport=tcp", want: "turn-tcp"},
		{name: "transport without equals", raw: "turn:host?transport", want: "turn-udp"},
		{name: "extra equals stays in value", raw: "turn:host?transport=tcp=x", want: ""},
		{name: "unknown transport", raw: "turn:host?transport=sctp", want: ""},
		{name: "nested question mark stays in parameter", raw: "turn:host?x?transport=tcp", want: "turn-udp"},
		{name: "non turn scheme", raw: "stun:host:3478", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := turnConnectionMethod(tt.raw); got != tt.want {
				t.Fatalf("turnConnectionMethod(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}
