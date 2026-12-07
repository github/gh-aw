//go:build !integration

package cli_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/cli"
)

// TestSpec_Types_NumericID validates the JSON number and string forms documented
// in README.md, "Additional exported symbols (verified 2026-10-06)".
func TestSpec_Types_NumericID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  cli.NumericID
	}{
		{name: "JSON number", input: "42", want: 42},
		{name: "JSON string", input: `"42"`, want: 42},
		{name: "int64 number retains precision", input: "9223372036854775807", want: 9223372036854775807},
		{name: "int64 string retains precision", input: `"9223372036854775807"`, want: 9223372036854775807},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got cli.NumericID
			require.NoError(t, json.Unmarshal([]byte(tt.input), &got), "NumericID should accept the documented integer representation %s", tt.input)
			assert.Equal(t, tt.want, got, "NumericID should preserve the integer identifier in %s", tt.input)
		})
	}
}

// TestSpec_Types_VSCodeSettings enforces the README's additional methods
// contract: unknown JSON fields survive unmarshalling and marshaling.
func TestSpec_Types_VSCodeSettings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
	}{
		{name: "scalar setting", input: `{"specEnforcer.customSetting":"preserved"}`},
		{name: "nested setting", input: `{"specEnforcer.customSetting":{"enabled":true,"values":[1,"two",null]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var settings cli.VSCodeSettings
			require.NoError(t, json.Unmarshal([]byte(tt.input), &settings), "VSCodeSettings should accept an unknown JSON setting")
			encoded, err := json.Marshal(settings)
			require.NoError(t, err, "VSCodeSettings should serialize unknown settings")
			var original, roundTrip map[string]json.RawMessage
			require.NoError(t, json.Unmarshal([]byte(tt.input), &original), "the supplied settings should decode")
			require.NoError(t, json.Unmarshal(encoded, &roundTrip), "the serialized settings should decode")
			for name, value := range original {
				require.Contains(t, roundTrip, name, "an unknown setting should survive serialization")
				assert.JSONEq(t, string(value), string(roundTrip[name]), "the unknown setting value should remain unchanged")
			}
		})
	}
}

// TestSpec_PublicAPI_CommandConstructors validates the commands named in the
// README's additional exported function and symbol tables.
func TestSpec_PublicAPI_CommandConstructors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		new  func() *cobra.Command
	}{
		{name: "models", new: cli.NewModelsCommand},
		{name: "sessions", new: cli.NewSessionsCommand},
		{name: "work", new: cli.NewWorkCommand},
		{name: "format", new: cli.NewFormatCommand},
		{name: "graders", new: cli.NewGradersCommand},
		{name: "json-schema", new: cli.NewJSONSchemaCommand},
		{name: "advisory", new: cli.NewAdvisoryCommand},
		{name: "parse", new: cli.NewParseCommand},
		{name: "edit", new: cli.NewEditCommand},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			command := tt.new()
			require.NotNil(t, command, "the constructor should return the documented %s command", tt.name)
			assert.True(t, command.Name() == tt.name || command.HasAlias(tt.name),
				"the constructor should expose the README's %s command as a name or alias", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ValidateDevelopmentCompileFlags enforces the README's
// "Public API / Functions" contract: omitted defaults are allowed, while
// explicit opt-outs of required development-compile checks are rejected.
func TestSpec_PublicAPI_ValidateDevelopmentCompileFlags(t *testing.T) {
	t.Parallel()
	required := []string{"strict", "staged", "validate", "shellcheck", "models"}
	assert.ElementsMatch(t, required, cli.DryRunRequiredBoolFlags(), "the required development-compile checks should match the documented set")
	enabled := make(map[string]bool, len(required))
	for _, name := range required {
		enabled[name] = true
	}
	tests := []struct {
		name  string
		flags map[string]bool
	}{
		{name: "omitted defaults"},
		{name: "empty explicit flags", flags: map[string]bool{}},
		{name: "required checks explicitly enabled", flags: enabled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, cli.ValidateDevelopmentCompileFlags(true, tt.flags),
				"development compilation should allow %s", tt.name)
		})
	}
	for _, name := range required {
		t.Run("explicit opt-out/"+name, func(t *testing.T) {
			t.Parallel()
			assert.Error(t, cli.ValidateDevelopmentCompileFlags(true, map[string]bool{name: false}),
				"development compilation should reject explicitly disabling required check %q", name)
		})
	}
}

// TestSpec_PublicAPI_GuidedErrorUnwrap validates the README's "Additional
// functions and methods" contract for inspecting the underlying error chain.
func TestSpec_PublicAPI_GuidedErrorUnwrap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		cause     error
		wantTyped bool
	}{
		{name: "sentinel cause", cause: errors.New("documented guided error cause")},
		{name: "typed cause", cause: &strconv.NumError{Func: "ParseInt", Num: "invalid", Err: strconv.ErrSyntax}, wantTyped: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			guided := &cli.GuidedError{Cause: tt.cause}
			assert.Same(t, tt.cause, guided.Unwrap(), "Unwrap should return the underlying Cause")
			require.ErrorIs(t, guided, tt.cause, "errors.Is should find the underlying Cause")
			if tt.wantTyped {
				var got *strconv.NumError
				require.ErrorAs(t, guided, &got, "errors.As should find the underlying typed Cause")
				assert.Same(t, tt.cause, got, "errors.As should expose the original typed error")
			}
		})
	}
}

// TestSpec_PublicAPI_ValidateWorkflowName validates the documented behavior.
// Spec: empty names and names with invalid characters return errors.
func TestSpec_PublicAPI_ValidateWorkflowName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "valid alphanumeric-hyphen name", input: "my-workflow", wantErr: false},
		{name: "valid name with underscores and digits", input: "my_workflow_123", wantErr: false},
		{name: "empty name returns error", input: "", wantErr: true},
		{name: "name with spaces returns error", input: "my workflow", wantErr: true},
		{name: "name with slashes returns error", input: "my/workflow", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := cli.ValidateWorkflowName(tt.input)
			if tt.wantErr {
				assert.Error(t, err, "ValidateWorkflowName(%q) should return an error", tt.input)
			} else {
				require.NoError(t, err, "ValidateWorkflowName(%q) should not return an error", tt.input)
			}
		})
	}
}

// TestSpec_Types_WorkflowRunFlags validates the documented embedded flag layout
// and its flat JSON compatibility contract.
func TestSpec_Types_WorkflowRunFlags(t *testing.T) {
	t.Parallel()
	opts := cli.RunOptions{WorkflowRunFlags: cli.WorkflowRunFlags{
		Verbose: true, EngineOverride: "copilot", RepoOverride: "owner/repo",
		RefOverride: "main", AutoMergePRs: true, Push: true, DryRun: true, Approve: true,
	}}
	assert.True(t, opts.Verbose, "embedded WorkflowRunFlags fields should remain promoted")
	assert.Equal(t, "owner/repo", opts.RepoOverride, "embedded repository override should remain promoted")

	encoded, err := json.Marshal(opts)
	require.NoError(t, err, "RunOptions should serialize with embedded WorkflowRunFlags")
	assert.NotContains(t, string(encoded), "WorkflowRunFlags", "JSON should remain flat rather than nesting the embedded type")
	assert.Contains(t, string(encoded), "RepoOverride", "flat JSON should contain embedded flag fields")

	interactive := cli.RunWorkflowOptions{WorkflowRunFlags: cli.WorkflowRunFlags{DryRun: true}, WorkflowName: "example"}
	assert.True(t, interactive.DryRun, "RunWorkflowOptions should promote embedded workflow flags")
}

// TestSpec_PublicAPI_RPCMessageEntryEffectiveType validates legacy precedence and v2 event fallback.
func TestSpec_PublicAPI_RPCMessageEntryEffectiveType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		entry cli.RPCMessageEntry
		want  string
	}{
		{name: "legacy type takes precedence", entry: cli.RPCMessageEntry{Type: "REQUEST", Event: "rpc_response"}, want: "REQUEST"},
		{name: "v2 request event is normalized", entry: cli.RPCMessageEntry{Event: "rpc_request"}, want: "REQUEST"},
		{name: "v2 response event is normalized", entry: cli.RPCMessageEntry{Event: "rpc_response"}, want: "RESPONSE"},
		{name: "v2 filtered event is normalized", entry: cli.RPCMessageEntry{Event: "difc_filtered"}, want: "DIFC_FILTERED"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.entry.EffectiveType(), "EffectiveType should honor the documented compatibility rule")
		})
	}
}

// TestSpec_PublicAPI_AwInfoGetFirewallVersion validates the documented field-name migration fallback.
func TestSpec_PublicAPI_AwInfoGetFirewallVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		info cli.AwInfo
		want string
	}{
		{name: "new field is preferred", info: cli.AwInfo{AwfVersion: "new", FirewallVersion: "legacy"}, want: "new"},
		{name: "legacy field remains supported", info: cli.AwInfo{FirewallVersion: "legacy"}, want: "legacy"},
		{name: "both absent returns empty", info: cli.AwInfo{}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.info.GetFirewallVersion(), "GetFirewallVersion should follow documented precedence")
		})
	}
}

// TestSpec_PublicAPI_IsCommitSHA validates that IsCommitSHA returns true only for 40-char hex strings.
// Spec: "Returns true if the string is a full Git commit SHA"
func TestSpec_PublicAPI_IsCommitSHA(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		version string
		want    bool
	}{
		{"valid SHA lowercase", "abc123def456789012345678901234567890abcd", true},
		{"valid SHA uppercase", "ABCDEF1234567890123456789012345678901234", true},
		{"valid SHA mixed case", "AbCdEf1234567890123456789012345678901234", true},
		{"invalid - too short", "abc123def456", false},
		{"invalid - too long", "abc123def456789012345678901234567890abcdef", false},
		{"invalid - contains non-hex", "abc123def456789012345678901234567890abcg", false},
		{"invalid - empty", "", false},
		{"invalid - branch name", "main", false},
		{"invalid - version tag", "v1.0.0", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := cli.IsCommitSHA(tt.version)
			assert.Equal(t, tt.want, got, "IsCommitSHA(%q) mismatch", tt.version)
		})
	}
}

// TestSpec_PublicAPI_SetVersionInfo validates that SetVersionInfo stores the version returned by GetVersion.
// Spec: "Sets the version at startup"
func TestSpec_PublicAPI_SetVersionInfo(t *testing.T) {
	original := cli.GetVersion()
	t.Cleanup(func() { cli.SetVersionInfo(original) })

	cli.SetVersionInfo("v99.99.99-spec-test")
	assert.Equal(t, "v99.99.99-spec-test", cli.GetVersion(), "GetVersion should return the value set by SetVersionInfo")
}

// TestSpec_PublicAPI_IsRunningInCI validates that IsRunningInCI returns a bool without panicking.
// Spec: "Detects CI environment"
func TestSpec_PublicAPI_IsRunningInCI(t *testing.T) {
	t.Parallel()
	result := cli.IsRunningInCI()
	_ = result // result is environment-dependent; ensure no panic
}

// TestSpec_Types_ShellType validates the documented ShellType string alias and its constants.
// Spec: ShellType string alias with values "bash", "zsh", "fish", "powershell", "unknown"
func TestSpec_Types_ShellType(t *testing.T) {
	t.Parallel()
	assert.Equal(t, cli.ShellBash, cli.ShellType("bash"), "ShellBash constant should be \"bash\"")
	assert.Equal(t, cli.ShellZsh, cli.ShellType("zsh"), "ShellZsh constant should be \"zsh\"")
	assert.Equal(t, cli.ShellFish, cli.ShellType("fish"), "ShellFish constant should be \"fish\"")
	assert.Equal(t, cli.ShellPowerShell, cli.ShellType("powershell"), "ShellPowerShell constant should be \"powershell\"")
	assert.Equal(t, cli.ShellUnknown, cli.ShellType("unknown"), "ShellUnknown constant should be \"unknown\"")
}

// TestSpec_Constants_CheckState validates the documented normalized CI state values.
func TestSpec_Constants_CheckState(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		actual   cli.CheckState
		expected cli.CheckState
	}{
		{name: "failed", actual: cli.CheckStateFailed, expected: "failed"},
		{name: "pending", actual: cli.CheckStatePending, expected: "pending"},
		{name: "no checks", actual: cli.CheckStateNoChecks, expected: "no_checks"},
		{name: "policy blocked", actual: cli.CheckStatePolicyBlocked, expected: "policy_blocked"},
		{name: "success", actual: cli.CheckStateSuccess, expected: "success"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, tt.actual, "CheckState constant %q should match the README specification", tt.name)
		})
	}
}

// TestSpec_Constants_DockerImages validates the documented default scanner images.
func TestSpec_Constants_DockerImages(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ghcr.io/zizmorcore/zizmor:1.33.1@sha256:ecd3ffe6158de1322e05a044ed43749bee12b1dccb7e1a7859bc6ac4b2a1c516", cli.ZizmorImage, "ZizmorImage should match the README specification")
	assert.Equal(t, "ghcr.io/boostsecurityio/poutine:1.1.6@sha256:722a8e0999b583c1540fe2974e691032b2d9d21b9256a17965132b6bfd0081b0", cli.PoutineImage, "PoutineImage should match the README specification")
	assert.Equal(t, "rhysd/actionlint:1.7.12@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667", cli.ActionlintImage, "ActionlintImage should match the README specification")
	assert.Equal(t, "ghcr.io/vigilant-llc/runner-guard:3.1.5@sha256:2df426ef96d21f1622e05b21329f26bd263fc46110609cefb6afe43457613ac0", cli.RunnerGuardImage, "RunnerGuardImage should match the README specification")
}

// TestSpec_Constants_TimelineEvents validates the documented timeline source and kind values.
func TestSpec_Constants_TimelineEvents(t *testing.T) {
	t.Parallel()
	assert.Equal(t, cli.TimelineSourceGateway, cli.TimelineEventSource("gateway"), "gateway source should match the README specification")
	assert.Equal(t, cli.TimelineSourceFirewall, cli.TimelineEventSource("firewall"), "firewall source should match the README specification")
	assert.Equal(t, cli.TimelineSourceAgent, cli.TimelineEventSource("agent"), "agent source should match the README specification")
	assert.Equal(t, cli.TimelineKindToolCall, cli.TimelineEventKind("tool_call"), "tool-call kind should match the README specification")
	assert.Equal(t, cli.TimelineKindDIFCFiltered, cli.TimelineEventKind("difc_filtered"), "DIFC kind should match the README specification")
	assert.Equal(t, cli.TimelineKindGuardPolicyBlocked, cli.TimelineEventKind("guard_blocked"), "guard-policy kind should match the README specification")
	assert.Equal(t, cli.TimelineKindNetworkAllowed, cli.TimelineEventKind("net_allowed"), "allowed-network kind should match the README specification")
	assert.Equal(t, cli.TimelineKindNetworkBlocked, cli.TimelineEventKind("net_blocked"), "blocked-network kind should match the README specification")
	assert.Equal(t, cli.TimelineKindAgentTurn, cli.TimelineEventKind("agent_turn"), "agent-turn kind should match the README specification")
	assert.Equal(t, cli.TimelineKindAgentToolStart, cli.TimelineEventKind("agent_tool_start"), "agent tool-start kind should match the README specification")
	assert.Equal(t, cli.TimelineKindAgentToolDone, cli.TimelineEventKind("agent_tool_done"), "agent tool-done kind should match the README specification")
}

// TestSpec_Constants_ArtifactSets validates the documented artifact-set values.
func TestSpec_Constants_ArtifactSets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		actual   cli.ArtifactSet
		expected cli.ArtifactSet
	}{
		{name: "activation", actual: cli.ArtifactSetActivation, expected: "activation"},
		{name: "agent", actual: cli.ArtifactSetAgent, expected: "agent"},
		{name: "all", actual: cli.ArtifactSetAll, expected: "all"},
		{name: "detection", actual: cli.ArtifactSetDetection, expected: "detection"},
		{name: "evals", actual: cli.ArtifactSetEvals, expected: "evals"},
		{name: "experiment", actual: cli.ArtifactSetExperiment, expected: "experiment"},
		{name: "firewall", actual: cli.ArtifactSetFirewall, expected: "firewall"},
		{name: "github api", actual: cli.ArtifactSetGitHubAPI, expected: "github-api"},
		{name: "mcp", actual: cli.ArtifactSetMCP, expected: "mcp"},
		{name: "usage", actual: cli.ArtifactSetUsage, expected: "usage"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, tt.actual, "ArtifactSet constant %q should match the README specification", tt.name)
		})
	}
}

// TestSpec_Constants_LogFetchingLimits validates the documented batching,
// concurrency, retention, and cooldown values.
func TestSpec_Constants_LogFetchingLimits(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 100, cli.BatchSize, "BatchSize should match the README specification")
	assert.Equal(t, 100, cli.BatchSizeForAllWorkflows, "BatchSizeForAllWorkflows should match the README specification")
	assert.Equal(t, 90, cli.GitHubActionsRetentionDays, "GitHubActionsRetentionDays should match the README specification")
	assert.Equal(t, 10, cli.MaxConcurrentDownloads, "MaxConcurrentDownloads should match the README specification")
	assert.Equal(t, 500*time.Millisecond, cli.APICallCooldown, "APICallCooldown should match the README specification")
}

// TestSpec_Errors_SentinelsExist validates the two documented sentinel errors.
func TestSpec_Errors_SentinelsExist(t *testing.T) {
	t.Parallel()
	require.Error(t, cli.ErrInterrupted, "ErrInterrupted should be an exported sentinel error")
	require.Error(t, cli.ErrNoArtifacts, "ErrNoArtifacts should be an exported sentinel error")
}

// TestSpec_Constants_WorkflowIDExplanation validates the documented workflow-ID explanation.
func TestSpec_Constants_WorkflowIDExplanation(t *testing.T) {
	t.Parallel()
	assert.Contains(t, cli.WorkflowIDExplanation, "basename", "workflow-ID explanation should describe the Markdown filename basename")
	assert.Contains(t, cli.WorkflowIDExplanation, ".md extension", "workflow-ID explanation should describe removal of the .md extension")
}

// TestSpec_PublicAPI_DetectShell validates DetectShell returns one of the documented ShellType values.
// Spec: "Detects the user's current shell"
func TestSpec_PublicAPI_DetectShell(t *testing.T) {
	t.Parallel()
	shell := cli.DetectShell()
	validShells := []cli.ShellType{cli.ShellBash, cli.ShellZsh, cli.ShellFish, cli.ShellPowerShell, cli.ShellUnknown}
	assert.Contains(t, validShells, shell, "DetectShell should return one of the documented ShellType values")
}

// TestSpec_PublicAPI_ValidEngineNames validates the documented function returns a non-empty list.
// Spec: "Returns the supported engine names for shell completion"
func TestSpec_PublicAPI_ValidEngineNames(t *testing.T) {
	t.Parallel()
	engines := cli.ValidEngineNames()
	assert.NotEmpty(t, engines, "ValidEngineNames should return at least one engine name")
	for _, name := range engines {
		assert.NotEmpty(t, name, "each engine name should be non-empty")
	}
}

// TestSpec_PublicAPI_ValidArtifactSetNames validates the documented function returns known artifact sets.
// Spec: "Returns the valid artifact set name strings"
func TestSpec_PublicAPI_ValidArtifactSetNames(t *testing.T) {
	t.Parallel()
	names := cli.ValidArtifactSetNames()
	assert.NotEmpty(t, names, "ValidArtifactSetNames should return a non-empty list")
	assert.Contains(t, names, "all", "ValidArtifactSetNames should include \"all\"")
}

// TestSpec_PublicAPI_ValidateArtifactSets validates known and unknown artifact sets.
// Spec: "Validates that all provided artifact set names are known"
func TestSpec_PublicAPI_ValidateArtifactSets(t *testing.T) {
	t.Parallel()
	t.Run("known artifact set returns no error", func(t *testing.T) {
		err := cli.ValidateArtifactSets([]string{"all"})
		require.NoError(t, err, "ValidateArtifactSets should not error for known set \"all\"")
	})

	t.Run("unknown artifact set returns error", func(t *testing.T) {
		err := cli.ValidateArtifactSets([]string{"unknown-artifact-set-xyz"})
		assert.Error(t, err, "ValidateArtifactSets should error for unknown artifact set")
	})

	t.Run("empty list returns no error", func(t *testing.T) {
		err := cli.ValidateArtifactSets([]string{})
		require.NoError(t, err, "ValidateArtifactSets should not error for empty list")
	})

	t.Run("every advertised set is valid", func(t *testing.T) {
		for _, name := range cli.ValidArtifactSetNames() {
			require.NoError(t, cli.ValidateArtifactSets([]string{name}), "advertised artifact set %q should be accepted", name)
		}
	})

	t.Run("error lists unrecognized names", func(t *testing.T) {
		unknown := []string{"spec-unknown-one", "spec-unknown-two"}
		err := cli.ValidateArtifactSets(append([]string{"all"}, unknown...))
		require.Error(t, err, "a mixture of known and unknown artifact sets should be rejected")
		for _, name := range unknown {
			assert.Contains(t, err.Error(), name, "the error should identify each unrecognized artifact set")
		}
	})
}

// TestSpec_PublicAPI_ExtractWorkflowDescription validates extraction of the description field.
// Spec: "Extracts the description field from workflow markdown content"
func TestSpec_PublicAPI_ExtractWorkflowDescription(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		content  string
		expected string
	}{
		{
			name:     "extracts description from frontmatter",
			content:  "---\ndescription: My workflow description\n---\n\n# Content",
			expected: "My workflow description",
		},
		{
			name:     "returns empty string when no description field",
			content:  "---\nengine: copilot\n---\n\n# Content",
			expected: "",
		},
		{
			name:     "returns empty string for content without frontmatter",
			content:  "# Just markdown",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := cli.ExtractWorkflowDescription(tt.content)
			assert.Equal(t, tt.expected, result, "ExtractWorkflowDescription mismatch for %q", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ExtractWorkflowEngine validates extraction of the engine field.
// Spec: "Extracts the engine field from workflow markdown content"
func TestSpec_PublicAPI_ExtractWorkflowEngine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		content  string
		expected string
	}{
		{
			name:     "extracts engine in string format",
			content:  "---\nengine: copilot\n---\n\n# Content",
			expected: "copilot",
		},
		{
			name:     "returns empty string when no engine field",
			content:  "---\ndescription: My workflow\n---\n\n# Content",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := cli.ExtractWorkflowEngine(tt.content)
			assert.Equal(t, tt.expected, result, "ExtractWorkflowEngine mismatch for %q", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ExtractWorkflowPrivate validates extraction of the private flag.
// Spec: "Returns true if the workflow is marked private"
func TestSpec_PublicAPI_ExtractWorkflowPrivate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		content  string
		expected bool
	}{
		{
			name:     "returns true when private: true",
			content:  "---\nprivate: true\n---\n\n# Content",
			expected: true,
		},
		{
			name:     "returns false when private: false",
			content:  "---\nprivate: false\n---\n\n# Content",
			expected: false,
		},
		{
			name:     "returns false when no private field",
			content:  "---\nengine: copilot\n---\n\n# Content",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := cli.ExtractWorkflowPrivate(tt.content)
			assert.Equal(t, tt.expected, result, "ExtractWorkflowPrivate mismatch for %q", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ResolveArtifactFilter validates that ResolveArtifactFilter expands aliases.
// Spec: "Expands artifact set aliases to concrete artifact names"
func TestSpec_PublicAPI_ResolveArtifactFilter(t *testing.T) {
	t.Parallel()
	t.Run("all returns nil meaning no filter applied", func(t *testing.T) {
		result := cli.ResolveArtifactFilter([]string{"all"})
		assert.Nil(t, result, "\"all\" should return nil (no filter — download all artifacts)")
	})

	t.Run("empty list returns nil meaning no filter applied", func(t *testing.T) {
		result := cli.ResolveArtifactFilter([]string{})
		assert.Nil(t, result, "empty input should return nil (no filter — download all artifacts)")
	})

	t.Run("non-all named set expands to concrete artifact list", func(t *testing.T) {
		sets := cli.ValidArtifactSetNames()
		for _, s := range sets {
			if s == "all" {
				continue
			}
			result := cli.ResolveArtifactFilter([]string{s})
			assert.NotNil(t, result, "artifact set %q should expand to a concrete list", s)
			assert.NotEmpty(t, result, "artifact set %q should expand to at least one artifact name", s)
			break
		}
	})
}

// TestSpec_PublicAPI_UpdateFieldInFrontmatter validates the documented frontmatter field update.
// Spec: "Sets a field in frontmatter YAML"
func TestSpec_PublicAPI_UpdateFieldInFrontmatter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		content       string
		fieldName     string
		fieldValue    string
		wantErr       bool
		checkContains string
	}{
		{
			name:          "updates existing field",
			content:       "---\ndescription: old description\n---\n\n# Content",
			fieldName:     "description",
			fieldValue:    "new description",
			wantErr:       false,
			checkContains: "new description",
		},
		{
			name:          "adds new field when absent",
			content:       "---\nengine: copilot\n---\n\n# Content",
			fieldName:     "description",
			fieldValue:    "my workflow",
			wantErr:       false,
			checkContains: "my workflow",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := cli.UpdateFieldInFrontmatter(tt.content, tt.fieldName, tt.fieldValue)
			if tt.wantErr {
				assert.Error(t, err, "UpdateFieldInFrontmatter should return error for %q", tt.name)
				return
			}
			require.NoError(t, err, "UpdateFieldInFrontmatter should not error for %q", tt.name)
			assert.Contains(t, result, tt.checkContains, "result should contain updated value for %q", tt.name)
		})
	}
}

// TestSpec_PublicAPI_SetFieldInOnTrigger validates the documented on: trigger field update.
// Spec: "Sets a field inside the on: trigger block"
func TestSpec_PublicAPI_SetFieldInOnTrigger(t *testing.T) {
	t.Parallel()
	t.Run("sets field inside existing on: block", func(t *testing.T) {
		content := "---\ndescription: my workflow\non:\n    push: true\n---\n\n# Content"
		result, err := cli.SetFieldInOnTrigger(content, "schedule", "daily")
		require.NoError(t, err, "SetFieldInOnTrigger should not error with existing on: block")
		assert.Contains(t, result, "schedule", "result should contain the new field in the on: block")
	})
}

// TestSpec_PublicAPI_RemoveFieldFromOnTrigger validates the documented on: trigger field removal.
// Spec: "Removes a field from the on: trigger block"
func TestSpec_PublicAPI_RemoveFieldFromOnTrigger(t *testing.T) {
	t.Parallel()
	t.Run("removes field from existing on: block", func(t *testing.T) {
		content := "---\ndescription: my workflow\non:\n    schedule: daily\n    push: true\n---\n\n# Content"
		result, err := cli.RemoveFieldFromOnTrigger(content, "schedule")
		require.NoError(t, err, "RemoveFieldFromOnTrigger should not error for valid content")
		assert.NotContains(t, result, "schedule:", "result should not contain removed field")
		assert.Contains(t, result, "push", "result should retain other on: fields")
	})

	t.Run("no-op when field is not present", func(t *testing.T) {
		content := "---\ndescription: my workflow\non:\n    push: true\n---\n\n# Content"
		result, err := cli.RemoveFieldFromOnTrigger(content, "schedule")
		require.NoError(t, err, "RemoveFieldFromOnTrigger should not error when field absent")
		assert.Contains(t, result, "push", "result should retain existing on: fields")
	})
}

// TestSpec_PublicAPI_UpdateScheduleInOnBlock validates the documented schedule update.
// Spec: "Updates the cron schedule in the on: block"
func TestSpec_PublicAPI_UpdateScheduleInOnBlock(t *testing.T) {
	t.Parallel()
	t.Run("updates existing schedule expression", func(t *testing.T) {
		content := "---\ndescription: my workflow\non:\n    schedule:\n    - cron: 0 9 * * 1-5\n---\n\n# Content"
		result, err := cli.UpdateScheduleInOnBlock(content, "0 10 * * 1-5")
		require.NoError(t, err, "UpdateScheduleInOnBlock should not error for valid content")
		assert.Contains(t, result, "0 10 * * 1-5", "result should contain the updated cron expression")
	})
}

// SPEC_AMBIGUITY: README.md documents health calculations only at a high level.
// Exact empty-run defaults, trend windows, threshold inclusivity, and aggregate
// weighting are unspecified, so specification tests do not prescribe them.

// SPEC_AMBIGUITY: The README does not define whether frontmatter editing creates
// missing frontmatter or on: blocks, or returns errors when they are absent.
// Only edits inside existing frontmatter and on: blocks are asserted here.

// TestSpec_PublicAPI_FileTrackerTrackDeletedRollback enforces the README's
// Additional functions and methods contract: a tracked deletion can be restored
// through either rollback API. TrackModified captures the original bytes.
func TestSpec_PublicAPI_FileTrackerTrackDeletedRollback(t *testing.T) {
	tests := []struct {
		name     string
		rollback func(*cli.FileTracker, bool) error
	}{
		{name: "modified files rollback", rollback: (*cli.FileTracker).RollbackModifiedFiles},
		{name: "all files rollback", rollback: (*cli.FileTracker).RollbackAllFiles},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			specFileTrackerRepository(t)
			const path = "specification.txt"
			original := []byte("original specification evidence\n")
			require.NoError(t, os.WriteFile(path, original, 0o600), "the original file should be created")
			tracker := cli.NewFileTracker()
			tracker.TrackModified(path)
			require.NoError(t, os.Remove(path), "the tracked file should be removed")
			tracker.TrackDeleted(path)

			require.NoError(t, tt.rollback(tracker, false), "rollback should restore the tracked deleted file")
			restored, err := os.ReadFile(path)
			require.NoError(t, err, "the deleted file should exist after rollback")
			assert.Equal(t, original, restored, "rollback should restore the exact original file contents")
		})
	}
}

// TestSpec_PublicAPI_FileTrackerTrackDeletedStaging enforces the documented
// TrackDeleted/StageAllFiles contract using a temporary local Git repository.
func TestSpec_PublicAPI_FileTrackerTrackDeletedStaging(t *testing.T) {
	git := specFileTrackerRepository(t)
	const path = "specification.txt"
	require.NoError(t, os.WriteFile(path, []byte("tracked specification\n"), 0o600), "the baseline file should be created")
	git("add", "--", path)
	git("commit", "--quiet", "-m", "Add specification fixture")
	tracker := cli.NewFileTracker()
	tracker.TrackModified(path)
	require.NoError(t, os.Remove(path), "the tracked baseline file should be deleted")
	tracker.TrackDeleted(path)

	require.NoError(t, tracker.StageAllFiles(false), "StageAllFiles should stage a deletion marked with TrackDeleted")
	assert.Equal(t, "D\tspecification.txt\n", git("diff", "--cached", "--name-status", "--", path),
		"the local Git index should record the tracked file deletion")
}

func specFileTrackerRepository(t *testing.T) func(...string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	hooks := filepath.Join(root, "empty-hooks")
	require.NoError(t, os.Mkdir(hooks, 0o700), "the local repository should have an empty hooks directory")
	git := func(args ...string) string {
		t.Helper()
		options := []string{
			"-c", "core.hooksPath=" + hooks,
			"-c", "commit.gpgsign=false",
			"-c", "user.name=Specification Tests",
			"-c", "user.email=spec-tests@example.invalid",
		}
		cmd := exec.Command("git", append(options, args...)...)
		cmd.Dir = root
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "local git %v should succeed: %s", args, output)
		return string(output)
	}
	git("-c", "init.templateDir=", "init", "--quiet")
	return git
}

// SPEC_AMBIGUITY: TrackDeleted does not specify how original bytes are obtained
// after removal. Tests explicitly snapshot with TrackModified before deletion;
// they do not assume recovery from Git history or an already missing file.
