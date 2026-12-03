package metrics

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// rttEwmaAlpha weights each new reported RTT into the windowed average; a
// lifetime mean becomes meaningless after days of uptime.
const rttEwmaAlpha = 0.1

type Metrics struct {
	peerConnections    atomic.Int64
	connectionFailures atomic.Uint64
	reconnects         atomic.Uint64
	iceRestartsRecover atomic.Uint64
	iceRestartsRotate  atomic.Uint64
	iceRestartsSwitch  atomic.Uint64
	networkSamples     atomic.Uint64
	rttSamples         atomic.Uint64
	// rttEwmaMilli holds math.Float64bits of the windowed RTT average; a
	// plain atomic float would lose updates under concurrent reporters.
	rttEwmaMilli atomic.Uint64
	// rttAverageSeeded reports whether rttEwmaMilli holds an average. A zero
	// average is a real value (a 0 ms sample), so it cannot mark "unseeded".
	rttAverageSeeded atomic.Bool
	// rttMu serializes writers of rttEwmaMilli and rttAverageSeeded.
	rttMu             sync.Mutex
	lastRTTMs         atomic.Int64
	lastPacketLoss10  atomic.Int64
	lastJitterMs      atomic.Int64
	lastVideoKbps     atomic.Int64
	lastAudioKbps     atomic.Int64
	lastNetworkSample atomic.Int64
	hasRTT            atomic.Bool
	hasPacketLoss     atomic.Bool
	hasJitter         atomic.Bool
	hasVideo          atomic.Bool
	hasAudio          atomic.Bool
}

type Snapshot struct {
	PeerConnections    int64
	ConnectionFailures uint64
	Reconnects         uint64
	// ICE restarts requested by browsers, split by why: recovery from a
	// failed path, a planned relay rotation, or a connection-method switch.
	ICERestartsRecovery uint64
	ICERestartsRotate   uint64
	ICERestartsSwitch   uint64
	NetworkSamples      uint64
	HasNetworkSample    bool
	HasRTT              bool
	HasPacketLoss       bool
	HasJitter           bool
	HasVideo            bool
	HasAudio            bool
	LastNetworkSample   int64
	// AverageRTTMs is an exponentially weighted window over reported RTT
	// samples, not a lifetime mean.
	AverageRTTMs     float64
	LastRTTMs        int64
	LastPacketLoss10 int64
	LastJitterMs     int64
	LastVideoKbps    int64
	LastAudioKbps    int64
}

func (m *Metrics) PeerJoined() {
	m.peerConnections.Add(1)
}

func (m *Metrics) PeerLeft() {
	m.peerConnections.Add(-1)
}

func (m *Metrics) ConnectionFailed() {
	m.connectionFailures.Add(1)
}

func (m *Metrics) Reconnected() {
	m.reconnects.Add(1)
}

// ICERestartRequested counts one accepted browser ice_restart request by its
// reason ("" is recovery; see signaling.ICERestartReason*).
func (m *Metrics) ICERestartRequested(reason string) {
	switch reason {
	case "rotate":
		m.iceRestartsRotate.Add(1)
	case "switch":
		m.iceRestartsSwitch.Add(1)
	default:
		m.iceRestartsRecover.Add(1)
	}
}

func (m *Metrics) ObserveNetwork(rttMs, packetLoss10, jitterMs, videoKbps, audioKbps int) {
	observed := false
	if rttMs >= 0 {
		m.recordRTT(float64(rttMs))
		m.lastRTTMs.Store(int64(rttMs))
		m.rttSamples.Add(1)
		if !m.hasRTT.Load() {
			m.hasRTT.Store(true)
		}
		observed = true
	}
	if packetLoss10 >= 0 {
		m.lastPacketLoss10.Store(int64(packetLoss10))
		if !m.hasPacketLoss.Load() {
			m.hasPacketLoss.Store(true)
		}
		observed = true
	}
	if jitterMs >= 0 {
		m.lastJitterMs.Store(int64(jitterMs))
		if !m.hasJitter.Load() {
			m.hasJitter.Store(true)
		}
		observed = true
	}
	if videoKbps >= 0 {
		m.lastVideoKbps.Store(int64(videoKbps))
		if !m.hasVideo.Load() {
			m.hasVideo.Store(true)
		}
		observed = true
	}
	if audioKbps >= 0 {
		m.lastAudioKbps.Store(int64(audioKbps))
		if !m.hasAudio.Load() {
			m.hasAudio.Store(true)
		}
		observed = true
	}
	if observed {
		m.networkSamples.Add(1)
		m.lastNetworkSample.Store(time.Now().Unix())
	}
}

// recordRTT folds one reported RTT into the exponentially weighted window.
// The seeded check and the average update share one critical section, so a
// concurrent first sample cannot see "unseeded" and overwrite the average
// that another reporter just wrote. Readers load the average before the flag
// in Snapshot's order of publication: the value is stored before the flag.
func (m *Metrics) recordRTT(rttMs float64) {
	m.rttMu.Lock()
	defer m.rttMu.Unlock()
	next := rttMs
	if m.rttAverageSeeded.Load() {
		next = math.Float64frombits(m.rttEwmaMilli.Load())*(1-rttEwmaAlpha) + rttMs*rttEwmaAlpha
	}
	m.rttEwmaMilli.Store(math.Float64bits(next))
	m.rttAverageSeeded.Store(true)
}

func (m *Metrics) Snapshot() Snapshot {
	snapshot := Snapshot{
		PeerConnections:     m.peerConnections.Load(),
		ConnectionFailures:  m.connectionFailures.Load(),
		Reconnects:          m.reconnects.Load(),
		ICERestartsRecovery: m.iceRestartsRecover.Load(),
		ICERestartsRotate:   m.iceRestartsRotate.Load(),
		ICERestartsSwitch:   m.iceRestartsSwitch.Load(),
		NetworkSamples:      m.networkSamples.Load(),
		LastRTTMs:           m.lastRTTMs.Load(),
		LastPacketLoss10:    m.lastPacketLoss10.Load(),
		LastJitterMs:        m.lastJitterMs.Load(),
		LastVideoKbps:       m.lastVideoKbps.Load(),
		LastAudioKbps:       m.lastAudioKbps.Load(),
		LastNetworkSample:   m.lastNetworkSample.Load(),
		HasRTT:              m.hasRTT.Load(),
		HasPacketLoss:       m.hasPacketLoss.Load(),
		HasJitter:           m.hasJitter.Load(),
		HasVideo:            m.hasVideo.Load(),
		HasAudio:            m.hasAudio.Load(),
	}
	snapshot.HasNetworkSample = snapshot.NetworkSamples > 0
	if m.rttAverageSeeded.Load() {
		snapshot.AverageRTTMs = math.Float64frombits(m.rttEwmaMilli.Load())
	}
	return snapshot
}
