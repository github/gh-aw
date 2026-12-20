//go:build !integration

package safeoutputs

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSafeOutputAuthorizationNamedRepositoryDispatch(t *testing.T) {
	config := authorizationTestConfig(t, map[string]any{
		"dispatch-repository": map[string]any{
			"authorization": authorizationTestAuthority("https://authority.example/a"),
			"notify":        map[string]any{"event_type": "notify", "repository": "owner/repo"},
		},
	})
	require.Equal(t, "local", config.AuthorizationRequirements["notify"].Source)
	target := map[string]any{"dispatch_repository": runtimeSafeOutputBuilder("dispatch_repository")(config)}
	AddSafeOutputAuthorizationRuntimeConfig(target, config)
	tool := target["dispatch_repository"].(map[string]any)["tools"].(map[string]any)["notify"].(map[string]any)
	require.Equal(t, config.AuthorizationRequirements["notify"], tool["authorization"])
	require.Equal(t, "manager", config.AuthorizationCoverage["notify"])
}
