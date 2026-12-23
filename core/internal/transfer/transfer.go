package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"Knit/internal/protocol"
)

// DefaultChunkSize is the default payload size per chunk (1 MiB).
const DefaultChunkSize uint32 = 1 << 20

// Kind identifies the payload category for a transfer session.
type Kind string

const (
	KindFile  Kind = "file"
	KindImage Kind = "image"
)

var (
	ErrNotRegularFile = errors.New("transfer: path is not a regular file")
)

// FileOffer holds computed metadata and deterministic transfer_id for an outgoing file.
type FileOffer struct {
	Path        string
	TransferID  string
	TransferUID [16]byte
	Kind        Kind
	FileName    string
	MimeType    string
	TotalSize   uint64
	ChunkSize   uint32
	TotalChunks uint64
	FileSHA256  string
}

// ToInitPayload converts FileOffer into the wire TRANSFER_INIT JSON message.
func (o FileOffer) ToInitPayload() protocol.TransferInitPayload {
	return protocol.TransferInitPayload{
		TransferID:  o.TransferID,
		Kind:        string(o.Kind),
		FileName:    o.FileName,
		MimeType:    o.MimeType,
		TotalSize:   o.TotalSize,
		ChunkSize:   o.ChunkSize,
		TotalChunks: o.TotalChunks,
		FileSHA256:  o.FileSHA256,
	}
}

// PrepareFile inspects path, computes its full SHA-256 by streaming, detects MIME/kind,
// calculates total chunk count, and derives a deterministic transfer_id so interrupted
// transfers automatically resume when re-sent.
func PrepareFile(path string, chunkSize uint32) (FileOffer, error) {
	if chunkSize == 0 {
		chunkSize = DefaultChunkSize
	}

	info, err := os.Stat(path)
	if err != nil {
		return FileOffer{}, err
	}
	if !info.Mode().IsRegular() {
		return FileOffer{}, ErrNotRegularFile
	}

	f, err := os.Open(path)
	if err != nil {
		return FileOffer{}, err
	}
	defer f.Close()

	// Sniff first 512 bytes for MIME type fallback.
	var sniff [512]byte
	n, err := io.ReadFull(f, sniff[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return FileOffer{}, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return FileOffer{}, err
	}

	baseName := filepath.Base(path)
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(baseName)))
	if mimeType == "" {
		if n > 0 {
			mimeType = http.DetectContentType(sniff[:n])
		} else {
			mimeType = "application/octet-stream"
		}
	}
	kind := KindFile
	if strings.HasPrefix(mimeType, "image/") {
		kind = KindImage
	}

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return FileOffer{}, err
	}
	fileHash := hex.EncodeToString(h.Sum(nil))

	totalSize := uint64(info.Size())
	var totalChunks uint64
	if totalSize > 0 {
		cs := uint64(chunkSize)
		totalChunks = (totalSize + cs - 1) / cs
	}

	// Deterministic transfer ID allows automatic resume on reconnect/restart
	// while ensuring modified file content never collides with an old partial file.
	idHash := sha256.Sum256([]byte(fmt.Sprintf("knit-xfer:%s:%d:%s", fileHash, totalSize, baseName)))
	var uid [16]byte
	copy(uid[:], idHash[:16])

	return FileOffer{
		Path:        path,
		TransferID:  protocol.FormatUUID16(uid),
		TransferUID: uid,
		Kind:        kind,
		FileName:    baseName,
		MimeType:    mimeType,
		TotalSize:   totalSize,
		ChunkSize:   chunkSize,
		TotalChunks: totalChunks,
		FileSHA256:  fileHash,
	}, nil
}

// ReadChunk reads chunk index from f using ReadAt without mutating the file cursor.
func ReadChunk(f *os.File, chunkSize uint32, totalSize, index uint64) ([]byte, error) {
	offset := index * uint64(chunkSize)
	if offset >= totalSize {
		return nil, io.EOF
	}
	want := uint64(chunkSize)
	if rem := totalSize - offset; rem < want {
		want = rem
	}
	buf := make([]byte, want)
	n, err := f.ReadAt(buf, int64(offset))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}
