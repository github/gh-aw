package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var mcpServerPolicyLog = logger.New("workflow:mcp_server_policy_validation")

// validateMCPServersAllowedByPolicy enforces the optional compile-time allowlist
// of custom MCP server names (GHAW_POLICY_MCP_SERVERS_ALLOWED). It covers servers
// declared in `mcp-servers`, as custom `tools` entries, and through imports.
// gh-aw-managed built-in tools (for example `github` or `playwright`) are not
// custom servers and are outside this policy. The check is by name only; it does
// not verify what a permitted name launches or connects to.
func validateMCPServersAllowedByPolicy(tools *Tools, workflowName string) error {
	allowed, restricted, err := compilerenv.ResolvePolicyMCPServersAllowed()
	if err != nil {
		return err
	}
	if !restricted {
		return nil
	}
	return checkMCPServersAgainstAllowlist(tools, workflowName, allowed)
}

func checkMCPServersAgainstAllowlist(tools *Tools, workflowName string, allowed []string) error {
	if tools == nil {
		return nil
	}
	declared := map[string]struct{}{}
	for name := range tools.Custom {
		declared[name] = struct{}{}
	}
	for name := range tools.ShadowedMCPServers {
		declared[name] = struct{}{}
	}
	for name := range tools.ResolvedMCPServers {
		declared[name] = struct{}{}
	}
	var denied []string
	for name := range declared {
		if !slices.Contains(allowed, name) {
			denied = append(denied, name)
		}
	}
	if len(denied) == 0 {
		mcpServerPolicyLog.Printf("Custom MCP servers satisfy policy: workflow=%s declared=%d", workflowName, len(declared))
		return nil
	}
	slices.Sort(denied)
	return fmt.Errorf("custom MCP server(s) %s are not permitted by %s in workflow %q; permitted names: %s. Remove the server or ask the policy owner to approve its name",
		strings.Join(denied, ", "), compilerenv.PolicyMCPServersAllowed, workflowName, strings.Join(allowed, ", "))
}
