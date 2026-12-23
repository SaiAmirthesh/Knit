package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	// Version is the current wire protocol version.
	Version uint8 = 1

	// HeaderSize is the fixed size in bytes of the outer frame header.
	// Layout: [1B Version][1B Type][2B Flags][4B PayloadLen] (big-endian).
	HeaderSize = 8

	// ChunkHeaderSize is the fixed binary header inside CHUNK_DATA frames.
	// Layout: [16B transfer_id][8B chunk_index][4B chunk_len][4B crc32_ieee].
	ChunkHeaderSize = 32

	// Payload size caps enforced on decode to prevent OOM DoS.
	MaxControlPayload = 64 * 1024               // 64 KiB for JSON control frames
	MaxTextPayload    = (1 << 20) + (64 * 1024) // 1 MiB text + JSON envelope
	MaxDataPayload    = 16 << 20                // 16 MiB for binary CHUNK_DATA
)

// Message types defined in docs/SRS.md section 5.
type MsgType uint8

const (
	MsgHello           MsgType = 0x01
	MsgHelloAck        MsgType = 0x02
	MsgAuth            MsgType = 0x03
	MsgAuthOK          MsgType = 0x04
	MsgAuthErr         MsgType = 0x05
	MsgPing            MsgType = 0x10
	MsgPong            MsgType = 0x11
	MsgRoleRequest     MsgType = 0x20
	MsgRoleAccept      MsgType = 0x21
	MsgRoleDeny        MsgType = 0x22
	MsgRoleHandoff     MsgType = 0x23
	MsgRoleAck         MsgType = 0x24
	MsgTextMsg         MsgType = 0x30
	MsgTextAck         MsgType = 0x31
	MsgTransferInit    MsgType = 0x40
	MsgTransferAccept  MsgType = 0x41
	MsgTransferReject  MsgType = 0x42
	MsgChunkData       MsgType = 0x43
	MsgChunkAck        MsgType = 0x44
	MsgTransferCommit  MsgType = 0x45
	MsgTransferDone    MsgType = 0x46
	MsgTransferAbort   MsgType = 0x47
	MsgTransferAborted MsgType = 0x48
	MsgError           MsgType = 0xFF
)

// Common protocol error codes.
const (
	ErrCodeBusy             = "BUSY"
	ErrCodeInvalidAuth      = "INVALID_AUTH"
	ErrCodeLocked           = "LOCKED"
	ErrCodeVersionMismatch  = "VERSION_MISMATCH"
	ErrCodeRoleViolation    = "ROLE_VIOLATION"
	ErrCodeTransferBusy     = "TRANSFER_BUSY"
	ErrCodeChecksumMismatch = "checksum_mismatch"
	ErrCodeBadFrame         = "BAD_FRAME"
)

var (
	ErrVersionMismatch  = errors.New("protocol: version mismatch")
	ErrFrameTooLarge    = errors.New("protocol: frame payload exceeds limit")
	ErrInvalidChunk     = errors.New("protocol: invalid chunk frame")
	ErrChunkCRCMismatch = errors.New("protocol: chunk CRC32 mismatch")
)

// Frame is a single length-prefixed wire message.
type Frame struct {
	Version uint8
	Type    MsgType
	Flags   uint16
	Payload []byte
}

// MaxPayloadForType returns the maximum allowed payload size for a message type.
func MaxPayloadForType(t MsgType) uint32 {
	switch t {
	case MsgChunkData:
		return MaxDataPayload
	case MsgTextMsg:
		return MaxTextPayload
	default:
		return MaxControlPayload
	}
}

// WriteFrame serializes and writes a single frame to w.
func WriteFrame(w io.Writer, f Frame) error {
	ver := f.Version
	if ver == 0 {
		ver = Version
	}
	maxLen := MaxPayloadForType(f.Type)
	if uint64(len(f.Payload)) > uint64(maxLen) {
		return fmt.Errorf("%w: type=0x%02x len=%d max=%d", ErrFrameTooLarge, f.Type, len(f.Payload), maxLen)
	}

	var hdr [HeaderSize]byte
	hdr[0] = ver
	hdr[1] = byte(f.Type)
	binary.BigEndian.PutUint16(hdr[2:4], f.Flags)
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(f.Payload)))

	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(f.Payload) > 0 {
		if _, err := w.Write(f.Payload); err != nil {
			return err
		}
	}
	return nil
}

// ReadFrame reads and validates a single frame from r.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [HeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}

	ver := hdr[0]
	if ver != Version {
		return Frame{}, fmt.Errorf("%w: got %d, want %d", ErrVersionMismatch, ver, Version)
	}

	msgType := MsgType(hdr[1])
	flags := binary.BigEndian.Uint16(hdr[2:4])
	payloadLen := binary.BigEndian.Uint32(hdr[4:8])

	maxLen := MaxPayloadForType(msgType)
	if payloadLen > maxLen {
		return Frame{}, fmt.Errorf("%w: type=0x%02x len=%d max=%d", ErrFrameTooLarge, msgType, payloadLen, maxLen)
	}

	var payload []byte
	if payloadLen > 0 {
		payload = make([]byte, payloadLen)
		if _, err := io.ReadFull(r, payload); err != nil {
			return Frame{}, err
		}
	}

	return Frame{
		Version: ver,
		Type:    msgType,
		Flags:   flags,
		Payload: payload,
	}, nil
}

// NewJSONFrame encodes v as JSON inside a Frame.
func NewJSONFrame(t MsgType, v any) (Frame, error) {
	var data []byte
	var err error
	if v != nil {
		data, err = json.Marshal(v)
		if err != nil {
			return Frame{}, err
		}
	}
	maxLen := MaxPayloadForType(t)
	if uint64(len(data)) > uint64(maxLen) {
		return Frame{}, fmt.Errorf("%w: type=0x%02x len=%d max=%d", ErrFrameTooLarge, t, len(data), maxLen)
	}
	return Frame{
		Version: Version,
		Type:    t,
		Payload: data,
	}, nil
}

// DecodeJSON unmarshals a frame's JSON payload into dst.
func DecodeJSON(f Frame, dst any) error {
	if len(f.Payload) == 0 {
		return fmt.Errorf("protocol: empty payload for frame type 0x%02x", f.Type)
	}
	return json.Unmarshal(f.Payload, dst)
}

// ChunkData represents the binary payload of a CHUNK_DATA frame.
type ChunkData struct {
	TransferID [16]byte
	Index      uint64
	CRC32      uint32
	Data       []byte
}

// EncodeChunkPayload encodes ChunkData into a binary CHUNK_DATA payload, computing CRC32 IEEE.
func EncodeChunkPayload(transferID [16]byte, index uint64, data []byte) ([]byte, error) {
	total := uint64(ChunkHeaderSize) + uint64(len(data))
	if total > MaxDataPayload {
		return nil, fmt.Errorf("%w: chunk total=%d max=%d", ErrFrameTooLarge, total, MaxDataPayload)
	}
	buf := make([]byte, total)
	copy(buf[0:16], transferID[:])
	binary.BigEndian.PutUint64(buf[16:24], index)
	binary.BigEndian.PutUint32(buf[24:28], uint32(len(data)))
	sum := crc32.ChecksumIEEE(data)
	binary.BigEndian.PutUint32(buf[28:32], sum)
	copy(buf[32:], data)
	return buf, nil
}

// DecodeChunkPayload decodes and CRC32-verifies a binary CHUNK_DATA payload.
func DecodeChunkPayload(payload []byte) (ChunkData, error) {
	if len(payload) < ChunkHeaderSize {
		return ChunkData{}, fmt.Errorf("%w: payload too short (%d bytes)", ErrInvalidChunk, len(payload))
	}
	var c ChunkData
	copy(c.TransferID[:], payload[0:16])
	c.Index = binary.BigEndian.Uint64(payload[16:24])
	chunkLen := binary.BigEndian.Uint32(payload[24:28])
	c.CRC32 = binary.BigEndian.Uint32(payload[28:32])

	if uint64(len(payload)-ChunkHeaderSize) != uint64(chunkLen) {
		return ChunkData{}, fmt.Errorf("%w: length mismatch header=%d actual=%d", ErrInvalidChunk, chunkLen, len(payload)-ChunkHeaderSize)
	}
	c.Data = make([]byte, chunkLen)
	copy(c.Data, payload[ChunkHeaderSize:])

	if got := crc32.ChecksumIEEE(c.Data); got != c.CRC32 {
		return ChunkData{}, fmt.Errorf("%w: index=%d want=0x%08x got=0x%08x", ErrChunkCRCMismatch, c.Index, c.CRC32, got)
	}
	return c, nil
}
