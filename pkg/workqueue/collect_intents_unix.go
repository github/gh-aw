//go:build unix && !js && !wasm

package workqueue

import (
	"os"
	"syscall"

	"github.com/github/gh-aw/pkg/constants"
)

func openIntentSource(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

func openIntentDestination(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, constants.FilePermSensitive)
}

// intentFileLinks is the hard-link count of an opened file.
func intentFileLinks(info os.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(stat.Nlink) //nolint:unconvert // Nlink is uint16 on darwin and uint32 on some unix targets.
	}
	return 0
}
