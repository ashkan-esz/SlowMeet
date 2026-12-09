package webrtc

import (
	"time"

	pion "github.com/pion/webrtc/v4"
)

// ICE acceptance waits for when the SFU's agent is the controlling one.
//
// pion/webrtc keeps the ICE role it took when the browser's first offer
// arrived (controlled) and does not recompute it when the SFU offers an ICE
// restart, while the browser answers that restart as controlled too. The
// role conflict (RFC 8445 section 7.3.1.1) is resolved by tie-breaker, and
// from then on the SFU is usually the controlling agent: it is the one that
// nominates after every later restart. pion's defaults then hold nomination
// for 500 ms (srflx), 1 s (prflx) and 2 s (relay) after checking starts even
// when the pair succeeded within milliseconds, which kept every relay
// rotation on the old path for more than 2 s and added the same time to the
// freeze of a recovery restart, whose old path is dead.
//
// With mDNS off the browser's direct candidates appear as srflx or prflx, so
// those are accepted at once. A relay pair waits a little so a direct pair
// whose check is still in flight wins: the controlling agent nominates the
// best pair that has succeeded and does not renominate.
const (
	iceDirectAcceptanceMinWait = 0
	iceRelayAcceptanceMinWait  = 300 * time.Millisecond
)

func setICEAcceptanceWaits(settingEngine *pion.SettingEngine) {
	settingEngine.SetSrflxAcceptanceMinWait(iceDirectAcceptanceMinWait)
	settingEngine.SetPrflxAcceptanceMinWait(iceDirectAcceptanceMinWait)
	settingEngine.SetRelayAcceptanceMinWait(iceRelayAcceptanceMinWait)
}
