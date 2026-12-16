//go:build windows || js

package nodejs

import "os/exec"

func configureHostProcess(_ *exec.Cmd) {}

func killHostProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
