package media

import (
	"runtime"
	"sync"
	"testing"
)

// peerTestSlots bounds how many tests with real peer connections run at once.
// Each one runs ICE, DTLS, SRTP and paced RTP under the race detector; with
// one test per CPU (the -parallel default) they starve each other's timers
// and deadlines on a small machine, so only half the CPUs' worth run together.
// It is sized on first use because -cpu sets GOMAXPROCS after package init.
var peerTestSlots = sync.OnceValue(func() chan struct{} {
	return make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))
})

// parallelPeerTest marks a test with real peer connections as parallel and
// waits for a free slot before it builds any peers.
func parallelPeerTest(t *testing.T) {
	t.Helper()
	t.Parallel()
	slots := peerTestSlots()
	slots <- struct{}{}
	t.Cleanup(func() { <-slots })
}
