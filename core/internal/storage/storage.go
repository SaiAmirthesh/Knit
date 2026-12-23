// Package storage provides atomic .knitpart/.knitmeta staging, disk-space checks,
// and safe filename handling. Full chunk persistence lands in Phase 3.
package storage

import (
	"errors"
	"path/filepath"
	"strings"
)

const (
	// StagingDirName is the hidden directory used inside the destination folder.
	StagingDirName = ".knit"
)

var (
	ErrInvalidFilename = errors.New("storage: invalid or unsafe filename")
)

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
