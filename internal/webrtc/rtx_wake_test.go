package webrtc

import (
	"errors"
	"testing"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// rtxWakeTestPacket marshals an RTP packet with the given payload, padding
// and, if extension, a two-byte header extension.
func rtxWakeTestPacket(t *testing.T, payload []byte, padding byte, extension bool) []byte {
	t.Helper()
	packet := rtp.Packet{Header: rtp.Header{Version: 2, SSRC: 1002, SequenceNumber: 7}, Payload: payload}
	if padding > 0 {
		packet.Header.Padding = true
		packet.Header.PaddingSize = padding
	}
	if extension {
		if err := packet.Header.SetExtension(1, []byte{0xAA, 0xBB}); err != nil {
			t.Fatal(err)
		}
	}
	wire, err := packet.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

// rtxWakeRead binds stream 1002 of the given MIME type through w and reads
// wire, or readErr, from it once.
func rtxWakeRead(w *rtxWake, mimeType string, wire []byte, readErr error) error {
	inner := interceptor.RTPReaderFunc(func(buffer []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		if readErr != nil {
			return 0, nil, readErr
		}
		return copy(buffer, wire), attributes, nil
	})
	reader := w.BindRemoteStream(&interceptor.StreamInfo{SSRC: 1002, MimeType: mimeType}, inner)
	buffer := make([]byte, 1500)
	n, _, err := reader.Read(buffer, nil)
	if err == nil && n != len(wire) {
		return errors.New("wrapped reader changed the packet length")
	}
	return err
}

// A resend read off a retransmission stream runs the waker set for that
// stream; a bandwidth probe, a packet of a media stream, a failed read and a
// stream without a waker do not.
func TestRTXWakeRunsForResendsOnly(t *testing.T) {
	readFailed := errors.New("read failed")
	tests := []struct {
		name     string
		mimeType string
		wire     func(*testing.T) []byte
		readErr  error
		want     int
	}{
		{"resend", pion.MimeTypeRTX, func(t *testing.T) []byte { return rtxWakeTestPacket(t, []byte{0, 101, 0x10}, 0, false) }, nil, 1},
		{"resend of an empty payload", pion.MimeTypeRTX, func(t *testing.T) []byte { return rtxWakeTestPacket(t, []byte{0, 101}, 0, false) }, nil, 1},
		{"upper-case MIME type", "VIDEO/RTX", func(t *testing.T) []byte { return rtxWakeTestPacket(t, []byte{0, 101, 0x10}, 0, false) }, nil, 1},
		{"resend with header extension and padding", pion.MimeTypeRTX, func(t *testing.T) []byte { return rtxWakeTestPacket(t, []byte{0, 101, 0x10}, 4, true) }, nil, 1},
		{"padding-only probe", pion.MimeTypeRTX, func(t *testing.T) []byte { return rtxWakeTestPacket(t, nil, 200, false) }, nil, 0},
		{"probe with one byte left", pion.MimeTypeRTX, func(t *testing.T) []byte { return rtxWakeTestPacket(t, []byte{0}, 0, true) }, nil, 0},
		{"truncated header", pion.MimeTypeRTX, func(*testing.T) []byte { return []byte{0x80, 96, 0, 1} }, nil, 0},
		{"truncated extension", pion.MimeTypeRTX, func(*testing.T) []byte {
			return []byte{0x90, 96, 0, 1, 0, 0, 0, 0, 0, 0, 0x03, 0xEA, 0xBE}
		}, nil, 0},
		{"media stream", pion.MimeTypeVP8, func(t *testing.T) []byte { return rtxWakeTestPacket(t, []byte{0, 101, 0x10}, 0, false) }, nil, 0},
		{"read error", pion.MimeTypeRTX, func(*testing.T) []byte { return nil }, readFailed, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w := newRTXWake()
			woken := 0
			w.set(1002, func() { woken++ })
			err := rtxWakeRead(w, test.mimeType, test.wire(t), test.readErr)
			if !errors.Is(err, test.readErr) {
				t.Fatalf("read error = %v, want %v", err, test.readErr)
			}
			if woken != test.want {
				t.Fatalf("waker ran %d times, want %d", woken, test.want)
			}
		})
	}
}

// The library may bind the retransmission stream before the router reads the
// track, so the waker is looked up at each read: one set after the bind runs,
// one removed does not, and removing a replaced registration leaves its
// replacement.
func TestRTXWakeLooksUpTheWakerAtEachRead(t *testing.T) {
	w := newRTXWake()
	wire := rtxWakeTestPacket(t, []byte{0, 101, 0x10}, 0, false)
	inner := interceptor.RTPReaderFunc(func(buffer []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		return copy(buffer, wire), attributes, nil
	})
	reader := w.BindRemoteStream(&interceptor.StreamInfo{SSRC: 1002, MimeType: pion.MimeTypeRTX}, inner)
	read := func() {
		t.Helper()
		if _, _, err := reader.Read(make([]byte, 1500), nil); err != nil {
			t.Fatal(err)
		}
	}

	read() // No waker yet.
	first, second := 0, 0
	removeFirst := w.set(1002, func() { first++ })
	read()
	removeSecond := w.set(1002, func() { second++ })
	removeFirst()
	read()
	removeSecond()
	read()
	if first != 1 || second != 1 {
		t.Fatalf("first waker ran %d times, second %d; want 1 and 1", first, second)
	}
}

// A peer built without the waker, and a track without a retransmission
// stream, get a removal that does nothing.
func TestPeerSetRTXWakerWithoutStream(t *testing.T) {
	var peer *Peer
	peer.SetRTXWaker(1002, func() {})()
	(&Peer{}).SetRTXWaker(1002, func() {})()
	built := &Peer{rtxWake: newRTXWake()}
	built.SetRTXWaker(0, func() {})()
	if _, ok := built.rtxWake.wakers.Load(uint32(0)); ok {
		t.Fatal("waker set for SSRC 0")
	}
}
