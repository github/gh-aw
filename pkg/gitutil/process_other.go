//go:build !unix

package gitutil

import "os/exec"

// Use CommandContext's process cancellation and WaitDelay without Unix process groups.
func configureGitProcessGroup(cmd *exec.Cmd) {}
