package webrtc

import "testing"

// forgetAsked must keep exactly the asked entries whose packets are still
// missing, across calls, whichever order the missing list comes in.
func TestNackForgetAskedKeepsOnlyMissing(t *testing.T) {
	s := &nackStream{asked: map[uint16]nackAsk{}}
	for sequence := uint16(0); sequence < 511; sequence++ {
		s.asked[sequence] = nackAsk{count: 1}
	}

	var missing []uint16
	for sequence := uint16(510); sequence >= 100; sequence -= 2 {
		missing = append(missing, sequence) // newest first, evens only
	}
	s.forgetAsked(missing)
	if len(s.asked) != len(missing) {
		t.Fatalf("asked holds %d entries after the prune, want %d", len(s.asked), len(missing))
	}
	for _, sequence := range missing {
		if _, ok := s.asked[sequence]; !ok {
			t.Fatalf("asked lost %d, which is still missing", sequence)
		}
	}

	// A later look with fewer missing packets forgets the rest, and an empty
	// missing list empties asked.
	s.forgetAsked(missing[:3])
	if len(s.asked) != 3 {
		t.Fatalf("asked holds %d entries after a smaller look, want 3", len(s.asked))
	}
	s.forgetAsked(nil)
	if len(s.asked) != 0 {
		t.Fatalf("asked holds %d entries with nothing missing, want 0", len(s.asked))
	}
}

func BenchmarkNackForgetAsked(b *testing.B) {
	s := &nackStream{asked: map[uint16]nackAsk{}}
	missing := make([]uint16, 0, nackLogSize)
	for sequence := uint16(0); sequence < nackLogSize; sequence++ {
		missing = append(missing, sequence)
		s.asked[sequence] = nackAsk{count: 1}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.forgetAsked(missing)
	}
}
