//go:build unix

package gitutil

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureGitProcessGroup(cmd *exec.Cmd) {
	// A background process group can stop on SIGTTIN if Git prompts on /dev/tty.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
