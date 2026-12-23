//go:build !integration

package constants_test

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
)

func TestSpec_Constants_FormattingAndEngines(t *testing.T) {
	assert.Equal(t, "gh aw", constants.CLIExtensionPrefix.String(), "CLIExtensionPrefix should match the documented CLI prefix")
	assert.Equal(t, constants.ExpressionBreakThreshold, constants.LineLength(100), "ExpressionBreakThreshold should match the documented value")
	assert.Equal(t, constants.MaxExpressionLineLength, constants.LineLength(120), "MaxExpressionLineLength should match the documented value")
	tests := []struct {
		name string
		got  constants.EngineName
		want string
	}{
		{name: "default", got: constants.DefaultEngine, want: "copilot"},
		{name: "copilot", got: constants.CopilotEngine, want: "copilot"},
		{name: "claude", got: constants.ClaudeEngine, want: "claude"},
		{name: "codex", got: constants.CodexEngine, want: "codex"},
		{name: "gemini", got: constants.GeminiEngine, want: "gemini"},
		{name: "pi", got: constants.PiEngine, want: "pi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, string(tt.got), "engine identifier should match the README")
		})
	}
}

func TestSpec_Constants_FeatureFlags(t *testing.T) {
	tests := []struct {
		name string
		got  constants.FeatureFlag
		want string
	}{
		{name: "mcp scripts", got: constants.MCPScriptsFeatureFlag, want: "mcp-scripts"},
		{name: "mcp gateway", got: constants.MCPGatewayFeatureFlag, want: "mcp-gateway"},
		{name: "disable xpia prompt", got: constants.DisableXPIAPromptFeatureFlag, want: "disable-xpia-prompt"},
		{name: "difc proxy", got: constants.DIFCProxyFeatureFlag, want: "difc-proxy"},
		{name: "diagnostic logs", got: constants.AwfDiagnosticLogsFeatureFlag, want: "awf-diagnostic-logs"},
		{name: "byok copilot", got: constants.ByokCopilotFeatureFlag, want: "byok-copilot"},
		{name: "integrity reactions", got: constants.IntegrityReactionsFeatureFlag, want: "integrity-reactions"},
		{name: "group concurrency queue", got: constants.GroupConcurrencyQueueFeatureFlag, want: "group-concurrency-queue"},
		{name: "disable sandbox agent", got: constants.DangerouslyDisableSandboxAgentFeatureFlag, want: "dangerously-disable-sandbox-agent"},
		{name: "allow roles read and pull request target", got: constants.DangerouslyAllowRolesReadAndPullRequestTargetFeatureFlag, want: "dangerously-allow-roles-read-and-pull-request-target"},
		{name: "allow all pull request target forks", got: constants.DangerouslyAllowPullRequestTargetForksAllFeatureFlag, want: "dangerously-allow-pull-request-target-forks-all"},
		{name: "gh-aw detection", got: constants.GHAWDetectionFeatureFlag, want: "gh-aw-detection"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, string(tt.got), "feature flag should match the documented value")
		})
	}
}

func TestSpec_Constants_JobAndServerIdentifiers(t *testing.T) {
	jobs := []struct {
		name string
		got  constants.JobName
		want string
	}{
		{name: "agent", got: constants.AgentJobName, want: "agent"},
		{name: "activation", got: constants.ActivationJobName, want: "activation"},
		{name: "pre activation", got: constants.PreActivationJobName, want: "pre_activation"},
		{name: "pre activation compatibility", got: constants.PreActivationHyphenJobName, want: "pre-activation"},
		{name: "detection", got: constants.DetectionJobName, want: "detection"},
		{name: "evals", got: constants.EvalsJobName, want: "evals"},
		{name: "safe outputs", got: constants.SafeOutputsJobName, want: "safe_outputs"},
		{name: "safe outputs compatibility", got: constants.SafeOutputsHyphenJobName, want: "safe-outputs"},
		{name: "upload assets", got: constants.UploadAssetsJobName, want: "upload_assets"},
		{name: "upload code scanning", got: constants.UploadCodeScanningJobName, want: "upload_code_scanning_sarif"},
		{name: "upload coverage", got: constants.UploadCodeCoverageJobName, want: "upload_code_coverage"},
		{name: "conclusion", got: constants.ConclusionJobName, want: "conclusion"},
		{name: "conclusion admission", got: constants.ConclusionAdmissionJobName, want: "conclusion_admission"},
		{name: "unlock", got: constants.UnlockJobName, want: "unlock"},
	}
	for _, tt := range jobs {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got.String(), "job name should match the documented value")
		})
	}
	servers := []struct {
		name string
		got  constants.MCPServerID
		want string
	}{
		{name: "github", got: constants.GitHubMCPServerID, want: "github"},
		{name: "safe outputs", got: constants.SafeOutputsMCPServerID, want: "safeoutputs"},
		{name: "mcp scripts", got: constants.MCPScriptsMCPServerID, want: "mcpscripts"},
		{name: "agentic workflows", got: constants.AgenticWorkflowsMCPServerID, want: "agenticworkflows"},
	}
	for _, tt := range servers {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got.String(), "MCP server ID should match the documented value")
		})
	}
}

func TestSpec_Constants_VersionsAndURLs(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "mcp scripts version", got: constants.MCPScriptsMCPVersion, want: "1.0.0"},
		{name: "registry", got: string(constants.DefaultMCPRegistryURL), want: "https://api.mcp.github.com/v0.1"},
		{name: "public GitHub", got: string(constants.PublicGitHubHost), want: "https://github.com"},
		{name: "Copilot MCP domain", got: constants.GitHubCopilotMCPDomain, want: "api.githubcopilot.com"},
		{name: "engines docs", got: constants.DocsEnginesURL.String(), want: "https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/engines.md"},
		{name: "tools docs", got: constants.DocsToolsURL.String(), want: "https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/tools.md"},
		{name: "GitHub tools docs", got: constants.DocsGitHubToolsURL.String(), want: "https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/tools.md#github-tools-github"},
		{name: "permissions docs", got: constants.DocsPermissionsURL.String(), want: "https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/permissions.md"},
		{name: "network docs", got: constants.DocsNetworkURL.String(), want: "https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/network.md"},
		{name: "sandbox docs", got: constants.DocsSandboxURL.String(), want: "https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/sandbox.md"},
		{name: "membership step", got: constants.CheckMembershipStepID.String(), want: "check_membership"},
		{name: "default Copilot version", got: constants.DefaultCopilotVersion.String(), want: "1.0.115"},
		{name: "OTLP metrics filename", got: constants.OtelMetricsJsonlFilename.String(), want: "otel-metrics.jsonl"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got, "documented constant should retain its exact value")
		})
	}
}

// TestSpec_Constants_AWFVersionGates enforces the explicit version-gate table
// in README.md, "Additional exported constant families".
func TestSpec_Constants_AWFVersionGates(t *testing.T) {
	tests := []struct {
		name string
		got  constants.Version
		want string
	}{
		{name: "private host socket directories", got: constants.AWFPrivateHostSocketDirsMinVersion, want: "v0.29.21"},
		{name: "Databricks OIDC", got: constants.AWFDatabricksOIDCMinVersion, want: "v0.29.21"},
		{name: "Claude Azure OIDC", got: constants.AWFClaudeAzureOIDCMinVersion, want: "v0.29.26"},
		{name: "model routing fallback", got: constants.AWFModelRoutingFallbackMinVersion, want: "v0.29.21"},
		{name: "routing supported efforts", got: constants.AWFRoutingSupportedEffortsMinVersion, want: "v0.29.22"},
		{name: "adaptive routing", got: constants.AWFAdaptiveRoutingMinVersion, want: "v0.29.24"},
		{name: "sub-agent model routing", got: constants.AWFSubagentModelRoutingMinVersion, want: "v0.29.25"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got.String(), "the AWF compatibility gate should match the documented first supported release")
		})
	}
}

func TestSpec_PublicAPI_GetEngineOption(t *testing.T) {
	// The README specifies lookup of configured options, without prescribing
	// particular metadata values or the catalog ordering.
	for _, configured := range constants.EngineOptions {
		t.Run(configured.Value, func(t *testing.T) {
			option := constants.GetEngineOption(configured.Value)
			require.NotNil(t, option, "each configured engine should have an option")
			assert.Equal(t, configured, *option, "lookup should return the configured engine metadata")
		})
	}
	assert.Nil(t, constants.GetEngineOption("not-a-documented-engine"), "an unconfigured engine should return nil")
}

// TestSpec_PublicAPI_GetAllEngineSecretNames checks the deduplicated union
// documented in Public API and Design Decisions. These are metadata names,
// not environment lookups or credential values.
func TestSpec_PublicAPI_GetAllEngineSecretNames(t *testing.T) {
	expectedSet := make(map[string]struct{})
	for _, option := range constants.EngineOptions {
		expectedSet[option.SecretName] = struct{}{}
		for _, alternative := range option.AlternativeSecrets {
			expectedSet[alternative] = struct{}{}
		}
	}
	for _, system := range constants.SystemSecrets {
		expectedSet[system.Name] = struct{}{}
	}
	expected := make([]string, 0, len(expectedSet))
	for name := range expectedSet {
		expected = append(expected, name)
	}
	assert.ElementsMatch(t, expected, constants.GetAllEngineSecretNames(), "the result should include every configured primary, alternative, and system secret name exactly once, in any order")
}

func TestSpec_PublicAPI_GetWorkflowDir(t *testing.T) {
	t.Setenv("GH_AW_WORKFLOWS_DIR", "")
	assert.Equal(t, ".github/workflows", constants.GetWorkflowDir(), "GetWorkflowDir should use the documented default")
	t.Setenv("GH_AW_WORKFLOWS_DIR", "custom/workflows")
	assert.Equal(t, "custom/workflows", constants.GetWorkflowDir(), "GetWorkflowDir should honor the environment at call time")
	t.Setenv("GH_AW_WORKFLOWS_DIR", "other/workflows")
	assert.Equal(t, "other/workflows", constants.GetWorkflowDir(), "GetWorkflowDir should read the current environment on every call")
	dir := filepath.Join("custom", "nested", "workflows")
	t.Setenv("GH_AW_WORKFLOWS_DIR", dir)
	assert.Equal(t, filepath.ToSlash(dir), constants.GetWorkflowDir(), "GetWorkflowDir should normalize native path separators as documented")
}

// TestSpec_PublicAPI_EngineExecutionStepName checks the Public API naming
// contract without inventing an undocumented execution-step grammar.
func TestSpec_PublicAPI_EngineExecutionStepName(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "documented detection step", input: constants.ThreatDetectionExecutionStepName},
		{name: "operation name", input: "spec example operation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := constants.EngineExecutionStepName(tt.input)
			if constants.IsEngineExecutionStepName(tt.input) {
				assert.Equal(t, tt.input, got, "a compliant execution-step name should remain unchanged")
			} else {
				assert.Equal(t, constants.EngineExecutionStepNamePrefix+tt.input, got, "a noncompliant name should receive the documented required prefix")
			}
		})
	}
}

// TestSpec_PublicAPI_IsCompilerOwnedJobName checks the built-in job names
// explicitly identified in the README Constants table.
func TestSpec_PublicAPI_IsCompilerOwnedJobName(t *testing.T) {
	tests := []constants.JobName{
		constants.AgentJobName, constants.ActivationJobName,
		constants.PreActivationJobName, constants.PreActivationHyphenJobName,
		constants.DetectionJobName, constants.EvalsJobName,
		constants.SafeOutputsJobName, constants.SafeOutputsHyphenJobName,
		constants.UploadAssetsJobName, constants.UploadCodeScanningJobName,
		constants.UploadCodeCoverageJobName, constants.ConclusionJobName,
		constants.ConclusionAdmissionJobName, constants.UnlockJobName,
	}
	for _, job := range tests {
		t.Run(job.String(), func(t *testing.T) {
			assert.True(t, constants.IsCompilerOwnedJobName(job.String()), "documented built-in job %q should be compiler owned", job)
		})
	}
}

// TestSpec_Types_SemanticStrings checks String() for the semantic types
// explicitly identified in README Design Decisions.
func TestSpec_Types_SemanticStrings(t *testing.T) {
	tests := []struct {
		name  string
		value interface{ String() string }
		want  string
	}{
		{name: "command prefix", value: constants.CommandPrefix("gh aw"), want: "gh aw"},
		{name: "job name", value: constants.JobName("agent"), want: "agent"},
		{name: "step id", value: constants.StepID("check_membership"), want: "check_membership"},
		{name: "version", value: constants.Version("1.0.115"), want: "1.0.115"},
		{name: "documentation URL", value: constants.DocURL("https://example.com/reference"), want: "https://example.com/reference"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.value.String(), "String should expose the underlying semantic string value")
		})
	}
}

// TestSpec_ThreadSafety_ReadOnlyConfiguration checks README Thread Safety
// using concurrent public lookups without modifying shared configuration.
func TestSpec_ThreadSafety_ReadOnlyConfiguration(t *testing.T) {
	expectedNames := constants.GetAllEngineSecretNames()
	type result struct {
		option *constants.EngineOption
		names  []string
	}
	const workers = 16
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			results <- result{
				option: constants.GetEngineOption("copilot"),
				names:  constants.GetAllEngineSecretNames(),
			}
		})
	}
	wg.Wait()
	close(results)
	for got := range results {
		require.NotNil(t, got.option, "the documented copilot lookup should work during concurrent reads")
		assert.Equal(t, "copilot", got.option.Value, "concurrent reads should preserve the selected engine value")
		assert.ElementsMatch(t, expectedNames, got.names, "concurrent read-only calls should preserve the configured union")
	}
}

// SPEC_AMBIGUITY: The README does not exhaustively identify which semantic
// types implement IsValid or their validation rules.
// SPEC_AMBIGUITY: Execution-step grammar and generated maintenance-job naming
// rules are unspecified; naming tests cover the documented transformation and
// explicit built-in job names without assuming those rules.
