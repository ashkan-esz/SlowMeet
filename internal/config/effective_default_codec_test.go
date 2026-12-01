package config

import "testing"

// legacyEffectiveDefaultVideoCodec is the pre-optimization logic, kept as the
// reference for EffectiveDefaultVideoCodec.
func legacyEffectiveDefaultVideoCodec(c Config) string {
	if c.DefaultVideoCodec != "" {
		return c.DefaultVideoCodec
	}
	if allowed := c.EffectiveVideoCodecs(); len(allowed) > 0 {
		return allowed[0]
	}
	return VideoCodecVP8
}

func TestEffectiveDefaultVideoCodecMatchesLegacy(t *testing.T) {
	lists := []struct {
		name   string
		codecs []string
	}{
		{name: "nil", codecs: nil},
		{name: "empty", codecs: []string{}},
		{name: "single", codecs: []string{VideoCodecH264}},
		{name: "single vp8", codecs: []string{VideoCodecVP8}},
		{name: "multiple", codecs: []string{VideoCodecH264, VideoCodecAV1, VideoCodecVP8}},
		{name: "all", codecs: []string{VideoCodecH264, VideoCodecVP8, VideoCodecVP9, VideoCodecAV1}},
		{name: "unknown only", codecs: []string{"theora"}},
		{name: "unknown with vp8", codecs: []string{"theora", VideoCodecVP8}},
		{name: "unknown first", codecs: []string{"theora", VideoCodecVP9}},
	}
	defaults := []string{"", VideoCodecH264, "theora"}
	for _, list := range lists {
		for _, def := range defaults {
			c := Config{VideoCodecs: list.codecs, DefaultVideoCodec: def}
			if got, want := c.EffectiveDefaultVideoCodec(), legacyEffectiveDefaultVideoCodec(c); got != want {
				t.Errorf("%s with default %q: EffectiveDefaultVideoCodec() = %q, want %q", list.name, def, got, want)
			}
		}
	}
}
