//go:build js || wasm

package workflow

import (
	"bytes"

	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

func ExecGHWithOutput(args ...string) (stdout, stderr bytes.Buffer, err error) {
	return ghcli.ExecGHWithOutput(args...)
}
