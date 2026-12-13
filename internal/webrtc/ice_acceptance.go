package webrtc

import (
	"time"

	pion "github.com/pion/webrtc/v4"
)

// ICE acceptance waits for when the SFU's agent is the controlling one.
//
// pion/webrtc keeps the controlled role it took answering the browser's first
// offer when the SFU later offers an ICE restart; Chrome answers that restart
// as controlled too, and the role conflict makes the SFU the controlling agent
// on relay calls (Chrome's relay checks carry a tiebreaker of 0) and in about
// half of the direct ones, to the end of the call (third_party/README.md).
// pion's defaults then hold
// nomination for 500 ms (srflx), 1 s (prflx) and 2 s (relay) after a restart
// even when the pair succeeded within milliseconds, which kept each relay
// rotation on the old path for over 2 s and added the same time to the
// freeze of a recovery restart.
//
// With mDNS off the browser's direct candidates appear as srflx or prflx, so
// those are accepted at once. A relay pair waits a little so a direct pair
// whose check is still in flight wins: the controlling agent nominates the
// best pair that has succeeded and does not renominate. The waits count from
// the start of the agent's controlling selector. On a restart the SFU enters
// already controlling that is the agent's Restart, the SFU's offer, so after
// the signaling round trip they have mostly run out already. On the restart
// that makes the SFU controlling the selector starts again at the role
// switch, after the round trip, so a relay pair there waits the full 300 ms.
const (
	iceDirectAcceptanceMinWait = 0
	iceRelayAcceptanceMinWait  = 300 * time.Millisecond
)

func setICEAcceptanceWaits(settingEngine *pion.SettingEngine) {
	settingEngine.SetSrflxAcceptanceMinWait(iceDirectAcceptanceMinWait)
	settingEngine.SetPrflxAcceptanceMinWait(iceDirectAcceptanceMinWait)
	settingEngine.SetRelayAcceptanceMinWait(iceRelayAcceptanceMinWait)
}
