package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadFromEnvAdminPassword(t *testing.T) {
	for value, want := range map[string]string{"": "admin", "my-own-password": "my-own-password"} {
		t.Setenv("ADMIN_PASSWORD", value)
		cfg, err := LoadFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.AdminPassword != want {
			t.Fatalf("ADMIN_PASSWORD=%q gives admin password %q, want %q", value, cfg.AdminPassword, want)
		}
	}
}

func TestLoadFromEnvAppliesDefaults(t *testing.T) {
	t.Setenv("APP_NAME", "")
	t.Setenv("APP_ENV", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("MAX_PARTICIPANTS", "")
	t.Setenv("DEFAULT_VIDEO_QUALITY", "")
	t.Setenv("MAX_VIDEO_QUALITY", "")
	t.Setenv("DEFAULT_VIDEO_FPS", "")
	t.Setenv("DEFAULT_AUDIO_BITRATE", "")
	t.Setenv("MAX_VIDEO_BITRATE", "")
	t.Setenv("MAX_AUDIO_BITRATE", "")
	t.Setenv("ENABLE_SCREEN_SHARE", "")
	t.Setenv("RECONNECT_TIMEOUT_SECONDS", "")
	t.Setenv("TURN_URL", "")
	t.Setenv("TURN_URLS", "")
	t.Setenv("TURN_USERNAME", "")
	t.Setenv("TURN_PASSWORD", "")
	t.Setenv("TURN_SHARED_SECRET", "")
	t.Setenv("TURN_CREDENTIAL_TTL_SECONDS", "")
	t.Setenv("ICE_IPV4_ONLY", "")
	t.Setenv("ICE_PUBLIC_IP", "")
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	t.Setenv("ICE_TRANSPORT_POLICY", "")
	t.Setenv("SIMULCAST_ENABLED", "")
	t.Setenv("OPUS_DTX_ENABLED", "")
	t.Setenv("ICE_UDP_PORT_MIN", "")
	t.Setenv("ICE_UDP_PORT_MAX", "")
	t.Setenv("LOG_LEVEL", "")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if cfg.HTTPAddr != ":8080" || cfg.MaxParticipants != 5 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.AppName != "SlowMeet" {
		t.Fatalf("AppName = %q, want SlowMeet", cfg.AppName)
	}
	if cfg.DefaultVideoQuality != "low" || cfg.DefaultVideoFPS != 15 {
		t.Fatalf("unexpected media defaults: %+v", cfg)
	}
	if cfg.MaxVideoQuality != "ultra" {
		t.Fatalf("unexpected maximum video quality: %+v", cfg)
	}
	if cfg.MaxVideoFPS != 60 {
		t.Fatalf("unexpected maximum FPS: %+v", cfg)
	}
	if cfg.MaxAudioBitrate != 256000 {
		t.Fatalf("unexpected maximum audio bitrate: %+v", cfg)
	}
	if cfg.ICEUDPPortMin != 50000 || cfg.ICEUDPPortMax != 50100 {
		t.Fatalf("unexpected ICE UDP port range: %d-%d", cfg.ICEUDPPortMin, cfg.ICEUDPPortMax)
	}
	if cfg.TURNCredentialTTL != 24*time.Hour {
		t.Fatalf("unexpected TURN credential TTL: %s", cfg.TURNCredentialTTL)
	}
	if !cfg.ICEIPv4Only {
		t.Fatal("expected IPv4-only ICE default")
	}
	if cfg.ICEPublicIP != "" {
		t.Fatalf("expected no public ICE IP by default, got %q", cfg.ICEPublicIP)
	}
	if len(cfg.TrustedProxyCIDRs) != 0 {
		t.Fatalf("trusted proxies should be opt-in by default, got %#v", cfg.TrustedProxyCIDRs)
	}
	if cfg.ICETransportPolicy != "all" || cfg.SimulcastEnabled {
		t.Fatalf("unexpected ICE and simulcast defaults: policy=%q simulcast=%t", cfg.ICETransportPolicy, cfg.SimulcastEnabled)
	}
	if !cfg.OpusDTXEnabled {
		t.Fatal("Opus DTX should be enabled by default")
	}
	if cfg.ReconnectTimeout != 30*time.Second {
		t.Fatalf("unexpected reconnect timeout: %s", cfg.ReconnectTimeout)
	}
	if !cfg.RetainChatHistory {
		t.Fatal("chat history retention must default to enabled")
	}
}

func TestLoadFromEnvReadsAppName(t *testing.T) {
	t.Setenv("APP_NAME", "Example Meet")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if cfg.AppName != "Example Meet" {
		t.Fatalf("AppName = %q, want Example Meet", cfg.AppName)
	}
}

func TestLoadFromEnvParsesTURNAndIPv4Settings(t *testing.T) {
	t.Setenv("TURN_URL", "turn:legacy.example.com:3478")
	t.Setenv("TURN_URLS", "turn:turn.example.com:3478?transport=udp, turns:turn.example.com:443?transport=tcp")
	t.Setenv("TURN_SHARED_SECRET", "shared-secret")
	t.Setenv("TURN_CREDENTIAL_TTL_SECONDS", "600")
	t.Setenv("ICE_IPV4_ONLY", "false")
	t.Setenv("ICE_PUBLIC_IP", "203.0.113.42")
	t.Setenv("ICE_TRANSPORT_POLICY", "relay")
	t.Setenv("SIMULCAST_ENABLED", "true")
	t.Setenv("OPUS_DTX_ENABLED", "false")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if got := cfg.EffectiveTURNURLs(); len(got) != 2 || got[0] != "turn:turn.example.com:3478?transport=udp" ||
		got[1] != "turns:turn.example.com:443?transport=tcp" {
		t.Fatalf("unexpected TURN URLs: %#v", got)
	}
	if cfg.TURNCredentialTTL != 10*time.Minute || cfg.ICEIPv4Only {
		t.Fatalf("unexpected TURN/IPv4 settings: %+v", cfg)
	}
	if cfg.ICETransportPolicy != "relay" || !cfg.SimulcastEnabled {
		t.Fatalf("unexpected ICE policy or simulcast setting: %+v", cfg)
	}
	if cfg.OpusDTXEnabled {
		t.Fatal("OPUS_DTX_ENABLED=false was not applied")
	}
	if cfg.ICEPublicIP != "203.0.113.42" {
		t.Fatalf("unexpected public ICE IP: %q", cfg.ICEPublicIP)
	}
}

func TestLoadFromEnvRejectsInvalidICEPublicIP(t *testing.T) {
	t.Setenv("ICE_PUBLIC_IP", "not-an-ip")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected invalid ICE public IP to fail")
	}
}

func TestLoadFromEnvReadsTrustedProxyCIDRs(t *testing.T) {
	t.Setenv("TRUSTED_PROXY_CIDRS", "127.0.0.1/32, 2001:db8:1::/48")
	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if len(cfg.TrustedProxyCIDRs) != 2 || cfg.TrustedProxyCIDRs[0] != "127.0.0.1/32" || cfg.TrustedProxyCIDRs[1] != "2001:db8:1::/48" {
		t.Fatalf("TrustedProxyCIDRs = %#v", cfg.TrustedProxyCIDRs)
	}
}

func TestLoadFromEnvRejectsInvalidTrustedProxyCIDRs(t *testing.T) {
	t.Setenv("TRUSTED_PROXY_CIDRS", "127.0.0.1,not-a-cidr")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected malformed trusted proxy CIDR to fail")
	}
}

// A /0 is reported and not refused, so that a server that ran with it still
// starts after an update.
func TestTrustsEveryClient(t *testing.T) {
	for value, want := range map[string]bool{
		"": false, "127.0.0.1/32,::1/128": false,
		"0.0.0.0/0": true, "::/0": true, "127.0.0.1/32,0.0.0.0/0": true,
	} {
		t.Setenv("TRUSTED_PROXY_CIDRS", value)
		cfg, err := LoadFromEnv()
		if err != nil {
			t.Fatalf("TRUSTED_PROXY_CIDRS=%s: %v", value, err)
		}
		if got := cfg.TrustsEveryClient(); got != want {
			t.Errorf("TRUSTED_PROXY_CIDRS=%s: TrustsEveryClient = %v, want %v", value, got, want)
		}
	}
}

func TestLoadFromEnvRequiresTURNForRelayPolicy(t *testing.T) {
	tests := []struct {
		name    string
		policy  string
		urls    string
		secret  string
		ttl     string
		wantErr bool
	}{
		{name: "all policy needs no TURN", policy: "all", wantErr: false},
		{name: "relay without URLs or secret", policy: "relay", wantErr: true},
		{name: "relay with URLs but no secret", policy: "relay", urls: "turn:turn.example.com:3478?transport=tcp", wantErr: true},
		{name: "relay with secret but no URLs", policy: "relay", secret: "shared-secret", wantErr: true},
		{name: "relay with URLs and secret", policy: "relay", urls: "turn:turn.example.com:3478?transport=tcp", secret: "shared-secret", wantErr: false},
		{name: "relay with URLs and secret and default TTL", policy: "relay", urls: "turn:turn.example.com:3478?transport=tcp", secret: "shared-secret", ttl: "", wantErr: false},
		{name: "relay with zero credential TTL", policy: "relay", urls: "turn:turn.example.com:3478?transport=tcp", secret: "shared-secret", ttl: "0", wantErr: true},
		{name: "all policy with zero credential TTL", policy: "all", urls: "turn:turn.example.com:3478?transport=tcp", secret: "shared-secret", ttl: "0", wantErr: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ICE_TRANSPORT_POLICY", tt.policy)
			t.Setenv("TURN_URL", "")
			t.Setenv("TURN_URLS", tt.urls)
			t.Setenv("TURN_SHARED_SECRET", tt.secret)
			t.Setenv("TURN_CREDENTIAL_TTL_SECONDS", tt.ttl)
			_, err := LoadFromEnv()
			if (err != nil) != tt.wantErr {
				t.Fatalf("LoadFromEnv() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr && tt.ttl == "0" && !strings.Contains(err.Error(), "TURN_CREDENTIAL_TTL_SECONDS") {
				t.Fatalf("error does not name TURN_CREDENTIAL_TTL_SECONDS: %v", err)
			}
		})
	}
}

func TestLoadFromEnvRejectsInvalidICETransportPolicy(t *testing.T) {
	t.Setenv("ICE_TRANSPORT_POLICY", "udp")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected invalid ICE transport policy to fail")
	}
}

func TestTURNCredentialsAreTimeLimitedAndDeterministic(t *testing.T) {
	cfg := Config{TURNSharedSecret: "shared-secret", TURNCredentialTTL: time.Hour}
	now := time.Unix(1700000000, 0)

	username, credential, ok := cfg.TURNCredentials("participant-1", now)
	if !ok {
		t.Fatal("expected TURN credentials to be generated")
	}
	if username != "1700003600:participant-1" {
		t.Fatalf("unexpected TURN username: %q", username)
	}
	if credential == "" {
		t.Fatal("expected non-empty TURN credential")
	}
	if otherUsername, otherCredential, otherOK := cfg.TURNCredentials("participant-1", now.Add(time.Second)); !otherOK ||
		otherUsername == username || otherCredential == credential {
		t.Fatal("expected credentials to change as expiry changes")
	}
}

func TestMeetingPasswordUsesConstantTimeComparisonSemantics(t *testing.T) {
	cfg := Config{MeetingPassword: "secret"}
	if cfg.CheckMeetingPassword("wrong") || !cfg.CheckMeetingPassword("secret") {
		t.Fatal("expected only the configured password to be accepted")
	}
}

func TestLoadFromEnvRejectsInvalidValues(t *testing.T) {
	t.Setenv("MAX_PARTICIPANTS", "0")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected invalid participant limit to fail")
	}

	t.Setenv("MAX_PARTICIPANTS", "101")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected excessive participant limit to fail")
	}
}

func TestLoadFromEnvRejectsMalformedTypedValues(t *testing.T) {
	t.Setenv("MAX_PARTICIPANTS", "not-a-number")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected malformed integer to fail")
	}

	t.Setenv("MAX_PARTICIPANTS", "5")
	t.Setenv("ENABLE_SCREEN_SHARE", "sometimes")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected malformed boolean to fail")
	}

	t.Setenv("ENABLE_SCREEN_SHARE", "true")
	t.Setenv("RECONNECT_TIMEOUT_SECONDS", "not-a-number")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected malformed reconnect timeout to fail")
	}
}

func TestLoadFromEnvRejectsInvalidICEUDPPortRange(t *testing.T) {
	t.Setenv("ICE_UDP_PORT_MIN", "50100")
	t.Setenv("ICE_UDP_PORT_MAX", "50000")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected reversed ICE UDP port range to fail")
	}
}

func TestValidateRejectsUnknownQualityAndLogLevel(t *testing.T) {
	cfg := Config{
		HTTPAddr:            ":8080",
		MaxParticipants:     5,
		DefaultVideoQuality: "invalid",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
		LogLevel:            "info",
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p",
		MaxScreenFPS: 30, MaxScreenBitrate: 3000000,
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("unknown video quality was accepted")
	}

	cfg.DefaultVideoQuality = "low"
	cfg.MaxVideoQuality = "low"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("matching maximum video quality rejected: %v", err)
	}
	cfg.DefaultVideoQuality = "medium"
	if err := cfg.Validate(); err == nil {
		t.Fatal("default quality above maximum was accepted")
	}
	cfg.DefaultVideoQuality = "low"
	cfg.MaxVideoQuality = "ultra"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("new maximum video quality rejected: %v", err)
	}
	cfg.MaxVideoQuality = "invalid"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unknown maximum video quality was accepted")
	}
	cfg.MaxVideoQuality = ""
	cfg.LogLevel = "trace"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unknown log level was accepted")
	}
}

func TestValidateRejectsUnboundedBitratesAndMalformedICEServers(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name:   "video bitrate over the cap",
			mutate: func(cfg *Config) { cfg.MaxVideoBitrate = 1_000_000_000 },
		},
		{
			name:   "audio bitrate over the cap",
			mutate: func(cfg *Config) { cfg.MaxAudioBitrate = 1_000_000 },
		},
		{
			name:   "stun server without a stun scheme",
			mutate: func(cfg *Config) { cfg.STUNServers = []string{"turn:stun.example.com:3478"} },
		},
		{
			name:   "stun server without an address",
			mutate: func(cfg *Config) { cfg.STUNServers = []string{"stun:"} },
		},
		{
			name:   "turn server with a bare hostname",
			mutate: func(cfg *Config) { cfg.TURNURL = "turn.example.com:3478" },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := Config{
				HTTPAddr:            ":8080",
				MaxParticipants:     5,
				DefaultVideoQuality: "low",
				MaxVideoQuality:     "ultra",
				DefaultVideoFPS:     15,
				MaxVideoFPS:         30,
				DefaultAudioBitrate: 32000,
				MaxVideoBitrate:     500000,
				MaxAudioBitrate:     64000,
				STUNServers:         []string{"stun:stun.example.com:3478"},
				TURNURLs:            []string{"turn:turn.example.com:3478?transport=udp"},
				MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p",
				MaxScreenFPS: 30, MaxScreenBitrate: 3000000,
			}
			if err := cfg.Validate(); err != nil {
				t.Fatalf("baseline configuration rejected: %v", err)
			}
			test.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("%s was accepted", test.name)
			}
		})
	}
}

func TestLoadFromEnvTURNTCPRotateInterval(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    time.Duration
		wantErr bool
	}{
		{name: "default", value: "", want: 12 * time.Second},
		{name: "disabled", value: "0", want: 0},
		{name: "custom", value: "45", want: 45 * time.Second},
		{name: "minimum", value: "10", want: 10 * time.Second},
		{name: "too short", value: "5", wantErr: true},
		{name: "too long", value: "601", wantErr: true},
		{name: "negative", value: "-1", wantErr: true},
		{name: "not a number", value: "often", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// An empty value falls back to the default, like an unset one.
			t.Setenv("TURN_TCP_ROTATE_SECONDS", tt.value)
			cfg, err := LoadFromEnv()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("LoadFromEnv() accepted TURN_TCP_ROTATE_SECONDS=%q", tt.value)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadFromEnv() error = %v", err)
			}
			if cfg.TURNTCPRotateInterval != tt.want {
				t.Fatalf("TURNTCPRotateInterval = %v, want %v", cfg.TURNTCPRotateInterval, tt.want)
			}
		})
	}
}

func TestServerTURNURLsSkipRelaysWhenTheServerIsDirectlyReachable(t *testing.T) {
	urls := []string{"turn:turn.example.com:3478?transport=tcp", "turns:turn.example.com:443?transport=tcp"}
	tests := []struct {
		name         string
		policy       string
		publicIP     string
		builtInRelay bool
		want         int
	}{
		{name: "public address, host candidates allowed", policy: "all", publicIP: "203.0.113.7", want: 0},
		{name: "public address, default policy", policy: "", publicIP: "203.0.113.7", want: 0},
		{name: "relay-only deployment keeps its relays", policy: "relay", publicIP: "203.0.113.7", want: 2},
		{name: "no public address may need the relay", policy: "all", publicIP: "", want: 2},
		// The built-in relay's sockets are on this host and reach the SFU's
		// host candidates, with or without a public address.
		{name: "built-in relay, no public address", policy: "all", publicIP: "", builtInRelay: true, want: 0},
		{name: "built-in relay, default policy", policy: "", publicIP: "", builtInRelay: true, want: 0},
		{name: "built-in relay, public address", policy: "all", publicIP: "203.0.113.7", builtInRelay: true, want: 0},
		{name: "built-in relay, relay-only deployment", policy: "relay", publicIP: "", builtInRelay: true, want: 2},
		{name: "built-in relay, relay-only with a public address", policy: "relay", publicIP: "203.0.113.7", builtInRelay: true, want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				TURNURLs: urls, ICETransportPolicy: tt.policy, ICEPublicIP: tt.publicIP,
				TURNServerEnabled: tt.builtInRelay,
			}
			if got := cfg.ServerTURNURLs(); len(got) != tt.want {
				t.Fatalf("ServerTURNURLs() = %v, want %d URLs", got, tt.want)
			}
			if got := cfg.EffectiveTURNURLs(); len(got) != 2 {
				t.Fatalf("browsers must still get every TURN URL, got %v", got)
			}
		})
	}
}

func TestServerSTUNURLsSkipSTUNWhenThePublicAddressIsConfigured(t *testing.T) {
	stun := []string{"stun:stun.example.com:3478", "stun:stun2.example.com:3478"}
	tests := []struct {
		name     string
		policy   string
		publicIP string
		stun     []string
		want     []string
	}{
		{name: "public address, host candidates allowed", policy: "all", publicIP: "203.0.113.7", stun: stun, want: nil},
		{name: "public address, default policy", policy: "", publicIP: "203.0.113.7", stun: stun, want: nil},
		// pion gathers no srflx candidates under the relay policy.
		{name: "public address, relay-only deployment", policy: "relay", publicIP: "203.0.113.7", stun: stun, want: nil},
		{name: "no public address may need STUN", policy: "all", publicIP: "", stun: stun, want: stun},
		{name: "no STUN configured", policy: "all", publicIP: "", stun: nil, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{STUNServers: tt.stun, ICETransportPolicy: tt.policy, ICEPublicIP: tt.publicIP}
			got := cfg.ServerSTUNURLs()
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ServerSTUNURLs() = %v, want %v", got, tt.want)
			}
			if len(got) > 0 {
				got[0] = "stun:mutated"
				if cfg.STUNServers[0] == "stun:mutated" {
					t.Fatal("ServerSTUNURLs() must return a copy of STUNServers")
				}
			}
			if !reflect.DeepEqual(cfg.STUNServers, tt.stun) {
				t.Fatalf("browsers must still get every STUN URL, got %v", cfg.STUNServers)
			}
		})
	}
}

// The built-in relay sends media for ICE_PUBLIC_IP to TURN_SERVER_RELAY_IP
// when this host does not own the public address, so the SFU has to gather
// there; without the relay the variable means nothing to the SFU.
func TestICELocalIPFollowsTheBuiltInRelayAddress(t *testing.T) {
	tests := []struct {
		name         string
		builtInRelay bool
		relayIP      string
		want         string
	}{
		{name: "built-in relay with a relay address", builtInRelay: true, relayIP: "10.0.1.9", want: "10.0.1.9"},
		{name: "built-in relay choosing its address", builtInRelay: true},
		{name: "no built-in relay", relayIP: "10.0.1.9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{ICEPublicIP: "203.0.113.7", TURNServerEnabled: tt.builtInRelay, TURNServerRelayIP: tt.relayIP}
			if got := cfg.ICELocalIP(); got != tt.want {
				t.Fatalf("ICELocalIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadFromEnvCameraAndScreenSettings(t *testing.T) {
	for _, key := range configEnvKeys {
		t.Setenv(key, "")
	}
	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if cfg.MaxCameraQuality != "1080p" || cfg.DefaultCameraQuality != "360p" ||
		cfg.MaxScreenFPS != 30 || cfg.DefaultScreenFPS != 0 ||
		cfg.MaxScreenBitrate != 3000000 || cfg.DefaultScreenBitrate != 0 || cfg.DefaultVideoBitrate != 0 {
		t.Fatalf("unexpected camera and screen defaults: %+v", cfg)
	}

	t.Setenv("MAX_CAMERA_QUALITY", " 720P ")
	t.Setenv("DEFAULT_CAMERA_QUALITY", "480p")
	t.Setenv("MAX_SCREEN_FPS", "15")
	t.Setenv("DEFAULT_SCREEN_FPS", "5")
	t.Setenv("MAX_SCREEN_BITRATE", "1500000")
	t.Setenv("DEFAULT_SCREEN_BITRATE", "800000")
	t.Setenv("DEFAULT_VIDEO_BITRATE", "400000")
	cfg, err = LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() with camera and screen settings error = %v", err)
	}
	if cfg.MaxCameraQuality != "720p" || cfg.DefaultCameraQuality != "480p" ||
		cfg.MaxScreenFPS != 15 || cfg.DefaultScreenFPS != 5 ||
		cfg.MaxScreenBitrate != 1500000 || cfg.DefaultScreenBitrate != 800000 ||
		cfg.DefaultVideoBitrate != 400000 {
		t.Fatalf("camera and screen settings were not read: %+v", cfg)
	}

	t.Setenv("DEFAULT_CAMERA_QUALITY", "1080p")
	if _, err := LoadFromEnv(); err == nil ||
		!strings.Contains(err.Error(), "DEFAULT_CAMERA_QUALITY must not exceed MAX_CAMERA_QUALITY") {
		t.Fatalf("default camera quality above the maximum: error = %v", err)
	}
	t.Setenv("DEFAULT_CAMERA_QUALITY", "480p")
	t.Setenv("MAX_SCREEN_FPS", "fast")
	if _, err := LoadFromEnv(); err == nil || !strings.Contains(err.Error(), "MAX_SCREEN_FPS must be an integer") {
		t.Fatalf("non-numeric MAX_SCREEN_FPS: error = %v", err)
	}
}

func TestValidateCameraAndScreenSettings(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "defaults", mutate: func(*Config) {}},
		{name: "default camera quality equal to the maximum", mutate: func(c *Config) {
			c.MaxCameraQuality, c.DefaultCameraQuality = "240p", "240p"
		}},
		{name: "unknown maximum camera quality", mutate: func(c *Config) { c.MaxCameraQuality = "4k" },
			wantErr: "MAX_CAMERA_QUALITY must be one of 240p, 360p, 480p, 720p, 1080p"},
		{name: "empty maximum camera quality", mutate: func(c *Config) { c.MaxCameraQuality = "" },
			wantErr: "MAX_CAMERA_QUALITY must be one of"},
		{name: "unknown default camera quality", mutate: func(c *Config) { c.DefaultCameraQuality = "low" },
			wantErr: "DEFAULT_CAMERA_QUALITY must be one of"},
		{name: "default camera quality above the maximum", mutate: func(c *Config) {
			c.MaxCameraQuality, c.DefaultCameraQuality = "360p", "480p"
		}, wantErr: "DEFAULT_CAMERA_QUALITY must not exceed MAX_CAMERA_QUALITY"},

		{name: "default video bitrate at the maximum", mutate: func(c *Config) { c.DefaultVideoBitrate = 500000 }},
		{name: "smallest default video bitrate", mutate: func(c *Config) { c.DefaultVideoBitrate = 1 }},
		{name: "default video bitrate above the maximum", mutate: func(c *Config) { c.DefaultVideoBitrate = 500001 },
			wantErr: "DEFAULT_VIDEO_BITRATE must be 0 (automatic) or between 1 and MAX_VIDEO_BITRATE"},
		{name: "negative default video bitrate", mutate: func(c *Config) { c.DefaultVideoBitrate = -1 },
			wantErr: "DEFAULT_VIDEO_BITRATE"},

		{name: "screen FPS bounds", mutate: func(c *Config) { c.MaxScreenFPS, c.DefaultScreenFPS = 60, 60 }},
		{name: "lowest screen FPS", mutate: func(c *Config) { c.MaxScreenFPS, c.DefaultScreenFPS = 1, 1 }},
		{name: "zero maximum screen FPS", mutate: func(c *Config) { c.MaxScreenFPS = 0 },
			wantErr: "MAX_SCREEN_FPS must be between 1 and 60"},
		{name: "maximum screen FPS above 60", mutate: func(c *Config) { c.MaxScreenFPS = 61 },
			wantErr: "MAX_SCREEN_FPS must be between 1 and 60"},
		{name: "default screen FPS above the maximum", mutate: func(c *Config) { c.DefaultScreenFPS = 31 },
			wantErr: "DEFAULT_SCREEN_FPS must be 0 (automatic) or between 1 and MAX_SCREEN_FPS"},
		{name: "negative default screen FPS", mutate: func(c *Config) { c.DefaultScreenFPS = -1 },
			wantErr: "DEFAULT_SCREEN_FPS"},

		{name: "screen bitrate bounds", mutate: func(c *Config) {
			c.MaxScreenBitrate, c.DefaultScreenBitrate = 8000000, 8000000
		}},
		{name: "lowest screen bitrate", mutate: func(c *Config) {
			c.MaxScreenBitrate, c.DefaultScreenBitrate = 100000, 100000
		}},
		{name: "maximum screen bitrate below 100 kbps", mutate: func(c *Config) { c.MaxScreenBitrate = 99999 },
			wantErr: "MAX_SCREEN_BITRATE must be between 100000 and 8000000 bps"},
		{name: "maximum screen bitrate above 8 Mbps", mutate: func(c *Config) { c.MaxScreenBitrate = 8000001 },
			wantErr: "MAX_SCREEN_BITRATE must be between 100000 and 8000000 bps"},
		{name: "default screen bitrate below 100 kbps", mutate: func(c *Config) { c.DefaultScreenBitrate = 99999 },
			wantErr: "DEFAULT_SCREEN_BITRATE must be 0 (automatic) or between 100000 bps and MAX_SCREEN_BITRATE"},
		{name: "default screen bitrate above the maximum", mutate: func(c *Config) { c.DefaultScreenBitrate = 3000001 },
			wantErr: "DEFAULT_SCREEN_BITRATE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := Config{
				HTTPAddr: ":8080", MaxParticipants: 5, DefaultVideoQuality: "low",
				DefaultVideoFPS: 15, MaxVideoFPS: 30,
				DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
				MaxCameraQuality: "1080p", DefaultCameraQuality: "360p",
				MaxScreenFPS: 30, MaxScreenBitrate: 3000000,
			}
			test.mutate(&cfg)
			err := cfg.Validate()
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Validate() error = %v, want it to contain %q", err, test.wantErr)
			}
		})
	}
}
