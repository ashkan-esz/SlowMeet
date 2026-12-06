package config

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
)

// Store publishes the active configuration through an atomic pointer so the
// hot read path (every join, chat message, and HTTP request) never waits on
// the update path, which serializes admin changes and disk persistence.
type Store struct {
	updateMu sync.Mutex
	cfg      atomic.Pointer[Config]
	path     string
}

func NewStore(cfg Config) *Store {
	store := &Store{path: cfg.ConfigFile}
	initial := cloneConfig(cfg)
	store.cfg.Store(&initial)
	return store
}

// LoadStore reads the persisted admin settings on top of the env-backed
// configuration. The logger is injected so the unknown-key warning follows
// the application's JSON handler instead of the slog default.
func LoadStore(cfg Config, logger *slog.Logger) (*Store, error) {
	if logger == nil {
		logger = slog.Default()
	}
	store := &Store{path: cfg.ConfigFile}
	initial := cloneConfig(cfg)
	store.cfg.Store(&initial)
	if store.path == "" {
		return store, nil
	}
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	var update AdminUpdate
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&update); err != nil {
		var lenient AdminUpdate
		if lenientErr := json.Unmarshal(data, &lenient); lenientErr != nil {
			return nil, err
		}
		// A typo'd key would otherwise be silently dropped by the next admin
		// update that persists the file. Load the known subset, but say so.
		logger.Warn("config_persistence_unknown_keys",
			"file", store.path,
			"unknown_keys", unknownJSONKeys(data),
			"decode_error", err.Error())
		update = lenient
	}
	migrateConnectionMethods(&update)
	if err := store.apply(update); err != nil {
		return nil, err
	}
	// Persisted values win over the environment on every start. Only report
	// which fields that changed, never their values (passwords included).
	if fields := persistedFieldsOverridingEnv(cfg, store.Snapshot()); len(fields) > 0 {
		logger.Info("persisted_settings_override_env",
			"file", store.path,
			"fields", fields)
	}
	return store, nil
}

// persistedFieldsOverridingEnv names the admin-managed fields whose effective
// value after loading the persisted file differs from the environment value.
func persistedFieldsOverridingEnv(env, persisted Config) []string {
	var fields []string
	check := func(name string, differs bool) {
		if differs {
			fields = append(fields, name)
		}
	}
	check("max_participants", env.MaxParticipants != persisted.MaxParticipants)
	check("default_video_quality", env.DefaultVideoQuality != persisted.DefaultVideoQuality)
	check("max_video_quality", env.EffectiveMaxVideoQuality() != persisted.EffectiveMaxVideoQuality())
	check("max_video_bitrate", env.MaxVideoBitrate != persisted.MaxVideoBitrate)
	check("max_video_fps", env.MaxVideoFPS != persisted.MaxVideoFPS)
	check("max_audio_bitrate", env.MaxAudioBitrate != persisted.MaxAudioBitrate)
	check("default_video_fps", env.DefaultVideoFPS != persisted.DefaultVideoFPS)
	check("default_audio_bitrate", env.DefaultAudioBitrate != persisted.DefaultAudioBitrate)
	check("max_camera_quality", env.MaxCameraQuality != persisted.MaxCameraQuality)
	check("default_camera_quality", env.DefaultCameraQuality != persisted.DefaultCameraQuality)
	check("default_video_bitrate", env.DefaultVideoBitrate != persisted.DefaultVideoBitrate)
	check("max_screen_fps", env.MaxScreenFPS != persisted.MaxScreenFPS)
	check("default_screen_fps", env.DefaultScreenFPS != persisted.DefaultScreenFPS)
	check("max_screen_bitrate", env.MaxScreenBitrate != persisted.MaxScreenBitrate)
	check("default_screen_bitrate", env.DefaultScreenBitrate != persisted.DefaultScreenBitrate)
	check("screen_share_enabled", env.EnableScreenShare != persisted.EnableScreenShare)
	check("retain_chat_history", env.RetainChatHistory != persisted.RetainChatHistory)
	check("enabled_connection_methods",
		!slices.Equal(env.EffectiveEnabledConnectionMethods(), persisted.EffectiveEnabledConnectionMethods()))
	check("video_codecs", !slices.Equal(env.EffectiveVideoCodecs(), persisted.EffectiveVideoCodecs()))
	check("default_video_codec", env.EffectiveDefaultVideoCodec() != persisted.EffectiveDefaultVideoCodec())
	return fields
}

// unknownJSONKeys lists the top-level keys in a persisted config that are not
// part of AdminUpdate, so operators can spot typos.
func unknownJSONKeys(data []byte) []string {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	known := map[string]struct{}{
		"max_participants":           {},
		"default_video_quality":      {},
		"max_video_quality":          {},
		"max_video_bitrate":          {},
		"max_video_fps":              {},
		"max_audio_bitrate":          {},
		"default_video_fps":          {},
		"default_audio_bitrate":      {},
		"max_camera_quality":         {},
		"default_camera_quality":     {},
		"default_video_bitrate":      {},
		"max_screen_fps":             {},
		"default_screen_fps":         {},
		"max_screen_bitrate":         {},
		"default_screen_bitrate":     {},
		"screen_share_enabled":       {},
		"retain_chat_history":        {},
		"enabled_connection_methods": {},
		"video_codecs":               {},
		"default_video_codec":        {},
		"connection_methods_version": {},
	}
	var unknown []string
	for key := range raw {
		if _, ok := known[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	return unknown
}

func (s *Store) Snapshot() Config {
	return cloneConfig(*s.cfg.Load())
}

// Current returns the live config. Callers must not modify it or any slice/map it contains.
func (s *Store) Current() *Config {
	return s.cfg.Load()
}

func (s *Store) CheckAdminPassword(candidate string) bool {
	return s.Current().checkAdminPassword(candidate)
}

// Persists reports whether Update writes changes to disk. A store built
// without a config file, or after its file failed to load, keeps changes in
// memory only.
func (s *Store) Persists() bool {
	return s.path != ""
}

func (c Config) checkAdminPassword(candidate string) bool {
	// An unset admin password disables the admin surface; callers reject that
	// before checking, and no candidate (not even an empty one) may match.
	if c.AdminPassword == "" {
		return false
	}
	// Digest comparison keeps the check constant-time without leaking the
	// configured password's length through an early size test.
	return subtle.ConstantTimeCompare(digest(candidate), digest(c.AdminPassword)) == 1
}

type AdminUpdate struct {
	MaxParticipants          *int      `json:"max_participants"`
	DefaultVideoQuality      *string   `json:"default_video_quality"`
	MaxVideoQuality          *string   `json:"max_video_quality"`
	MaxVideoBitrate          *int      `json:"max_video_bitrate"`
	MaxVideoFPS              *int      `json:"max_video_fps"`
	MaxAudioBitrate          *int      `json:"max_audio_bitrate"`
	DefaultVideoFPS          *int      `json:"default_video_fps"`
	DefaultAudioBitrate      *int      `json:"default_audio_bitrate"`
	MaxCameraQuality         *string   `json:"max_camera_quality"`
	DefaultCameraQuality     *string   `json:"default_camera_quality"`
	DefaultVideoBitrate      *int      `json:"default_video_bitrate"`
	MaxScreenFPS             *int      `json:"max_screen_fps"`
	DefaultScreenFPS         *int      `json:"default_screen_fps"`
	MaxScreenBitrate         *int      `json:"max_screen_bitrate"`
	DefaultScreenBitrate     *int      `json:"default_screen_bitrate"`
	ScreenShare              *bool     `json:"screen_share_enabled"`
	RetainChatHistory        *bool     `json:"retain_chat_history"`
	EnabledConnectionMethods *[]string `json:"enabled_connection_methods"`
	VideoCodecs              *[]string `json:"video_codecs"`
	DefaultVideoCodec        *string   `json:"default_video_codec"`
	// ConnectionMethodsVersion marks which connection-method ids a persisted
	// file knows about; see migrateConnectionMethods. Ignored on admin updates.
	ConnectionMethodsVersion *int `json:"connection_methods_version,omitempty"`
}

// connectionMethodsVersion 2 added the rotating TURN methods.
const connectionMethodsVersion = 2

// migrateConnectionMethods upgrades a list persisted before the rotating TURN
// methods existed: that file could not have disabled them, so each one follows
// its base method instead of silently starting out administrator-disabled.
func migrateConnectionMethods(update *AdminUpdate) {
	if update.EnabledConnectionMethods == nil ||
		(update.ConnectionMethodsVersion != nil && *update.ConnectionMethodsVersion >= connectionMethodsVersion) {
		return
	}
	methods := append([]string(nil), *update.EnabledConnectionMethods...)
	for _, rotating := range []string{"turn-tcp-rotate", "turn-tls-rotate"} {
		if !slices.Contains(methods, rotating) && slices.Contains(methods, RotatingConnectionMethodBase(rotating)) {
			methods = append(methods, rotating)
		}
	}
	update.EnabledConnectionMethods = &methods
}

// Update applies an admin change. The configuration is computed and persisted
// before the atomic publish, so a failed persist leaves the old settings
// active; concurrent updates serialize without blocking Snapshot readers on
// disk I/O.
func (s *Store) Update(update AdminUpdate) error {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	next, err := updatedConfig(*s.cfg.Load(), update)
	if err != nil {
		return err
	}
	if err := persist(next, s.path); err != nil {
		return err
	}
	s.cfg.Store(&next)
	return nil
}

func (s *Store) apply(update AdminUpdate) error {
	next, err := updatedConfig(*s.cfg.Load(), update)
	if err != nil {
		return err
	}
	s.cfg.Store(&next)
	return nil
}

func updatedConfig(current Config, update AdminUpdate) (Config, error) {
	next := cloneConfig(current)
	if update.MaxParticipants != nil {
		next.MaxParticipants = *update.MaxParticipants
	}
	if update.DefaultVideoQuality != nil {
		next.DefaultVideoQuality = *update.DefaultVideoQuality
	}
	if update.MaxVideoQuality != nil {
		next.MaxVideoQuality = *update.MaxVideoQuality
	}
	if update.MaxVideoBitrate != nil {
		next.MaxVideoBitrate = *update.MaxVideoBitrate
	}
	if update.MaxVideoFPS != nil {
		next.MaxVideoFPS = *update.MaxVideoFPS
	}
	if update.MaxAudioBitrate != nil {
		next.MaxAudioBitrate = *update.MaxAudioBitrate
	}
	if update.DefaultVideoFPS != nil {
		next.DefaultVideoFPS = *update.DefaultVideoFPS
	}
	if update.DefaultAudioBitrate != nil {
		next.DefaultAudioBitrate = *update.DefaultAudioBitrate
	}
	if update.MaxCameraQuality != nil {
		next.MaxCameraQuality = *update.MaxCameraQuality
	}
	if update.DefaultCameraQuality != nil {
		next.DefaultCameraQuality = *update.DefaultCameraQuality
	}
	if update.DefaultVideoBitrate != nil {
		next.DefaultVideoBitrate = *update.DefaultVideoBitrate
	}
	if update.MaxScreenFPS != nil {
		next.MaxScreenFPS = *update.MaxScreenFPS
	}
	if update.DefaultScreenFPS != nil {
		next.DefaultScreenFPS = *update.DefaultScreenFPS
	}
	if update.MaxScreenBitrate != nil {
		next.MaxScreenBitrate = *update.MaxScreenBitrate
	}
	if update.DefaultScreenBitrate != nil {
		next.DefaultScreenBitrate = *update.DefaultScreenBitrate
	}
	if update.ScreenShare != nil {
		next.EnableScreenShare = *update.ScreenShare
	}
	if update.RetainChatHistory != nil {
		next.RetainChatHistory = *update.RetainChatHistory
	}
	if update.EnabledConnectionMethods != nil {
		next.EnabledConnectionMethods = make([]string, len(*update.EnabledConnectionMethods))
		copy(next.EnabledConnectionMethods, *update.EnabledConnectionMethods)
	}
	if update.VideoCodecs != nil {
		next.VideoCodecs = make([]string, len(*update.VideoCodecs))
		copy(next.VideoCodecs, *update.VideoCodecs)
	}
	if update.DefaultVideoCodec != nil {
		next.DefaultVideoCodec = *update.DefaultVideoCodec
	}
	if err := next.Validate(); err != nil {
		return Config{}, err
	}
	return next, nil
}

func persist(cfg Config, path string) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(AdminUpdate{
		MaxParticipants:          intPointer(cfg.MaxParticipants),
		DefaultVideoQuality:      stringPointer(cfg.DefaultVideoQuality),
		MaxVideoQuality:          stringPointer(cfg.EffectiveMaxVideoQuality()),
		MaxVideoBitrate:          intPointer(cfg.MaxVideoBitrate),
		MaxVideoFPS:              intPointer(cfg.MaxVideoFPS),
		MaxAudioBitrate:          intPointer(cfg.MaxAudioBitrate),
		DefaultVideoFPS:          intPointer(cfg.DefaultVideoFPS),
		DefaultAudioBitrate:      intPointer(cfg.DefaultAudioBitrate),
		MaxCameraQuality:         stringPointer(cfg.MaxCameraQuality),
		DefaultCameraQuality:     stringPointer(cfg.DefaultCameraQuality),
		DefaultVideoBitrate:      intPointer(cfg.DefaultVideoBitrate),
		MaxScreenFPS:             intPointer(cfg.MaxScreenFPS),
		DefaultScreenFPS:         intPointer(cfg.DefaultScreenFPS),
		MaxScreenBitrate:         intPointer(cfg.MaxScreenBitrate),
		DefaultScreenBitrate:     intPointer(cfg.DefaultScreenBitrate),
		ScreenShare:              boolPointer(cfg.EnableScreenShare),
		RetainChatHistory:        boolPointer(cfg.RetainChatHistory),
		EnabledConnectionMethods: stringSlicePointer(cfg.EffectiveEnabledConnectionMethods()),
		VideoCodecs:              stringSlicePointer(cfg.EffectiveVideoCodecs()),
		DefaultVideoCodec:        stringPointer(cfg.EffectiveDefaultVideoCodec()),
		ConnectionMethodsVersion: intPointer(connectionMethodsVersion),
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".slowmeet-config-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	// Flush the file (and best-effort the directory) so a crash cannot leave
	// the persisted settings empty or absent after a successful rename.
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func intPointer(value int) *int { return &value }

func stringPointer(value string) *string { return &value }

func boolPointer(value bool) *bool { return &value }

func stringSlicePointer(value []string) *[]string { return &value }
