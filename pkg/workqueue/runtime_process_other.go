//go:build windows || js

package workqueue

import "os/exec"

func configureRuntimeProcess(_ *exec.Cmd) {}
