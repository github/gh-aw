//go:build !js && !wasm && !windows

package workqueue

import (
	"os"
	"syscall"
)

// fileLinkCount is the hard-link count of a stat result (1 when unknown).
func fileLinkCount(info os.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(stat.Nlink) //nolint:unconvert // Nlink is uint16 on darwin and uint32 on some unix targets.
	}
	return 1
}

// openNoFollow opens a regular file for reading without following a final symlink.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}
