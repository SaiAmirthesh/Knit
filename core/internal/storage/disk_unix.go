//go:build unix

package storage

import "syscall"

// AvailableSpace returns available free bytes on the filesystem containing dir.
func AvailableSpace(dir string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
