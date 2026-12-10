package media

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"SlowMeet/internal/metrics"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
)

// scriptedRTCPReader returns one scripted read per call: a datagram, or an
// error. Once the script is used up it returns io.EOF, as a closed sender
// does.
type scriptedRTCPReader struct {
	reads []scriptedRTCPRead
	calls int
}

type scriptedRTCPRead struct {
	data []byte
	err  error
}

func (r *scriptedRTCPReader) Read(buf []byte) (int, interceptor.Attributes, error) {
	r.calls++
	if len(r.reads) == 0 {
		return 0, nil, io.EOF
	}
	next := r.reads[0]
	r.reads = r.reads[1:]
	if next.err != nil {
		return 0, nil, next.err
	}
	return copy(buf, next.data), nil, nil
}

// runRelayRTCP runs relayRTCP over reader until it returns, failing the test
// if it does not.
func runRelayRTCP(t *testing.T, reader rtcpBatchReader) *metrics.RTCPRelay {
	t.Helper()
	route := &atomic.Pointer[feedbackRoute]{}
	route.Store(&feedbackRoute{ssrc: 1234})
	relayed := new(metrics.RTCPRelay)
	done := make(chan struct{})
	go func() {
		defer close(done)
		relayRTCP(reader, route, relayed)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("relayRTCP did not return")
	}
	return relayed
}

func receiverReportDatagram(t *testing.T) []byte {
	t.Helper()
	raw, err := rtcp.Marshal([]rtcp.Packet{&rtcp.ReceiverReport{SSRC: 10}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A batch that does not parse is skipped and the sender's later RTCP is still
// read, until the sender closes, however the closure is wrapped. The relay
// used to return on the first bad batch, which ended NACK answers,
// keyframe-request relay and transport-cc metering for the sender for good.
func TestRelayRTCPSkipsBadBatchesUntilSenderCloses(t *testing.T) {
	t.Parallel()
	report := receiverReportDatagram(t)
	// Version 0: rtcp.Unmarshal rejects it.
	unparseable := []byte{0x00, 201, 0, 1, 0, 0, 0, 10}
	if _, err := rtcp.Unmarshal(unparseable); err == nil {
		t.Fatal("test datagram parses; want one rtcp.Unmarshal rejects")
	}
	for _, closed := range []error{
		io.EOF,
		io.ErrClosedPipe,
		net.ErrClosed,
		fmt.Errorf("srtcp stream: %w", io.EOF),
		&net.OpError{Op: "read", Net: "udp", Err: net.ErrClosed},
	} {
		t.Run(closed.Error(), func(t *testing.T) {
			t.Parallel()
			reader := &scriptedRTCPReader{reads: []scriptedRTCPRead{
				{data: report},
				{data: unparseable},
				// An interceptor's own parse error for a batch.
				{err: errors.New("interceptor: bad batch")},
				{data: report},
				{err: closed},
				{data: report},
			}}
			relayed := runRelayRTCP(t, reader)
			if got := relayed.Batches.Load(); got != 2 {
				t.Fatalf("relayed %d batches, want both reports around the bad batches", got)
			}
			if got := relayed.ReadErrors.Load(); got != 2 {
				t.Fatalf("counted %d read errors, want the 2 bad batches", got)
			}
			if reader.calls != 5 {
				t.Fatalf("read %d times, want the relay to stop at %v (5 reads)", reader.calls, closed)
			}
		})
	}
}

// An error that comes back on every read stops the relay after the cap
// instead of spinning for the life of the sender; a good batch resets the
// count.
func TestRelayRTCPCapsConsecutiveReadErrors(t *testing.T) {
	t.Parallel()
	failure := errors.New("persistent failure")
	failures := func(n int) []scriptedRTCPRead {
		reads := make([]scriptedRTCPRead, n)
		for i := range reads {
			reads[i].err = failure
		}
		return reads
	}
	report := receiverReportDatagram(t)
	for _, tc := range []struct {
		name       string
		reads      []scriptedRTCPRead
		wantCalls  int
		wantErrors uint64
	}{
		{
			name:       "stops at the cap",
			reads:      failures(rtcpRelayMaxConsecutiveReadErrors + 5),
			wantCalls:  rtcpRelayMaxConsecutiveReadErrors,
			wantErrors: rtcpRelayMaxConsecutiveReadErrors,
		},
		{
			name: "a good batch resets the count",
			reads: append(append(failures(rtcpRelayMaxConsecutiveReadErrors-1),
				scriptedRTCPRead{data: report}), failures(rtcpRelayMaxConsecutiveReadErrors-1)...),
			// Every scripted read, then the closing EOF.
			wantCalls:  2*(rtcpRelayMaxConsecutiveReadErrors-1) + 2,
			wantErrors: 2 * (rtcpRelayMaxConsecutiveReadErrors - 1),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reader := &scriptedRTCPReader{reads: tc.reads}
			relayed := runRelayRTCP(t, reader)
			if reader.calls != tc.wantCalls {
				t.Fatalf("read %d times, want %d", reader.calls, tc.wantCalls)
			}
			if got := relayed.ReadErrors.Load(); got != tc.wantErrors {
				t.Fatalf("counted %d read errors, want %d", got, tc.wantErrors)
			}
		})
	}
}
