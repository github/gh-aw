//go:build !integration

package constants

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/semver"
)

func TestDocumentedDefaultPins(t *testing.T) {
	t.Parallel()

	path := "../../docs/src/content/docs/reference/enterprise-configuration.md"
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("This revision defaults to AWF `%s` and MCP gateway `%s`.", DefaultFirewallVersion, DefaultMCPGatewayVersion)
	if !strings.Contains(string(content), want) {
		t.Errorf("%s must state the compiler defaults: %s", path, want)
	}
}

func TestDefaultCLIMCPVersions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		got  Version
		want Version
	}{
		{"Claude Code", DefaultClaudeCodeVersion, "2.1.352"},
		{"Copilot CLI", DefaultCopilotVersion, "1.0.115"},
		{"Copilot SDK", DefaultCopilotSDKVersion, "1.0.16"},
		{"Codex", DefaultCodexVersion, "0.179.0"},
		{"Gemini CLI", DefaultGeminiVersion, "0.64.0"},
		{"Agy CLI", DefaultAgyVersion, "1.3.6"},
		{"Pi CLI", DefaultPiVersion, "1.10.0"},
		{"GitHub MCP Server", DefaultGitHubMCPServerVersion, "v2.4.1"},
		{"Model routing fallback and endpoints", AWFModelRoutingFallbackMinVersion, "v0.29.21"},
		{"Model routing supported efforts", AWFRoutingSupportedEffortsMinVersion, "v0.29.22"},
		{"Adaptive routing", AWFAdaptiveRoutingMinVersion, "v0.29.24"},
		{"Sub-agent model routing", AWFSubagentModelRoutingMinVersion, "v0.29.25"},
		{"OpenAI WIF", AWFOpenAIWIFMinVersion, "v0.29.21"},
		{"Claude Azure OIDC", AWFClaudeAzureOIDCMinVersion, "v0.29.26"},
		{"Router", DefaultRouterVersion, "0.1.3"},
		{"Router image release", AWFRouterReleaseImageMinVersion, "v0.28.62"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.got != tt.want {
				t.Fatalf("%s default version = %q, want %q", tt.name, tt.got, tt.want)
			}
		})
	}
}

func TestDefaultFirewallVersionSupportsFeatureGates(t *testing.T) {
	t.Parallel()

	version := string(DefaultFirewallVersion)
	if !semver.IsValid(version) {
		t.Fatalf("invalid default firewall version: %q", version)
	}
	for _, gate := range []Version{
		AWFModelRoutingFallbackMinVersion,
		AWFRoutingSupportedEffortsMinVersion,
		AWFAdaptiveRoutingMinVersion,
		AWFSubagentModelRoutingMinVersion,
		AWFOpenAIWIFMinVersion,
		AWFClaudeAzureOIDCMinVersion,
		AWFRouterReleaseImageMinVersion,
	} {
		if !semver.IsValid(string(gate)) || semver.Compare(version, string(gate)) < 0 {
			t.Errorf("default firewall version %s does not satisfy feature gate %s", version, gate)
		}
	}
}

func TestDefaultCopilotChecksumsSHA256(t *testing.T) {
	t.Parallel()

	const expected = "ed34c70ab8194027aae48a728f80952fc10889bf4d81f21313b359acc8a8d034"
	if DefaultCopilotChecksumsSHA256 != expected {
		t.Fatalf("DefaultCopilotChecksumsSHA256 = %q, want the reviewed v1.0.115 manifest digest %q", DefaultCopilotChecksumsSHA256, expected)
	}
}

func TestDefaultPlaywrightCLIVersionOutsideCooldownWindow(t *testing.T) {
	t.Parallel()
	const (
		expectedVersion    Version = "0.1.27"
		publishedAtRFC3339         = "2026-12-17T23:35:03Z"
		minReleaseAge              = 72 * time.Hour
	)

	if DefaultPlaywrightCLIVersion != expectedVersion {
		t.Fatalf("DefaultPlaywrightCLIVersion = %q, want %q; update this test metadata when changing the pinned default", DefaultPlaywrightCLIVersion, expectedVersion)
	}

	publishedAt, err := time.Parse(time.RFC3339Nano, publishedAtRFC3339)
	if err != nil {
		t.Fatalf("parse publishedAtRFC3339: %v", err)
	}

	age := time.Since(publishedAt)
	if age < minReleaseAge {
		t.Fatalf("@playwright/cli@%s is only %s old, but Playwright CLI installs enforce a %s npm release-age cooldown", DefaultPlaywrightCLIVersion, age.Round(time.Second), minReleaseAge)
	}
}
