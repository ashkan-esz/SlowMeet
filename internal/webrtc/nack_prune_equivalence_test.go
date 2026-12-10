package webrtc

import (
	"math/rand"
	"reflect"
	"testing"
	"time"

	"github.com/pion/rtcp"
)

// containsSequence is the linear scan that request used to prune the packets
// it asked for, before the log answered that question in place. It is kept
// here only as the reference for TestNackAskedPruneMatchesLinearScan.
func containsSequence(sequences []uint16, sequence uint16) bool {
	for _, candidate := range sequences {
		if candidate == sequence {
			return true
		}
	}
	return false
}

// oldPruneAsked is the pruning request made before it checked the log in
// place: each asked packet that is no longer missing is forgotten.
func oldPruneAsked(asked map[uint16]nackAsk, missing []uint16) {
	for sequence := range asked {
		if !containsSequence(missing, sequence) {
			delete(asked, sequence)
		}
	}
}

// TestNackAskedPruneMatchesLinearScan drives one stream's log with seeded
// arrivals, losses, late arrivals and sequence jumps, and after each step
// requires the asked map and the requests of request to match a model that
// prunes with the linear scan. Every missing packet is asked for at each
// step (no limit, and every retry time has passed), so the model is exact.
func TestNackAskedPruneMatchesLinearScan(t *testing.T) {
	const steps = 1000
	for seed := int64(1); seed <= 3; seed++ {
		rng := rand.New(rand.NewSource(seed))
		stream := &nackStream{asked: map[uint16]nackAsk{}}
		model := map[uint16]nackAsk{}
		scratch := make([]uint16, nackLogSize)
		modelScratch := make([]uint16, nackLogSize)
		now := time.Unix(1000, 0)
		for step := 0; step < steps; step++ {
			switch op := rng.Intn(100); {
			case op < 55:
				if !stream.log.started {
					stream.log.add(uint16(rng.Intn(1 << 16)))
					break
				}
				next := stream.log.end + 1
				switch lose := rng.Intn(100); {
				case lose < 5:
					next += uint16(1 + rng.Intn(2))
				case lose < 6:
					next += uint16(1 + rng.Intn(3000))
				}
				stream.log.add(next)
			case op < 70:
				if stream.log.started {
					stream.log.addLate(stream.log.end - uint16(rng.Intn(600)))
				}
			}

			// The reference: the linear-scan pruning, then every missing
			// packet is asked for and its count goes up by one.
			logCopy := stream.log
			missing := append([]uint16(nil), logCopy.missing(modelScratch)...)
			oldPruneAsked(model, missing)
			for _, sequence := range missing {
				ask := model[sequence]
				ask.count++
				model[sequence] = ask
			}

			now = now.Add(time.Millisecond)
			farFuture := now.Add(time.Hour)
			got := stream.request(1, 2, 0, scratch, now, farFuture, farFuture, 0)

			wantCounts := make(map[uint16]uint16, len(model))
			for sequence, ask := range model {
				wantCounts[sequence] = ask.count
			}
			gotCounts := make(map[uint16]uint16, len(stream.asked))
			for sequence, ask := range stream.asked {
				gotCounts[sequence] = ask.count
			}
			if !reflect.DeepEqual(gotCounts, wantCounts) {
				t.Fatalf("seed %d step %d: asked counts = %v, want %v", seed, step, gotCounts, wantCounts)
			}
			if len(missing) == 0 {
				if got != nil {
					t.Fatalf("seed %d step %d: request = %v, want none", seed, step, got)
				}
				continue
			}
			if got == nil || !reflect.DeepEqual(got.Nacks, rtcp.NackPairsFromSequenceNumbers(missing)) {
				t.Fatalf("seed %d step %d: request covers %v, want %v", seed, step, got, missing)
			}
		}
	}
}
