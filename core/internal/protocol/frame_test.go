package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	in, err := NewJSONFrame(MsgHello, HelloPayload{
		ProtoVersion: Version,
		ClientName:   "alice-laptop",
	})
	if err != nil {
		t.Fatalf("NewJSONFrame: %v", err)
	}

	var buf bytes.Buffer
	if err := WriteFrame(&buf, in); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	if buf.Len() != HeaderSize+len(in.Payload) {
		t.Fatalf("unexpected encoded size: got %d, want %d", buf.Len(), HeaderSize+len(in.Payload))
	}

	out, err := ReadFrame(&buf)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if out.Version != Version || out.Type != MsgHello {
		t.Fatalf("header mismatch: got ver=%d type=0x%02x", out.Version, out.Type)
	}

	var decoded HelloPayload
	if err := DecodeJSON(out, &decoded); err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if decoded.ClientName != "alice-laptop" || decoded.ProtoVersion != Version {
		t.Fatalf("payload mismatch: %+v", decoded)
	}
}

func TestReadFrameRejectsVersionMismatch(t *testing.T) {
	var hdr [HeaderSize]byte
	hdr[0] = 99 // invalid version
	hdr[1] = byte(MsgPing)
	_, err := ReadFrame(bytes.NewReader(hdr[:]))
	if !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("expected ErrVersionMismatch, got %v", err)
	}
}

func TestReadFrameRejectsOversizedControlFrame(t *testing.T) {
	var hdr [HeaderSize]byte
	hdr[0] = Version
	hdr[1] = byte(MsgHello)
	binary.BigEndian.PutUint32(hdr[4:8], MaxControlPayload+1)

	_, err := ReadFrame(bytes.NewReader(hdr[:]))
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}

func TestReadFrameRejectsOversizedDataFrame(t *testing.T) {
	var hdr [HeaderSize]byte
	hdr[0] = Version
	hdr[1] = byte(MsgChunkData)
	binary.BigEndian.PutUint32(hdr[4:8], MaxDataPayload+1)

	_, err := ReadFrame(bytes.NewReader(hdr[:]))
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}

func TestChunkDataEncodeDecodeAndCRC(t *testing.T) {
	var tid [16]byte
	for i := range tid {
		tid[i] = byte(i + 1)
	}
	data := []byte("hello chunked world!")

	payload, err := EncodeChunkPayload(tid, 42, data)
	if err != nil {
		t.Fatalf("EncodeChunkPayload: %v", err)
	}
	if len(payload) != ChunkHeaderSize+len(data) {
		t.Fatalf("unexpected chunk payload len: got %d, want %d", len(payload), ChunkHeaderSize+len(data))
	}

	got, err := DecodeChunkPayload(payload)
	if err != nil {
		t.Fatalf("DecodeChunkPayload: %v", err)
	}
	if got.TransferID != tid || got.Index != 42 || !bytes.Equal(got.Data, data) {
		t.Fatalf("chunk mismatch: %+v", got)
	}

	// Corrupt a single payload byte and ensure CRC32 check catches it.
	payload[len(payload)-1] ^= 0xFF
	_, err = DecodeChunkPayload(payload)
	if !errors.Is(err, ErrChunkCRCMismatch) {
		t.Fatalf("expected ErrChunkCRCMismatch, got %v", err)
	}
}

func TestWriteFrameRejectsOversizedPayload(t *testing.T) {
	f := Frame{
		Version: Version,
		Type:    MsgPing,
		Payload: make([]byte, MaxControlPayload+1),
	}
	var buf bytes.Buffer
	if err := WriteFrame(&buf, f); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}
