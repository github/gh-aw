//go:build windows

package workqueue

import "os"

// fileLinkCount is the hard-link count of a stat result; Windows reports none.
func fileLinkCount(os.FileInfo) uint64 { return 1 }

// openNoFollow opens a file for reading; callers lstat it first.
func openNoFollow(path string) (*os.File, error) { return os.Open(path) }
