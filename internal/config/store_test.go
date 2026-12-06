package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStoreSnapshotIsolatesConfigSlices(t *testing.T) {
	constructors := []struct {
		name string
		new  func(Config) (*Store, error)
	}{
		{name: "NewStore", new: func(cfg Config) (*Store, error) { return NewStore(cfg), nil }},
		{name: "LoadStore", new: func(cfg Config) (*Store, error) { return LoadStore(cfg, nil) }},
	}

	for _, constructor := range constructors {
		t.Run(constructor.name, func(t *testing.T) {
			cfg := Config{
				STUNServers:              []string{"stun:one"},
				TURNURLs:                 []string{"turn:one"},
				EnabledConnectionMethods: []string{"direct"},
				TrustedProxyCIDRs:        []string{"10.0.0.0/8"},
			}
			store, err := constructor.new(cfg)
			if err != nil {
				t.Fatalf("create store: %v", err)
			}

			cfg.STUNServers[0] = "stun:mutated"
			cfg.TURNURLs[0] = "turn:mutated"
			cfg.EnabledConnectionMethods[0] = "mutated"
			cfg.TrustedProxyCIDRs[0] = "192.0.2.0/24"

			want := Config{
				STUNServers:              []string{"stun:one"},
				TURNURLs:                 []string{"turn:one"},
				EnabledConnectionMethods: []string{"direct"},
				TrustedProxyCIDRs:        []string{"10.0.0.0/8"},
			}
			snapshot := store.Snapshot()
			if !reflect.DeepEqual(snapshot.STUNServers, want.STUNServers) ||
				!reflect.DeepEqual(snapshot.TURNURLs, want.TURNURLs) ||
				!reflect.DeepEqual(snapshot.EnabledConnectionMethods, want.EnabledConnectionMethods) ||
				!reflect.DeepEqual(snapshot.TrustedProxyCIDRs, want.TrustedProxyCIDRs) {
				t.Fatalf("store retained caller-owned slices: got %+v", snapshot)
			}

			snapshot.STUNServers[0] = "stun:snapshot-mutated"
			snapshot.TURNURLs[0] = "turn:snapshot-mutated"
			snapshot.EnabledConnectionMethods[0] = "snapshot-mutated"
			snapshot.TrustedProxyCIDRs[0] = "198.51.100.0/24"
			if got := store.Snapshot(); !reflect.DeepEqual(got.STUNServers, want.STUNServers) ||
				!reflect.DeepEqual(got.TURNURLs, want.TURNURLs) ||
				!reflect.DeepEqual(got.EnabledConnectionMethods, want.EnabledConnectionMethods) ||
				!reflect.DeepEqual(got.TrustedProxyCIDRs, want.TrustedProxyCIDRs) {
				t.Fatalf("snapshot mutation changed store config: got %+v", got)
			}
		})
	}
}

func TestStoreUpdateValidatesAndHidesAdminPassword(t *testing.T) {
	cfg := Config{AdminPassword: "admin", MaxParticipants: 5, DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
		DefaultVideoQuality: "low", HTTPAddr: ":8080",
		MaxCameraQuality: "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
	store := NewStore(cfg)
	if store.CheckAdminPassword("wrong") || !store.CheckAdminPassword("admin") {
		t.Fatal("admin password validation failed")
	}
	max := 3
	quality := "medium"
	maxQuality := "medium"
	retainChatHistory := true
	if err := store.Update(AdminUpdate{
		MaxParticipants: &max, DefaultVideoQuality: &quality, MaxVideoQuality: &maxQuality,
		RetainChatHistory: &retainChatHistory,
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if got := store.Snapshot(); got.MaxParticipants != 3 || got.DefaultVideoQuality != "medium" ||
		got.MaxVideoQuality != "medium" || !got.RetainChatHistory || got.AdminPassword != "admin" {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
}

func TestUnsetAdminPasswordRejectsEveryCandidate(t *testing.T) {
	store := NewStore(Config{})
	for _, candidate := range []string{"", "unexpected", "admin"} {
		if store.CheckAdminPassword(candidate) {
			t.Fatalf("unset admin password accepted candidate %q", candidate)
		}
	}
}

func TestStorePersistsAdminUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := Config{
		ConfigFile:      path,
		MeetingPassword: "meeting-secret",
		AdminPassword:   "admin-secret",
		MaxParticipants: 5, DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
		DefaultVideoQuality: "low", HTTPAddr: ":8080",
		MaxCameraQuality: "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
	store, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("LoadStore() error = %v", err)
	}
	max := 2
	maxQuality := "medium"
	retainChatHistory := true
	if err := store.Update(AdminUpdate{MaxParticipants: &max, MaxVideoQuality: &maxQuality,
		RetainChatHistory: &retainChatHistory}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	reloaded, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("reload error = %v", err)
	}
	if got := reloaded.Snapshot().MaxParticipants; got != 2 {
		t.Fatalf("reloaded MaxParticipants = %d, want 2", got)
	}
	if got := reloaded.Snapshot().MaxVideoQuality; got != "medium" {
		t.Fatalf("reloaded MaxVideoQuality = %q, want medium", got)
	}
	if !reloaded.Snapshot().RetainChatHistory {
		t.Fatal("reloaded RetainChatHistory = false, want true")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) == "" {
		t.Fatal("persisted config is empty")
	}
	if strings.Contains(string(data), "meeting-secret") || strings.Contains(string(data), "admin-secret") {
		t.Fatal("persisted config contains a secret")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("persisted config mode = %04o, want 0600", got)
	}
}

func TestLoadStoreToleratesUnknownKeysWithWarning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := Config{ConfigFile: path, HTTPAddr: ":8080", MaxParticipants: 5, DefaultVideoFPS: 15,
		MaxVideoFPS: 30, DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
		DefaultVideoQuality: "low",
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
	if err := os.WriteFile(path, []byte(`{"max_paticipants":3,"max_participants":4}`), 0600); err != nil {
		t.Fatalf("write config fixture: %v", err)
	}
	store, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("LoadStore() error = %v", err)
	}
	if got := store.Snapshot().MaxParticipants; got != 4 {
		t.Fatalf("MaxParticipants with typo'd sibling key = %d, want 4", got)
	}
	if keys := unknownJSONKeys([]byte(`{"max_paticipants":3,"max_participants":4}`)); len(keys) != 1 || keys[0] != "max_paticipants" {
		t.Fatalf("unknownJSONKeys() = %v, want [max_paticipants]", keys)
	}
}

func TestEnabledConnectionMethodsDefaultAndPersist(t *testing.T) {
	cfg := Config{HTTPAddr: ":8080", MaxParticipants: 5, DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
		DefaultVideoQuality: "low",
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
	if got := cfg.EffectiveEnabledConnectionMethods(); strings.Join(got, ",") != "direct,turn-udp,turn-tcp,turn-tls,turn-tcp-rotate,turn-tls-rotate" {
		t.Fatalf("default enabled methods = %v", got)
	}

	path := filepath.Join(t.TempDir(), "config.json")
	cfg.ConfigFile = path
	store, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("LoadStore() error = %v", err)
	}
	enabled := []string{"direct", "turn-tls"}
	if err := store.Update(AdminUpdate{EnabledConnectionMethods: &enabled}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	reloaded, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("reload error = %v", err)
	}
	if got := reloaded.Snapshot().EffectiveEnabledConnectionMethods(); strings.Join(got, ",") != "direct,turn-tls" {
		t.Fatalf("reloaded enabled methods = %v", got)
	}
	disabled := []string{}
	if err := reloaded.Update(AdminUpdate{EnabledConnectionMethods: &disabled}); err != nil {
		t.Fatalf("disable all connection methods: %v", err)
	}
	fullyDisabled, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("reload disabled methods: %v", err)
	}
	if got := fullyDisabled.Snapshot().EffectiveEnabledConnectionMethods(); len(got) != 0 {
		t.Fatalf("reloaded disabled methods = %v, want empty", got)
	}
}

func TestEnabledConnectionMethodsRejectUnknownOrDuplicate(t *testing.T) {
	for _, methods := range [][]string{{"unknown"}, {"direct", "direct"}} {
		cfg := Config{HTTPAddr: ":8080", EnabledConnectionMethods: methods}
		if err := cfg.Validate(); err == nil {
			t.Fatalf("Validate() accepted methods %v", methods)
		}
	}
}

func TestStoreUpdateDoesNotMutateWhenPersistenceFails(t *testing.T) {
	path := t.TempDir()
	cfg := Config{
		ConfigFile:          path,
		HTTPAddr:            ":8080",
		MaxParticipants:     5,
		DefaultVideoQuality: "low",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p",
		MaxScreenFPS: 30, MaxScreenBitrate: 3000000,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("baseline configuration rejected: %v", err)
	}
	store := NewStore(cfg)
	max := 2
	if err := store.Update(AdminUpdate{MaxParticipants: &max}); err == nil {
		t.Fatal("Update() unexpectedly succeeded with a directory as config path")
	}
	if got := store.Snapshot().MaxParticipants; got != 5 {
		t.Fatalf("MaxParticipants = %d after failed persistence, want 5", got)
	}
}

func TestLoadStoreMigratesConnectionMethodsToRotatingVariants(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{name: "legacy list gains rotating variants of enabled bases",
			file: `{"enabled_connection_methods":["direct","turn-tcp","turn-tls"]}`,
			want: "direct,turn-tcp,turn-tls,turn-tcp-rotate,turn-tls-rotate"},
		{name: "legacy list without a base gains nothing for it",
			file: `{"enabled_connection_methods":["direct","turn-tls"]}`,
			want: "direct,turn-tls,turn-tls-rotate"},
		{name: "legacy empty list stays empty",
			file: `{"enabled_connection_methods":[]}`,
			want: ""},
		{name: "current file keeps an administrator's disabled rotating methods",
			file: `{"enabled_connection_methods":["direct","turn-tcp","turn-tls"],"connection_methods_version":2}`,
			want: "direct,turn-tcp,turn-tls"},
		{name: "current file keeps an explicit rotating choice",
			file: `{"enabled_connection_methods":["turn-tls-rotate"],"connection_methods_version":2}`,
			want: "turn-tls-rotate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{HTTPAddr: ":8080", MaxParticipants: 5, DefaultVideoFPS: 15, MaxVideoFPS: 30,
				DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
				DefaultVideoQuality: "low",
				MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
			cfg.ConfigFile = filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(cfg.ConfigFile, []byte(tt.file), 0600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			store, err := LoadStore(cfg, nil)
			if err != nil {
				t.Fatalf("LoadStore() error = %v", err)
			}
			if got := strings.Join(store.Snapshot().EffectiveEnabledConnectionMethods(), ","); got != tt.want {
				t.Fatalf("enabled methods = %q, want %q", got, tt.want)
			}
			// The next persist stamps the version, so the migration runs once.
			methods := store.Snapshot().EffectiveEnabledConnectionMethods()
			if err := store.Update(AdminUpdate{EnabledConnectionMethods: &methods}); err != nil {
				t.Fatalf("Update() error = %v", err)
			}
			data, err := os.ReadFile(cfg.ConfigFile)
			if err != nil || !strings.Contains(string(data), `"connection_methods_version": 2`) {
				t.Fatalf("persisted file lacks the version stamp: %s (err %v)", data, err)
			}
		})
	}
}

func TestStorePersistsCameraScreenAndDefaultSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := Config{ConfigFile: path, HTTPAddr: ":8080", MaxParticipants: 5, DefaultVideoFPS: 15,
		MaxVideoFPS: 30, DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
		DefaultVideoQuality: "low",
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
	store, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("LoadStore() error = %v", err)
	}
	maxCamera, defaultCamera := "720p", "480p"
	defaultVideoBitrate, defaultVideoFPS, defaultAudioBitrate := 300000, 24, 48000
	maxScreenFPS, defaultScreenFPS := 20, 10
	maxScreenBitrate, defaultScreenBitrate := 2000000, 900000
	if err := store.Update(AdminUpdate{
		MaxCameraQuality: &maxCamera, DefaultCameraQuality: &defaultCamera,
		DefaultVideoBitrate: &defaultVideoBitrate, DefaultVideoFPS: &defaultVideoFPS,
		DefaultAudioBitrate: &defaultAudioBitrate,
		MaxScreenFPS:        &maxScreenFPS, DefaultScreenFPS: &defaultScreenFPS,
		MaxScreenBitrate: &maxScreenBitrate, DefaultScreenBitrate: &defaultScreenBitrate,
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	reloaded, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("reload error = %v", err)
	}
	got := reloaded.Snapshot()
	if got.MaxCameraQuality != "720p" || got.DefaultCameraQuality != "480p" ||
		got.DefaultVideoBitrate != 300000 || got.DefaultVideoFPS != 24 || got.DefaultAudioBitrate != 48000 ||
		got.MaxScreenFPS != 20 || got.DefaultScreenFPS != 10 ||
		got.MaxScreenBitrate != 2000000 || got.DefaultScreenBitrate != 900000 {
		t.Fatalf("reloaded settings = %+v", got)
	}
	fields := strings.Join(persistedFieldsOverridingEnv(cfg, got), ",")
	if fields != "default_video_fps,default_audio_bitrate,max_camera_quality,default_camera_quality,"+
		"default_video_bitrate,max_screen_fps,default_screen_fps,max_screen_bitrate,default_screen_bitrate" {
		t.Fatalf("fields overriding the environment = %s", fields)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if keys := unknownJSONKeys(data); len(keys) != 0 {
		t.Fatalf("persisted file has keys the loader does not know: %v", keys)
	}

	// Zero is a real value for the automatic defaults, so it has to survive
	// the round trip instead of reading as "not set".
	zero := 0
	if err := reloaded.Update(AdminUpdate{
		DefaultVideoBitrate: &zero, DefaultScreenFPS: &zero, DefaultScreenBitrate: &zero,
	}); err != nil {
		t.Fatalf("Update() to automatic error = %v", err)
	}
	automatic, err := LoadStore(cfg, nil)
	if err != nil {
		t.Fatalf("reload automatic error = %v", err)
	}
	if got := automatic.Snapshot(); got.DefaultVideoBitrate != 0 || got.DefaultScreenFPS != 0 ||
		got.DefaultScreenBitrate != 0 {
		t.Fatalf("automatic defaults after reload = %+v", got)
	}
}

func TestStoreUpdateRejectsDefaultsAboveTheirCeilings(t *testing.T) {
	cfg := Config{HTTPAddr: ":8080", MaxParticipants: 5, DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxAudioBitrate: 64000, MaxVideoBitrate: 500000,
		DefaultVideoQuality: "low",
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p", MaxScreenFPS: 30, MaxScreenBitrate: 3000000}
	number := func(value int) *int { return &value }
	text := func(value string) *string { return &value }
	tests := []struct {
		name    string
		update  AdminUpdate
		wantErr string
	}{
		{name: "maximum camera quality below the default", update: AdminUpdate{MaxCameraQuality: text("240p")},
			wantErr: "DEFAULT_CAMERA_QUALITY must not exceed MAX_CAMERA_QUALITY"},
		{name: "unknown camera quality", update: AdminUpdate{DefaultCameraQuality: text("ultra")},
			wantErr: "DEFAULT_CAMERA_QUALITY must be one of"},
		{name: "default video bitrate above the maximum", update: AdminUpdate{DefaultVideoBitrate: number(600000)},
			wantErr: "DEFAULT_VIDEO_BITRATE"},
		{name: "maximum video bitrate below the default",
			update:  AdminUpdate{DefaultVideoBitrate: number(400000), MaxVideoBitrate: number(300000)},
			wantErr: "DEFAULT_VIDEO_BITRATE"},
		{name: "default video FPS above the maximum", update: AdminUpdate{DefaultVideoFPS: number(31)},
			wantErr: "MAX_VIDEO_FPS must be between DEFAULT_VIDEO_FPS and 60"},
		{name: "default audio bitrate above the maximum", update: AdminUpdate{DefaultAudioBitrate: number(64001)},
			wantErr: "audio bitrates"},
		{name: "default screen FPS above the maximum", update: AdminUpdate{DefaultScreenFPS: number(31)},
			wantErr: "DEFAULT_SCREEN_FPS"},
		{name: "maximum screen FPS of zero", update: AdminUpdate{MaxScreenFPS: number(0)},
			wantErr: "MAX_SCREEN_FPS must be between 1 and 60"},
		{name: "default screen bitrate above the maximum", update: AdminUpdate{DefaultScreenBitrate: number(3000001)},
			wantErr: "DEFAULT_SCREEN_BITRATE"},
		{name: "maximum screen bitrate above 8 Mbps", update: AdminUpdate{MaxScreenBitrate: number(8000001)},
			wantErr: "MAX_SCREEN_BITRATE must be between 100000 and 8000000 bps"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := NewStore(cfg)
			err := store.Update(test.update)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Update() error = %v, want it to contain %q", err, test.wantErr)
			}
			if got := store.Snapshot(); !reflect.DeepEqual(got, cfg) {
				t.Fatalf("rejected update changed the settings: %+v", got)
			}
		})
	}
}
