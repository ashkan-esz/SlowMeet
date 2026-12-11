package webrtc

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"
)

// srtpReplayWindow is the replay window libwebrtc's SRTP receiver keeps.
const srtpReplayWindow = 1024

// gcmContexts returns an AEAD_AES_128_GCM sender and a receiver with a replay
// window, as a browser has, sharing one key.
func gcmContexts(t *testing.T) (sender, receiver *srtp.Context) {
	t.Helper()
	profile := srtp.ProtectionProfileAeadAes128Gcm
	keyLen, err := profile.KeyLen()
	if err != nil {
		t.Fatal(err)
	}
	saltLen, err := profile.SaltLen()
	if err != nil {
		t.Fatal(err)
	}
	key, salt := bytes.Repeat([]byte{7}, keyLen), bytes.Repeat([]byte{9}, saltLen)
	if sender, err = srtp.CreateContext(key, salt, profile); err != nil {
		t.Fatal(err)
	}
	if receiver, err = srtp.CreateContext(key, salt, profile, srtp.SRTPReplayProtection(srtpReplayWindow)); err != nil {
		t.Fatal(err)
	}
	return sender, receiver
}

// sealed returns a wire packet as the sender encrypts it.
func sealed(t *testing.T, sender *srtp.Context, header rtp.Header, payload []byte) []byte {
	t.Helper()
	plain, err := (&rtp.Packet{Header: header, Payload: payload}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := sender.EncryptRTP(nil, plain, nil)
	if err != nil {
		t.Fatal(err)
	}
	return encrypted
}

// waitSSRC returns the first count packets the chain wrote on ssrc, with
// their payloads.
func (c *resendChain) waitSSRC(t *testing.T, ssrc uint32, count int) ([]rtp.Header, [][]byte) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var headers []rtp.Header
		var payloads [][]byte
		c.mu.Lock()
		for index, header := range c.wire {
			if header.SSRC == ssrc {
				headers = append(headers, header)
				payloads = append(payloads, c.payload[index])
			}
		}
		c.mu.Unlock()
		if len(headers) >= count {
			return headers, payloads
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d packets of SSRC %d reached the wire, want %d", len(headers), ssrc, count)
		}
		time.Sleep(time.Millisecond)
	}
}

// pion's responder numbered an RTX packet when it stored the original, from
// one counter for every stream of the peer. The resends on one RTX SSRC then
// jumped by all the video sent since, and past half the sequence space the
// receiver read a resend as an old packet and dropped it. Numbered when they
// are sent, they are consecutive and every one gets through.
func TestRTXResendsAreNumberedWhenSent(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC, otherSSRC, otherRTXSSRC = 1111, 2222, 3333, 4444
	chain := newResendChain(t, ssrc, rtxSSRC)
	other := chain.bind(otherSSRC, otherRTXSSRC)
	var sequence uint16
	var requested []uint16
	for range 3 {
		// A clean spell: the two streams together send more than half the
		// sequence space, and nothing is resent.
		for range 20000 {
			chain.send(t, ssrc, sequence)
			sendOn(t, other, otherSSRC, sequence)
			sequence++
		}
		for _, back := range []uint16{7, 3} {
			requested = append(requested, sequence-back)
			chain.requestResend(t, ssrc, sequence-back)
			chain.waitSSRC(t, rtxSSRC, len(requested))
		}
	}
	headers, payloads := chain.waitSSRC(t, rtxSSRC, len(requested))
	sender, receiver := gcmContexts(t)
	for index, header := range headers {
		if original := binary.BigEndian.Uint16(payloads[index]); original != requested[index] {
			t.Errorf("RTX packet %d carries original sequence number %d, want %d", index, original, requested[index])
		}
		if index > 0 && header.SequenceNumber != headers[index-1].SequenceNumber+1 {
			t.Errorf("RTX packet %d has sequence number %d after %d, want consecutive numbers", index, header.SequenceNumber, headers[index-1].SequenceNumber)
		}
		if _, err := receiver.DecryptRTP(nil, sealed(t, sender, header, payloads[index]), nil); err != nil {
			t.Errorf("RTX packet %d (sequence number %d) was dropped by the receiver: %v", index, header.SequenceNumber, err)
		}
	}
}

// Chrome asks again for a packet whose resend was lost. Sent with the first
// resend's RTX sequence number, the second had its SRTP index and so its GCM
// nonce, under a header that differs in the transport number: two messages
// under one nonce give the authentication key away. It also met the
// receiver's replay check whenever the first one did arrive.
func TestRepeatedRTXResendGetsItsOwnSequenceNumber(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC = 1111, 2222
	chain := newResendChain(t, ssrc, rtxSSRC)
	chain.send(t, ssrc, 10)
	chain.send(t, ssrc, 11)
	chain.requestResend(t, ssrc, 10)
	chain.waitSSRC(t, rtxSSRC, 1)
	chain.requestResend(t, ssrc, 10)
	headers, payloads := chain.waitSSRC(t, rtxSSRC, 2)

	first, second := headers[0], headers[1]
	if second.SequenceNumber != first.SequenceNumber+1 {
		t.Errorf("the two resends of packet 10 have RTX sequence numbers %d and %d, want consecutive ones", first.SequenceNumber, second.SequenceNumber)
	}
	for index, payload := range payloads {
		if original := binary.BigEndian.Uint16(payload); original != 10 {
			t.Errorf("resend %d carries original sequence number %d, want 10", index, original)
		}
	}
	if transportNumber(t, first) == transportNumber(t, second) {
		t.Errorf("both resends carry transport number %d", transportNumber(t, first))
	}
	sender, receiver := gcmContexts(t)
	for index, header := range headers {
		if _, err := receiver.DecryptRTP(nil, sealed(t, sender, header, payloads[index]), nil); err != nil {
			t.Errorf("resend %d was dropped by the receiver: %v", index, err)
		}
	}
}

// Without RTX a resend must keep the lost packet's sequence number, and with
// it its SRTP index and nonce. It must then be the same bytes as the packet
// it repeats, transport number included, or it is a second message under one
// nonce. A late packet the router passes on was never sent before and is
// numbered as a packet of its own.
func TestMediaStreamResendRepeatsTheLostPacket(t *testing.T) {
	t.Parallel()
	const ssrc = 1111
	chain := newResendChain(t, ssrc, 0)
	chain.send(t, ssrc, 10)
	chain.send(t, ssrc, 12)
	chain.requestResend(t, ssrc, 10)
	chain.waitSSRC(t, ssrc, 3)
	chain.requestResend(t, ssrc, 10)
	chain.waitSSRC(t, ssrc, 4)
	chain.send(t, ssrc, 11)
	headers, payloads := chain.waitSSRC(t, ssrc, 5)

	sender, _ := gcmContexts(t)
	original := sealed(t, sender, headers[0], payloads[0])
	for _, index := range []int{2, 3} {
		if headers[index].SequenceNumber != 10 {
			t.Fatalf("wire packet %d is sequence number %d, want the resend of 10", index, headers[index].SequenceNumber)
		}
		if got := sealed(t, sender, headers[index], payloads[index]); !bytes.Equal(got, original) {
			t.Errorf("resend %d encrypts to\n%x\nunder the nonce packet 10 was sent with as\n%x", index-1, got, original)
		}
	}
	if _, known := chain.meter.sentAt(transportNumber(t, headers[0])); !known {
		t.Error("the meter did not record packet 10's transport number")
	}
	late := transportNumber(t, headers[4])
	for index := range 4 {
		if transportNumber(t, headers[index]) == late {
			t.Errorf("late packet 11 repeats transport number %d of wire packet %d", late, index)
		}
	}
}
