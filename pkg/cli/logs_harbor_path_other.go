//go:build !linux && !darwin

package cli

import "io/fs"

func harborTrustedSymlink(string, fs.FileInfo) bool {
	return false
}
