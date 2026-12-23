package protocol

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
