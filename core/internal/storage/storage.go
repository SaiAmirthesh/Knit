package storage

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// StagingDirName is the hidden directory inside Downloads/Knit holding .knitpart and .knitmeta files.
	StagingDirName = ".knit"

	// DefaultDownloadsFolder is the always-used download folder under the user's home directory.
	DefaultDownloadsFolder = "Downloads"
	DefaultAppFolder       = "Knit"
)

var (
	ErrInvalidFilename  = errors.New("storage: invalid or unsafe filename")
	ErrChecksumMismatch = errors.New("storage: full-file SHA-256 mismatch")
	ErrInvalidChunk     = errors.New("storage: chunk index or size out of bounds")
	ErrMetaMismatch     = errors.New("storage: existing staging metadata does not match transfer")
)

// DefaultDestDir returns <UserHomeDir>/Downloads/Knit and ensures the directory exists.
func DefaultDestDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("storage: resolve home dir: %w", err)
	}
	dest := filepath.Join(home, DefaultDownloadsFolder, DefaultAppFolder)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", fmt.Errorf("storage: create dest dir %s: %w", dest, err)
	}
	return dest, nil
}

// SanitizeFilename strips directory components and rejects unsafe names (path traversal, null bytes, empty).
func SanitizeFilename(raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') {
		return "", ErrInvalidFilename
	}
	base := filepath.Base(strings.ReplaceAll(raw, "\\", "/"))
	if base == "" || base == "." || base == ".." || base == "/" {
		return "", ErrInvalidFilename
	}
	return base, nil
}

// ResolveCollisionPath returns a non-existing path inside dir, appending " (1)", " (2)", etc. on collision.
func ResolveCollisionPath(dir, safeName string) (string, error) {
	candidate := filepath.Join(dir, safeName)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate, nil
	} else if err != nil {
		return "", err
	}

	ext := filepath.Ext(safeName)
	stem := strings.TrimSuffix(safeName, ext)
	for i := 1; i <= 10000; i++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(next); errors.Is(err, os.ErrNotExist) {
			return next, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("storage: too many filename collisions for %q", safeName)
}

// Bitmap is a compact LSB-first bitset tracking verified chunk indices.
type Bitmap struct {
	total uint64
	bits  []byte
}

// NewBitmap allocates an empty bitmap for totalChunks chunks.
func NewBitmap(totalChunks uint64) *Bitmap {
	byteLen := (totalChunks + 7) / 8
	return &Bitmap{
		total: totalChunks,
		bits:  make([]byte, byteLen),
	}
}

// DecodeBitmapBase64 decodes a base64 bitmap for totalChunks chunks.
// If b64 is empty, returns an empty bitmap.
func DecodeBitmapBase64(b64 string, totalChunks uint64) (*Bitmap, error) {
	bm := NewBitmap(totalChunks)
	if b64 == "" {
		return bm, nil
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("storage: decode bitmap: %w", err)
	}
	if len(raw) > len(bm.bits) {
		return nil, fmt.Errorf("storage: bitmap too large (%d > %d bytes)", len(raw), len(bm.bits))
	}
	copy(bm.bits, raw)
	return bm, nil
}

// EncodeBase64 encodes the bitmap bytes to standard base64.
func (b *Bitmap) EncodeBase64() string {
	if len(b.bits) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b.bits)
}

// Set marks chunk idx as verified.
func (b *Bitmap) Set(idx uint64) {
	if idx >= b.total {
		return
	}
	b.bits[idx/8] |= 1 << (idx % 8)
}

// Has reports whether chunk idx is marked verified.
func (b *Bitmap) Has(idx uint64) bool {
	if idx >= b.total {
		return false
	}
	return (b.bits[idx/8] & (1 << (idx % 8))) != 0
}

// Count returns the total number of verified chunks.
func (b *Bitmap) Count() uint64 {
	var n uint64
	for i := uint64(0); i < b.total; i++ {
		if b.Has(i) {
			n++
		}
	}
	return n
}

// Contiguous returns the number of contiguous verified chunks starting from index 0.
func (b *Bitmap) Contiguous() uint64 {
	var i uint64
	for ; i < b.total; i++ {
		if !b.Has(i) {
			break
		}
	}
	return i
}

// AllSet reports whether every chunk from 0..total-1 is marked verified.
func (b *Bitmap) AllSet() bool {
	return b.Count() == b.total
}

// Meta is persisted as <dest_dir>/.knit/<transfer_id>.knitmeta.
type Meta struct {
	TransferID        string `json:"transfer_id"`
	Kind              string `json:"kind"`
	FileName          string `json:"file_name"`
	MimeType          string `json:"mime_type"`
	TotalSize         uint64 `json:"total_size"`
	ChunkSize         uint32 `json:"chunk_size"`
	TotalChunks       uint64 `json:"total_chunks"`
	FileSHA256        string `json:"file_sha256"`
	ReceivedBitmapB64 string `json:"received_bitmap_b64,omitempty"`
	UpdatedAt         string `json:"updated_at"`
}

func (m Meta) matches(other Meta) bool {
	return m.TransferID == other.TransferID &&
		strings.EqualFold(m.FileSHA256, other.FileSHA256) &&
		m.TotalSize == other.TotalSize &&
		m.ChunkSize == other.ChunkSize &&
		m.TotalChunks == other.TotalChunks
}

// StagingPaths returns the .knitpart and .knitmeta paths for a transferID under destDir.
func StagingPaths(destDir, transferID string) (partPath, metaPath string) {
	dir := filepath.Join(destDir, StagingDirName)
	return filepath.Join(dir, transferID+".knitpart"), filepath.Join(dir, transferID+".knitmeta")
}

// LoadMeta reads an existing .knitmeta file if present. Returns (meta, true, nil) when found.
func LoadMeta(destDir, transferID string) (Meta, bool, error) {
	partPath, metaPath := StagingPaths(destDir, transferID)
	data, err := os.ReadFile(metaPath)
	if errors.Is(err, os.ErrNotExist) {
		return Meta{}, false, nil
	}
	if err != nil {
		return Meta{}, false, err
	}
	if _, err := os.Stat(partPath); errors.Is(err, os.ErrNotExist) {
		return Meta{}, false, nil
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return Meta{}, false, nil
	}
	return m, true, nil
}

// Staging manages an in-progress incoming transfer on disk.
type Staging struct {
	destDir  string
	partPath string
	metaPath string
	meta     Meta
	bitmap   *Bitmap
	file     *os.File
	closed   bool
}

// OpenStaging opens an existing matching staging session for resume, or creates a fresh one.
func OpenStaging(destDir string, offer Meta) (*Staging, bool, error) {
	safeName, err := SanitizeFilename(offer.FileName)
	if err != nil {
		return nil, false, err
	}
	offer.FileName = safeName

	if err := os.MkdirAll(filepath.Join(destDir, StagingDirName), 0o755); err != nil {
		return nil, false, fmt.Errorf("storage: create staging dir: %w", err)
	}

	partPath, metaPath := StagingPaths(destDir, offer.TransferID)

	existing, found, err := LoadMeta(destDir, offer.TransferID)
	if err != nil {
		return nil, false, err
	}

	resumed := false
	var bm *Bitmap
	if found && existing.matches(offer) {
		if decoded, err := DecodeBitmapBase64(existing.ReceivedBitmapB64, offer.TotalChunks); err == nil {
			bm = decoded
			resumed = true
		}
	}

	var f *os.File
	if resumed {
		f, err = os.OpenFile(partPath, os.O_RDWR, 0o644)
		if err != nil {
			resumed = false
		}
	}
	if !resumed {
		bm = NewBitmap(offer.TotalChunks)
		f, err = os.OpenFile(partPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, false, fmt.Errorf("storage: create part file: %w", err)
		}
	}

	s := &Staging{
		destDir:  destDir,
		partPath: partPath,
		metaPath: metaPath,
		meta:     offer,
		bitmap:   bm,
		file:     f,
	}
	if err := s.FlushMeta(); err != nil {
		_ = f.Close()
		return nil, false, err
	}
	return s, resumed, nil
}

// Meta returns the current transfer metadata snapshot.
func (s *Staging) Meta() Meta { return s.meta }

// Bitmap returns the verified chunk bitmap.
func (s *Staging) Bitmap() *Bitmap { return s.bitmap }

// ExpectedChunkSize returns the exact byte length expected for chunk idx.
func (s *Staging) ExpectedChunkSize(idx uint64) (uint64, error) {
	if idx >= s.meta.TotalChunks {
		return 0, ErrInvalidChunk
	}
	start := idx * uint64(s.meta.ChunkSize)
	rem := s.meta.TotalSize - start
	if rem > uint64(s.meta.ChunkSize) {
		return uint64(s.meta.ChunkSize), nil
	}
	return rem, nil
}

// WriteChunk writes a verified chunk at its deterministic offset and marks it received.
func (s *Staging) WriteChunk(idx uint64, data []byte) error {
	want, err := s.ExpectedChunkSize(idx)
	if err != nil {
		return err
	}
	if uint64(len(data)) != want {
		return fmt.Errorf("%w: index=%d got=%d want=%d", ErrInvalidChunk, idx, len(data), want)
	}
	offset := int64(idx) * int64(s.meta.ChunkSize)
	if _, err := s.file.WriteAt(data, offset); err != nil {
		return fmt.Errorf("storage: write chunk %d: %w", idx, err)
	}
	s.bitmap.Set(idx)
	return nil
}

// FlushMeta atomically writes .knitmeta to disk via temp file + rename.
func (s *Staging) FlushMeta() error {
	s.meta.ReceivedBitmapB64 = s.bitmap.EncodeBase64()
	s.meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	data, err := json.MarshalIndent(s.meta, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := s.metaPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, s.metaPath)
}

// VerifyFullSHA256 computes the SHA-256 digest over the complete .knitpart file.
func (s *Staging) VerifyFullSHA256() (string, error) {
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(h, s.file); err != nil {
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, s.meta.FileSHA256) {
		return got, fmt.Errorf("%w: got %s want %s", ErrChecksumMismatch, got, s.meta.FileSHA256)
	}
	return got, nil
}

// Commit verifies all chunks and full-file SHA-256, atomically renames .knitpart into destDir,
// and deletes .knitmeta. If verification fails, staging files remain untouched for retry or rollback.
func (s *Staging) Commit() (string, error) {
	if !s.bitmap.AllSet() {
		return "", fmt.Errorf("%w: missing chunks (%d/%d verified)", ErrInvalidChunk, s.bitmap.Count(), s.meta.TotalChunks)
	}
	if err := s.file.Sync(); err != nil {
		return "", err
	}
	if _, err := s.VerifyFullSHA256(); err != nil {
		return "", err
	}

	finalPath, err := ResolveCollisionPath(s.destDir, s.meta.FileName)
	if err != nil {
		return "", err
	}
	if err := s.file.Close(); err != nil {
		return "", err
	}
	s.closed = true

	if err := os.Rename(s.partPath, finalPath); err != nil {
		return "", fmt.Errorf("storage: atomic commit rename: %w", err)
	}
	_ = os.Remove(s.metaPath)
	return finalPath, nil
}

// Pause flushes metadata and closes the part file, keeping both on disk for later resume.
func (s *Staging) Pause() error {
	if s.closed {
		return nil
	}
	s.closed = true
	metaErr := s.FlushMeta()
	syncErr := s.file.Sync()
	closeErr := s.file.Close()
	if metaErr != nil {
		return metaErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// Rollback closes the staging file and deletes both .knitpart and .knitmeta immediately.
func (s *Staging) Rollback() error {
	if !s.closed {
		s.closed = true
		_ = s.file.Close()
	}
	partErr := os.Remove(s.partPath)
	if errors.Is(partErr, os.ErrNotExist) {
		partErr = nil
	}
	metaErr := os.Remove(s.metaPath)
	if errors.Is(metaErr, os.ErrNotExist) {
		metaErr = nil
	}
	if partErr != nil {
		return partErr
	}
	return metaErr
}

// CleanResult summarizes stale staging files removed from <destDir>/.knit/.
type CleanResult struct {
	FilesRemoved int
	BytesFreed   uint64
	Removed      []string
}

// CleanStaging removes stale .knitpart, .knitmeta, and .knitmeta.tmp files older than olderThan
// from <destDir>/.knit/. Non-staging files such as history.jsonl are preserved.
func CleanStaging(destDir string, olderThan time.Duration, dryRun bool) (CleanResult, error) {
	var res CleanResult
	stagingDir := filepath.Join(destDir, StagingDirName)
	entries, err := os.ReadDir(stagingDir)
	if errors.Is(err, os.ErrNotExist) {
		return res, nil
	}
	if err != nil {
		return res, fmt.Errorf("storage: read staging dir %s: %w", stagingDir, err)
	}

	cutoff := time.Now().Add(-olderThan)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".knitpart") &&
			!strings.HasSuffix(name, ".knitmeta") &&
			!strings.HasSuffix(name, ".knitmeta.tmp") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return res, err
		}
		if olderThan > 0 && info.ModTime().After(cutoff) {
			continue
		}
		fullPath := filepath.Join(stagingDir, name)
		if !dryRun {
			if err := os.Remove(fullPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return res, err
			}
		}
		res.FilesRemoved++
		res.BytesFreed += uint64(info.Size())
		res.Removed = append(res.Removed, name)
	}
	return res, nil
}
