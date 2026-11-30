package media

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/pion/rtp"
)

func TestDecodeIngressPacketPreservesWireVariants(t *testing.T) {
	t.Parallel()
	plain := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 17, CSRC: []uint32{1, 2}}, Payload: []byte{1, 2, 3}}
	extended := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 18, Padding: true, PaddingSize: 4}, Payload: []byte{4, 5, 6}}
	if err := extended.SetExtension(1, []byte{0xaa, 0xbb}); err != nil {
		t.Fatal(err)
	}
	if err := extended.SetExtension(2, []byte{0xcc}); err != nil {
		t.Fatal(err)
	}
	twoByte := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 19}, Payload: []byte{7, 8, 9}}
	if err := twoByte.SetExtension(20, bytes.Repeat([]byte{0xdd}, 17)); err != nil {
		t.Fatal(err)
	}
	for name, packet := range map[string]*rtp.Packet{"csrc": plain, "extensions-and-padding": extended, "two-byte-extension": twoByte} {
		t.Run(name, func(t *testing.T) {
			wire, err := packet.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			want := bytes.Clone(wire)
			got, err := decodeIngressPacket(wire)
			if err != nil {
				t.Fatal(err)
			}
			clear(wire)
			remarshaled, err := got.Marshal()
			if err != nil || !bytes.Equal(remarshaled, want) {
				t.Fatalf("packet after buffer reuse = %x, error = %v; want %x", remarshaled, err, want)
			}
		})
	}
	if _, err := decodeIngressPacket([]byte{0x80}); err == nil {
		t.Fatal("malformed packets must be rejected")
	}
}

func TestDecodeIngressPacketNoExtensionsHasNilSlice(t *testing.T) {
	t.Parallel()
	packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 21, Timestamp: 99}, Payload: []byte{1, 2, 3}}
	wire, err := packet.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeIngressPacket(wire)
	if err != nil {
		t.Fatal(err)
	}
	if got.Header.Extensions != nil {
		t.Fatalf("Extensions = %#v; want nil for a packet without extensions", got.Header.Extensions)
	}
}

func TestDecodeIngressPacketMatchesUnmarshalWithExtensions(t *testing.T) {
	t.Parallel()
	packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 30, Timestamp: 7000}, Payload: []byte{9, 8, 7, 6}}
	if err := packet.SetExtension(1, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := packet.SetExtension(2, []byte{4, 5}); err != nil {
		t.Fatal(err)
	}
	wire, err := packet.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var want rtp.Packet
	if err := want.Unmarshal(bytes.Clone(wire)); err != nil {
		t.Fatal(err)
	}
	got, err := decodeIngressPacket(wire)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Header.Extensions) != 2 {
		t.Fatalf("got %d extensions; want 2", len(got.Header.Extensions))
	}
	if !reflect.DeepEqual(got.Header, want.Header) {
		t.Fatalf("Header = %+v; want %+v", got.Header, want.Header)
	}
	if !bytes.Equal(got.Payload, want.Payload) {
		t.Fatalf("Payload = %x; want %x", got.Payload, want.Payload)
	}
}
