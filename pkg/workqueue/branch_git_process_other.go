//go:build !unix

package workqueue

import "os/exec"

// Keep CommandContext's direct process cancellation without Unix process groups.
func configureGitProcess(_ *exec.Cmd) {}
