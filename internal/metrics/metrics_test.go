package metrics

import (
	"math"
	"testing"

	"github.com/pion/rtcp"
)

// A 0 ms first sample is a real average. The next sample must blend with it
// (0*0.9 + 100*0.1 = 10), not restart the average at 100.
func TestRTTAverageTreatsZeroAsRealAverage(t *testing.T) {
	var metrics Metrics
	metrics.ObserveNetwork(0, 0, 0, 0, 0)
	if got := metrics.Snapshot().AverageRTTMs; got != 0 {
		t.Fatalf("average after 0 ms sample = %v, want 0", got)
	}
	metrics.ObserveNetwork(100, 0, 0, 0, 0)
	if got := metrics.Snapshot().AverageRTTMs; math.Abs(got-10) > 1e-9 {
		t.Fatalf("average after 0 then 100 ms = %v, want 10 (blended, not restarted)", got)
	}
}

func TestSnapshotAggregatesNetworkObservations(t *testing.T) {
	var metrics Metrics
	if snapshot := metrics.Snapshot(); snapshot.HasNetworkSample {
		t.Fatal("empty metrics should not report a network sample")
	}
	metrics.PeerJoined()
	metrics.ObserveNetwork(120, 15, 8, 240, 32)
	metrics.ObserveNetwork(180, 25, 12, 300, 40)
	metrics.Reconnected()
	metrics.ConnectionFailed()

	snapshot := metrics.Snapshot()
	if snapshot.PeerConnections != 1 || snapshot.Reconnects != 1 || snapshot.ConnectionFailures != 1 {
		t.Fatalf("unexpected counters: %+v", snapshot)
	}
	// The RTT average is an EWMA: the first sample seeds it, the second is
	// folded in with alpha 0.1 (120*0.9 + 180*0.1 = 126), so a long-lived
	// process tracks recent conditions instead of a lifetime mean.
	if snapshot.NetworkSamples != 2 || !snapshot.HasNetworkSample || snapshot.LastNetworkSample <= 0 || snapshot.AverageRTTMs != 126 {
		t.Fatalf("unexpected network aggregate: %+v", snapshot)
	}
	if snapshot.LastRTTMs != 180 || snapshot.LastPacketLoss10 != 25 ||
		snapshot.LastJitterMs != 12 || snapshot.LastVideoKbps != 300 ||
		snapshot.LastAudioKbps != 40 {
		t.Fatalf("unexpected latest network values: %+v", snapshot)
	}
	metrics.PeerLeft()
	if got := metrics.Snapshot().PeerConnections; got != 0 {
		t.Fatalf("peer connections after leave = %d, want 0", got)
	}
}

func TestMissingNetworkValuesDoNotCreateSamplesOrDefaults(t *testing.T) {
	var metrics Metrics
	metrics.ObserveNetwork(-1, -1, -1, -1, -1)
	if snapshot := metrics.Snapshot(); snapshot.HasNetworkSample || snapshot.LastNetworkSample != 0 {
		t.Fatal("an observation with no measured values should not create a sample")
	}

	metrics.ObserveNetwork(84, -1, -1, -1, -1)
	snapshot := metrics.Snapshot()
	if snapshot.NetworkSamples != 1 || snapshot.LastNetworkSample <= 0 || !snapshot.HasRTT || snapshot.HasPacketLoss ||
		snapshot.HasJitter || snapshot.HasVideo || snapshot.HasAudio {
		t.Fatalf("missing metric fields were reported as available: %+v", snapshot)
	}
	if snapshot.LastRTTMs != 84 || snapshot.LastPacketLoss10 != 0 || snapshot.LastVideoKbps != 0 {
		t.Fatalf("missing metric fields received invented values: %+v", snapshot)
	}
}

func TestICERestartRequestsAreCountedByReason(t *testing.T) {
	var m Metrics
	for _, reason := range []string{"", "", "rotate", "rotate", "rotate", "switch", "unknown"} {
		m.ICERestartRequested(reason)
	}
	snapshot := m.Snapshot()
	if snapshot.ICERestartsRecovery != 3 || snapshot.ICERestartsRotate != 3 || snapshot.ICERestartsSwitch != 1 {
		t.Fatalf("restart counts = recovery %d, rotate %d, switch %d; want 3, 3, 1",
			snapshot.ICERestartsRecovery, snapshot.ICERestartsRotate, snapshot.ICERestartsSwitch)
	}
}

func TestRTCPRelayCountsForwardedPacketsByType(t *testing.T) {
	var relayed RTCPRelay
	relayed.Observe([]rtcp.Packet{&rtcp.ReceiverReport{}, &rtcp.TransportLayerCC{}})
	relayed.Observe([]rtcp.Packet{&rtcp.ReceiverReport{}, &rtcp.PictureLossIndication{}})
	relayed.Observe([]rtcp.Packet{&rtcp.TransportLayerNack{}, &rtcp.FullIntraRequest{}})
	relayed.Observe([]rtcp.Packet{&rtcp.ReceiverEstimatedMaximumBitrate{}, &rtcp.SenderReport{}, &rtcp.SourceDescription{}})
	relayed.Observe(nil)
	relayed.ReadErrors.Add(2)
	got := relayed.Snapshot()
	want := RTCPRelaySnapshot{Batches: 5, PLI: 1, FIR: 1, NACK: 1, ReceiverReport: 2, SenderReport: 1,
		TransportCC: 1, REMB: 1, Other: 1, ReportOnlyBatches: 3, ReadErrors: 2}
	if got != want {
		t.Fatalf("snapshot = %+v, want %+v", got, want)
	}
}
