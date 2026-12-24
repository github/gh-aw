package workflow

import (
	"context"
	"io"
	"os/exec"

	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

// Workers share a terminal. Suppress only the spinner, not timing or stderr details.
func (c *compilation) runMetadataGH(message string, args ...string) ([]byte, error) {
	if c.worker != nil {
		return ghcli.RunGHContextNoSpinner(c.settings.requestContext(c.settings.ctx), message, args...)
	}
	return ghcli.RunGHContext(c.settings.requestContext(c.settings.ctx), message, args...)
}

// Keep the workflow API for existing CLI callers.
const GitHubComTokenEnvVar = ghcli.GitHubComTokenEnvVar

func SetDefaultGHHost(host string) {
	ghcli.SetDefaultGHHost(host)
}

func GitHubCLIHost() string {
	return ghcli.GitHubCLIHost()
}

func ExecGH(args ...string) *exec.Cmd {
	return ghcli.ExecGH(args...)
}

func ExecGHContext(ctx context.Context, args ...string) *exec.Cmd {
	return ghcli.ExecGHContext(ctx, args...)
}

func RunGHInputContext(ctx context.Context, message string, input io.Reader, args ...string) ([]byte, error) {
	return ghcli.RunGHInputContext(ctx, message, input, args...)
}

func RunGH(message string, args ...string) ([]byte, error) {
	return ghcli.RunGH(message, args...)
}

func RunGHContext(ctx context.Context, message string, args ...string) ([]byte, error) {
	return ghcli.RunGHContext(ctx, message, args...)
}

func RunGHCombined(message string, args ...string) ([]byte, error) {
	return ghcli.RunGHCombined(message, args...)
}

func ForceGHHostEnv(cmd *exec.Cmd, host string) {
	ghcli.ForceGHHostEnv(cmd, host)
}

func ForceGitHubComGHEnv(cmd *exec.Cmd) {
	ghcli.ForceGitHubComGHEnv(cmd)
}

func SetOriginRemoteHostDetector(detect func() string) {
	ghcli.SetOriginRemoteHostDetector(detect)
}
