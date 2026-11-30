package webrtc

import (
	"reflect"
	"testing"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// resendTestExtensionID is the header extension the stand-in stamper writes,
// as the transport-cc stamper writes its own.
const resendTestExtensionID = 3

// resendTestHeader is a header the NACK responder might hand on: CSRCs, two
// extensions, and room for the stamper's extension to be appended.
func resendTestHeader(t testing.TB) rtp.Header {
	t.Helper()
	header := rtp.Header{Version: 2, Marker: true, PayloadType: 96, SequenceNumber: 77, Timestamp: 1234, SSRC: 42, CSRC: []uint32{5, 6}}
	if err := header.SetExtension(1, []byte{0xaa, 0xbb}); err != nil {
		t.Fatal(err)
	}
	if err := header.SetExtension(2, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	return header
}

// stampingWriter stands in for the transport-cc stamper and the layers below
// it: it sets its extension on the header it is given and keeps nothing.
func stampingWriter(tcc []byte) interceptor.RTPWriter {
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
		if err := header.SetExtension(resendTestExtensionID, tcc); err != nil {
			return 0, err
		}
		return len(payload), nil
	})
}

// resendCloneWriter binds the cloner to a stream that negotiated NACK and
// returns the writer the NACK responder would call.
func resendCloneWriter(writer interceptor.RTPWriter) interceptor.RTPWriter {
	info := &interceptor.StreamInfo{SSRC: 42, RTCPFeedback: []interceptor.RTCPFeedback{{Type: "nack"}}}
	return (&resendHeaderCloner{}).BindLocalStream(info, writer)
}

func TestPooledHeaderCopyMatchesClone(t *testing.T) {
	source := resendTestHeader(t)
	want := source.Clone()

	var pooled pooledHeader
	got, ok := pooled.copyOf(&source)
	if !ok {
		t.Fatal("a header with two extensions and two CSRCs did not fit a pooled copy")
	}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("copy = %+v, want %+v", *got, want)
	}

	// The copy must not share its payloads with the source: changing the
	// source's bytes leaves the copy as it was.
	source.GetExtension(1)[0] = 0
	if payload := got.GetExtension(1); payload[0] != 0xaa {
		t.Fatalf("copy's extension 1 = %x after the source changed, want aa bb", payload)
	}
}

func TestResendCloneAllocatesNothing(t *testing.T) {
	source := resendTestHeader(t)
	tcc := []byte{0, 7}
	write := resendCloneWriter(stampingWriter(tcc))
	allocs := testing.AllocsPerRun(200, func() {
		if _, err := write.Write(&source, nil, nil); err != nil {
			panic(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("resend copy and stamp allocate %v times per packet, want 0", allocs)
	}
}

func TestResendCloneFallsBackForTooManyExtensions(t *testing.T) {
	source := rtp.Header{Version: 2, SSRC: 42}
	for id := uint8(1); id <= pooledExtensions+1; id++ {
		if err := source.SetExtension(id, []byte{id}); err != nil {
			t.Fatal(err)
		}
	}
	var seen *rtp.Header
	write := resendCloneWriter(interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
		seen = header
		return 0, nil
	}))
	if _, err := write.Write(&source, nil, nil); err != nil {
		t.Fatal(err)
	}
	if seen == nil || seen == &source || !reflect.DeepEqual(*seen, source.Clone()) {
		t.Fatalf("fallback copy = %+v, want a Clone of the source", seen)
	}
}

func BenchmarkResendHeaderClone(b *testing.B) {
	source := resendTestHeader(b)
	tcc := []byte{0, 7}
	stamp := stampingWriter(tcc)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		header := source.Clone()
		if _, err := stamp.Write(&header, nil, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkResendHeaderPooled(b *testing.B) {
	source := resendTestHeader(b)
	write := resendCloneWriter(stampingWriter([]byte{0, 7}))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := write.Write(&source, nil, nil); err != nil {
			b.Fatal(err)
		}
	}
}
