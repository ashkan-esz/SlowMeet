package config

import "testing"

// Seconds values near the int64 nanosecond limit must be rejected, not wrapped
// into an in-range Duration that Validate accepts.
func TestLoadFromEnvRejectsSecondsThatOverflowDuration(t *testing.T) {
	cases := map[string]string{
		"TURN_CREDENTIAL_TTL_SECONDS": "18446744134",
		"TURN_TCP_ROTATE_SECONDS":     "18446744134",
		"RECONNECT_TIMEOUT_SECONDS":   "18446744074",
	}
	for key, value := range cases {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := LoadFromEnv(); err == nil {
				t.Fatalf("%s=%s was accepted; want a range error", key, value)
			}
		})
	}
}

func TestSecondsDurationSaturatesInsteadOfWrapping(t *testing.T) {
	if got := secondsDuration(60); got.Seconds() != 60 {
		t.Fatalf("secondsDuration(60) = %v, want 60s", got)
	}
	if got := secondsDuration(18446744134); got <= 0 {
		t.Fatalf("secondsDuration(18446744134) = %v, want a saturated positive duration", got)
	}
	if got := secondsDuration(-18446744134); got >= 0 {
		t.Fatalf("secondsDuration(-18446744134) = %v, want a saturated negative duration", got)
	}
}
