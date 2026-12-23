// Package transfer defines the chunked file/image transfer engine skeleton.
// Streaming, CRC32/SHA-256 verification, resume, and rollback land in Phase 3.
package transfer

// DefaultChunkSize is the default payload size per chunk (1 MiB).
const DefaultChunkSize = 1 << 20

// Kind identifies the payload category for a transfer session.
type Kind string

const (
	KindFile  Kind = "file"
	KindImage Kind = "image"
)
