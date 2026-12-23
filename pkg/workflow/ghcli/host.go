// Package ghcli runs GitHub CLI commands with request-specific hosts and credentials.
package ghcli

import (
	"context"
	"os"

	"github.com/github/gh-aw/pkg/ctxutil"
)

// GitHubComTokenEnvVar overrides credentials for requests to public GitHub.
const GitHubComTokenEnvVar = "GH_AW_GITHUB_COM_TOKEN"

var lookupProcessEnv = os.Getenv

type defaultGHHostKey struct{}
type targetGHHostKey struct{}

// WithHost binds the request default, even when empty. A public-host request
// must not inherit a later CLI default.
func WithHost(ctx context.Context, host string) context.Context {
	return context.WithValue(ctxutil.OrBackground(ctx), defaultGHHostKey{}, host)
}

// WithTargetHost selects a repository target independently of process defaults.
func WithTargetHost(ctx context.Context, host string) context.Context {
	return context.WithValue(ctxutil.OrBackground(ctx), targetGHHostKey{}, host)
}

func requestDefaultGHHost(ctx context.Context) (host string, bound bool) {
	if ctx != nil {
		if host, ok := ctx.Value(defaultGHHostKey{}).(string); ok {
			return host, true
		}
	}
	return DefaultHost(), false
}

// RequestHost prefers the selected target, then GH_HOST, then the request or CLI default.
func RequestHost(ctx context.Context) string {
	if ctx != nil {
		if host, ok := ctx.Value(targetGHHostKey{}).(string); ok {
			return host
		}
	}
	if host := lookupProcessEnv("GH_HOST"); host != "" {
		return host
	}
	host, _ := requestDefaultGHHost(ctx)
	return host
}
