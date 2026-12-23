package protocol

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// HelloPayload is sent by Client in HELLO.
type HelloPayload struct {
	ProtoVersion uint8  `json:"proto_version"`
	ClientName   string `json:"client_name,omitempty"`
}

// HelloAckPayload is sent by Host in HELLO_ACK with a fresh 32-byte server nonce.
type HelloAckPayload struct {
	ProtoVersion uint8  `json:"proto_version"`
	ServerNonce  []byte `json:"server_nonce"`
	HostName     string `json:"host_name,omitempty"`
}

// AuthPayload is sent by Client in AUTH. The raw token is never transmitted.
type AuthPayload struct {
	MAC      []byte `json:"mac"`
	PeerName string `json:"peer_name,omitempty"`
}

// AuthOKPayload is sent by Host on successful authentication.
type AuthOKPayload struct {
	ConnID     string `json:"conn_id"`
	HostRole   string `json:"host_role"`
	ClientRole string `json:"client_role"`
	HostName   string `json:"host_name,omitempty"`
}

// AuthErrPayload is sent by Host when authentication fails or is locked out.
type AuthErrPayload struct {
	Code              string `json:"code"`
	Message           string `json:"message"`
	AttemptsRemaining int    `json:"attempts_remaining"`
}

// PingPayload is carried in PING / PONG frames.
type PingPayload struct {
	TimestampUnixMilli int64 `json:"ts_ms"`
}

// TextMsgPayload carries a UTF-8 text message from the current SENDER.
type TextMsgPayload struct {
	MsgID string `json:"msg_id"`
	Body  string `json:"body"`
}

// TextAckPayload acknowledges receipt of a TEXT_MSG frame.
type TextAckPayload struct {
	MsgID string `json:"msg_id"`
}

// RoleRequestPayload is sent by RECEIVER asking to become SENDER (Phase 2).
type RoleRequestPayload struct {
	Reason string `json:"reason,omitempty"`
}

// RoleDecisionPayload is sent in ROLE_DENY / ROLE_ACK (Phase 2).
type RoleDecisionPayload struct {
	NewSender string `json:"new_sender,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// ErrorPayload carries a structured protocol error.
type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TransferInitPayload announces upfront metadata and total chunk count before streaming bytes.
type TransferInitPayload struct {
	TransferID  string `json:"transfer_id"`
	Kind        string `json:"kind"` // "file" or "image"
	FileName    string `json:"file_name"`
	MimeType    string `json:"mime_type"`
	TotalSize   uint64 `json:"total_size"`
	ChunkSize   uint32 `json:"chunk_size"`
	TotalChunks uint64 `json:"total_chunks"`
	FileSHA256  string `json:"file_sha256"`
}

// TransferAcceptPayload accepts a transfer and advertises any already-verified chunks for resume.
type TransferAcceptPayload struct {
	TransferID        string `json:"transfer_id"`
	Resume            bool   `json:"resume"`
	ReceivedBitmapB64 string `json:"received_bitmap_b64,omitempty"`
}

// TransferRejectPayload rejects a transfer offer.
type TransferRejectPayload struct {
	TransferID string `json:"transfer_id"`
	Reason     string `json:"reason"`
}

// ChunkAckPayload confirms receipt and durability of a verified chunk.
type ChunkAckPayload struct {
	TransferID string `json:"transfer_id"`
	ChunkIndex uint64 `json:"chunk_index"`
	Contiguous uint64 `json:"contiguous"`
}

// TransferCommitPayload triggers full-file SHA-256 verification and atomic commit.
type TransferCommitPayload struct {
	TransferID string `json:"transfer_id"`
}

// TransferDonePayload confirms successful verification and atomic rename into Downloads/Knit.
type TransferDonePayload struct {
	TransferID string `json:"transfer_id"`
	FinalPath  string `json:"final_path"`
	FileSHA256 string `json:"file_sha256"`
}

// TransferAbortPayload pauses (rollback=false) or cancels and deletes staging files (rollback=true).
type TransferAbortPayload struct {
	TransferID string `json:"transfer_id"`
	Rollback   bool   `json:"rollback"`
	Reason     string `json:"reason,omitempty"`
}

// TransferAbortedPayload acknowledges completion of a pause or rollback.
type TransferAbortedPayload struct {
	TransferID string `json:"transfer_id"`
	Rollback   bool   `json:"rollback"`
}

// ParseUUID16 converts a canonical UUID string (with or without dashes) into 16 bytes.
func ParseUUID16(id string) ([16]byte, error) {
	var out [16]byte
	clean := strings.ReplaceAll(strings.TrimSpace(id), "-", "")
	if len(clean) != 32 {
		return out, fmt.Errorf("protocol: invalid UUID length %d", len(clean))
	}
	b, err := hex.DecodeString(clean)
	if err != nil {
		return out, fmt.Errorf("protocol: invalid UUID hex: %w", err)
	}
	copy(out[:], b)
	return out, nil
}

// FormatUUID16 formats 16 bytes as a canonical lowercase hyphenated UUID string.
func FormatUUID16(b [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
