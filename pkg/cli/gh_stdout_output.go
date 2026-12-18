package cli

import (
	"bytes"
	"os/exec"
)

// runCommandSeparateStreams runs cmd and returns stdout and stderr separately.
//
// Use this instead of cmd.CombinedOutput() whenever stdout is parsed as
// structured data (JSON, base64, ...). gh may print warnings or upgrade notices
// to stderr even on success, and CombinedOutput would splice that text into the
// payload and break parsing.
func runCommandSeparateStreams(cmd *exec.Cmd) (stdout, stderr []byte, err error) {
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err = cmd.Run()
	return stdoutBuf.Bytes(), stderrBuf.Bytes(), err
}

// combineDiagnostics joins stderr and stdout for error classification and
// messages after a command failure.
func combineDiagnostics(stdout, stderr []byte) []byte {
	combined := make([]byte, 0, len(stderr)+len(stdout))
	combined = append(combined, stderr...)
	combined = append(combined, stdout...)
	return combined
}
