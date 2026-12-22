package webrtc

import (
	"time"

	pion "github.com/pion/webrtc/v4"
)

// ICE liveness timings of the SFU's agent.
//
// The keepalive is the check the agent sends on its selected pair. pion's
// default is 2 s; the patched agent treats a pair as stale once it has
// answered nothing for two keepalives, and only then moves the downlink to
// another pair (third_party/README.md, changes 2 and 3). At 1 s a dead path is
// noticed sooner (the downlink was on the relay after 2.3 s instead of 3.9 s
// in make test-controlling-failover-e2e), for one more STUN request and answer every 2 s per
// participant.
//
// The other two are pion's defaults, which SetICETimeouts cannot leave out:
// disconnected after 5 s without anything received, failed 25 s after that.
const (
	iceDisconnectedTimeout = 5 * time.Second
	iceFailedTimeout       = 25 * time.Second
	iceKeepaliveInterval   = time.Second
)

func setICETimeouts(settingEngine *pion.SettingEngine) {
	settingEngine.SetICETimeouts(iceDisconnectedTimeout, iceFailedTimeout, iceKeepaliveInterval)
}
