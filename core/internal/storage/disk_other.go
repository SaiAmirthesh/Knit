//go:build !unix

package storage

import "errors"

// ErrSpaceCheckUnsupported is returned on platforms where free-space probing is not implemented.
var ErrSpaceCheckUnsupported = errors.New("storage: disk space check unsupported on this platform")

// AvailableSpace is a stub on non-Unix platforms so the core compiles without CGo or extra deps.
func AvailableSpace(_ string) (uint64, error) {
	return 0, ErrSpaceCheckUnsupported
}
