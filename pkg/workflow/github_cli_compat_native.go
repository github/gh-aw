//go:build !js && !wasm

package workflow

import (
	"context"
	"os/exec"

	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

func RunGHCombinedContext(ctx context.Context, message string, args ...string) ([]byte, error) {
	return ghcli.RunGHCombinedContext(ctx, message, args...)
}

func RunGHContextWithHost(ctx context.Context, message, host string, args ...string) ([]byte, error) {
	return ghcli.RunGHContextWithHost(ctx, message, host, args...)
}

func SetGHHostEnv(cmd *exec.Cmd, host string) {
	ghcli.SetGHHostEnv(cmd, host)
}
