//go:build unix

package workqueue

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureGitProcess(cmd *exec.Cmd) {
	// A transport helper must not continue a push after Git is canceled.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
