//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
	"github.com/goccy/go-yaml"
)

func TestCollectExplicitlyDisabledTools(t *testing.T) {
	tools := map[string]any{
		"bash":       false,
		"edit":       true,
		"github":     false,
		"web-fetch":  nil,
		"custom-mcp": map[string]any{"command": "server"},
	}
	expected := map[string]struct{}{"bash": {}, "github": {}}
	if actual := toolconfig.Disabled(tools); !reflect.DeepEqual(actual, expected) {
		t.Fatalf("toolconfig.Disabled() = %#v, want %#v", actual, expected)
	}
}

func TestBuildCopilotSDKToolConfigPreservesTriState(t *testing.T) {
	tests := []struct {
		name         string
		workflowData *WorkflowData
		args         []string
		capabilities copilotSDKToolCapabilities
		permissions  []string
		disabled     []string
	}{
		{
			name: "absent tools remain unavailable",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true},
				Tools:  NewTools(map[string]any{}),
			},
			capabilities: copilotSDKToolCapabilities{},
			permissions:  []string{"read"},
		},
		{
			name: "explicit false remains distinguishable from absence",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true},
				Tools: &Tools{
					BashDisabled: true,
					ExplicitlyDisabledTools: map[string]struct{}{
						"bash": {}, "cli-proxy": {}, "edit": {}, "github": {}, "web-fetch": {},
					},
				},
			},
			capabilities: copilotSDKToolCapabilities{},
			permissions:  []string{"read"},
			disabled:     []string{"bash", "cli-proxy", "edit", "github", "web-fetch"},
		},
		{
			name: "enabled tools map to permissions and capabilities",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true},
				Tools: NewTools(map[string]any{
					"bash":       []any{"*"},
					"edit":       true,
					"web-fetch":  nil,
					"web-search": nil,
					"github":     map[string]any{},
					"cli-proxy":  true,
				}),
			},
			args: []string{
				"--allow-tool", "write",
				"--allow-tool", "web-fetch",
				"--allow-tool", "shell",
				"--allow-tool", "github",
			},
			capabilities: copilotSDKToolCapabilities{
				Bash: true, Edit: true, MCP: true, CLIProxy: true,
			},
			permissions: []string{"github", "read", "shell", "web-fetch", "write"},
		},
		{
			name: "LSP MCP tools enable SDK MCP capability",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true},
				Tools:  &ToolsConfig{LSP: lsp.Resolved{MCPExtensions: map[string]string{".ts": "typescript"}}},
			},
			args: []string{
				"--allow-tool", "lsp(list_symbols)",
				"--allow-tool", "lsp(get_symbol)",
				"--allow-tool", "lsp(find_symbol)",
				"--allow-tool", "lsp(find_references)",
			},
			capabilities: copilotSDKToolCapabilities{MCP: true},
			permissions:  []string{"lsp(find_references)", "lsp(find_symbol)", "lsp(get_symbol)", "lsp(list_symbols)", "read"},
		},
		{
			name: "empty bash allowlist is explicitly disabled",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true},
				Tools:  &Tools{Bash: &BashToolConfig{AllowedCommands: []string{}}, BashDisabled: true},
			},
			capabilities: copilotSDKToolCapabilities{},
			permissions:  []string{"read"},
			disabled:     []string{"bash"},
		},
		{
			name: "web-search hidden for older pinned Copilot CLI",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true, Version: "1.0.86"},
				Tools: NewTools(map[string]any{
					"web-search": nil,
				}),
			},
			capabilities: copilotSDKToolCapabilities{},
			permissions:  []string{"read"},
		},
		{
			// Default-tool resolution re-adds a "github" entry for steering issue comments
			// even when the author explicitly set github: false. The SDK contract must still
			// honor the explicit refusal and keep MCP/github out of the visible capabilities.
			name: "explicit github false stays disabled despite steering issue comments re-adding github",
			workflowData: &WorkflowData{
				Engine: &EngineConfig{CopilotSDK: true},
				Tools: &Tools{
					GitHub:                  &GitHubToolConfig{Allowed: GitHubAllowedTools{"issue_read"}, ReadOnly: true},
					ExplicitlyDisabledTools: map[string]struct{}{"github": {}},
				},
			},
			capabilities: copilotSDKToolCapabilities{},
			permissions:  []string{"read"},
			disabled:     []string{"github"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := buildCopilotSDKToolConfig(NewMainEngineRun(tt.workflowData), tt.args)
			if config.Version != copilotSDKToolConfigVersion {
				t.Fatalf("Version = %d, want %d", config.Version, copilotSDKToolConfigVersion)
			}
			if !reflect.DeepEqual(config.Capabilities, tt.capabilities) {
				t.Errorf("Capabilities = %#v, want %#v", config.Capabilities, tt.capabilities)
			}
			if !reflect.DeepEqual(config.Permissions.AllowedTools, tt.permissions) {
				t.Errorf("AllowedTools = %#v, want %#v", config.Permissions.AllowedTools, tt.permissions)
			}
			if !reflect.DeepEqual(config.ExplicitlyDisabledTools, tt.disabled) {
				t.Errorf("ExplicitlyDisabledTools = %#v, want %#v", config.ExplicitlyDisabledTools, tt.disabled)
			}
		})
	}
}

func TestBuildCopilotSDKToolConfigDynamicWorkflows(t *testing.T) {
	enabled, disabled := true, false
	for _, tt := range []struct {
		name    string
		setting *bool
		want    bool
	}{
		{name: "default"},
		{name: "enabled", setting: &enabled, want: true},
		{name: "disabled", setting: &disabled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{CopilotSDK: true, DynamicWorkflows: tt.setting}}
			config := buildCopilotSDKToolConfig(NewMainEngineRun(data), nil)
			if config.Capabilities.DynamicWorkflows != tt.want {
				t.Errorf("DynamicWorkflows = %v, want %v", config.Capabilities.DynamicWorkflows, tt.want)
			}
			expected := []string{"read"}
			if tt.want {
				expected = append(expected, "workflow")
			}
			if !reflect.DeepEqual(config.Permissions.AllowedTools, expected) {
				t.Errorf("AllowedTools = %#v, want %#v", config.Permissions.AllowedTools, expected)
			}
		})
	}
}

func TestBuildCopilotSDKToolConfigJSONOnlyForSDKMode(t *testing.T) {
	workflowData := &WorkflowData{
		Engine: &EngineConfig{CopilotSDK: false},
		Tools:  NewTools(map[string]any{"edit": true}),
	}

	if actual := buildCopilotSDKToolConfigJSON(NewMainEngineRun(workflowData), []string{"--allow-tool", "write"}); actual != "" {
		t.Fatalf("buildCopilotSDKToolConfigJSON() = %q, want empty string outside SDK mode", actual)
	}

}

func TestBuildCopilotSDKToolConfigIncludesAggregateToolCallLimit(t *testing.T) {
	config := buildCopilotSDKToolConfig(NewMainEngineRun(&WorkflowData{
		Engine:  &EngineConfig{CopilotSDK: true},
		Budgets: budgets.Config{MaxToolCalls: "24"},
	}), nil)
	if config.MaxToolCalls != "24" {
		t.Fatalf("MaxToolCalls = %q, want %q", config.MaxToolCalls, "24")
	}
}

func TestValidateCopilotSDKEngineArgs(t *testing.T) {
	tests := []struct {
		name      string
		config    *EngineConfig
		wantError string
	}{
		{name: "SDK permission flag", config: &EngineConfig{CopilotSDK: true, Args: []string{"--allow-tool", "write"}}, wantError: "cannot override Copilot SDK tool permissions"},
		{name: "SDK equals permission flag", config: &EngineConfig{CopilotSDK: true, Args: []string{"--excluded-tools=bash"}}, wantError: "cannot override Copilot SDK tool permissions"},
		{name: "SDK unrelated flag", config: &EngineConfig{CopilotSDK: true, Args: []string{"--no-custom-instructions"}}},
		{name: "SDK URL opt-in", config: &EngineConfig{CopilotSDK: true, Args: []string{"--allow-all-urls"}}},
		{name: "SDK URL denial alone", config: &EngineConfig{CopilotSDK: true, Args: []string{"--deny-url", "https://example.com"}}},
		{name: "SDK conflicting URL flags", config: &EngineConfig{CopilotSDK: true, Args: []string{"--allow-all-urls", "--deny-url", "https://example.com"}}, wantError: "cannot combine --allow-all-urls with --deny-url"},
		{name: "SDK conflicting equals URL flag", config: &EngineConfig{CopilotSDK: true, Args: []string{"--deny-url=https://example.com", "--allow-all-urls"}}, wantError: "cannot combine --allow-all-urls with --deny-url"},
		{name: "SDK URL opt-in with runtime args", config: &EngineConfig{CopilotSDK: true, Args: []string{"--allow-all-urls", "${{ inputs.extra }}"}}, wantError: "actions expressions in built-in Copilot SDK sidecar arguments"},
		{name: "SDK runtime args without opt-in", config: &EngineConfig{CopilotSDK: true, Args: []string{"${{ inputs.extra }}"}}, wantError: "actions expressions in built-in Copilot SDK sidecar arguments"},
		{name: "SDK equals URL opt-in", config: &EngineConfig{CopilotSDK: true, Args: []string{"--allow-all-urls=false"}}, wantError: "does not support --allow-all-urls=<value>"},
		{name: "SDK expression agent", config: &EngineConfig{CopilotSDK: true, Agent: "${{ inputs.agent }}"}, wantError: "actions expressions in built-in Copilot SDK sidecar arguments"},
		{name: "custom SDK driver expressions remain compatible", config: &EngineConfig{CopilotSDK: true, Driver: "custom-driver", Args: []string{"${{ inputs.extra }}"}}},
		{name: "custom SDK driver URL flags remain compatible", config: &EngineConfig{CopilotSDK: true, Driver: "custom-driver", Args: []string{"--allow-all-urls", "--deny-url", "https://example.com"}}},
		{name: "CLI permission flag remains compatible", config: &EngineConfig{CopilotSDK: false, Args: []string{"--allow-tool", "write"}}},
		{name: "CLI URL flags remain compatible", config: &EngineConfig{Args: []string{"--allow-all-urls", "--deny-url", "https://example.com"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCopilotSDKEngineArgs(&WorkflowData{Engine: tt.config})
			if tt.wantError != "" && (err == nil || !strings.Contains(err.Error(), tt.wantError)) {
				t.Fatalf("validateCopilotSDKEngineArgs() error = %v, want %q", err, tt.wantError)
			}
			if tt.wantError == "" && err != nil {
				t.Fatalf("validateCopilotSDKEngineArgs() error = %v, want nil", err)
			}
		})
	}
}

func TestCopilotSDKCompiledURLPermissions(t *testing.T) {
	const workflow = `---
on: workflow_dispatch
engine:
  id: copilot
  copilot-sdk: true
  args: %s
network:
  allowed: [defaults, example.com]
  blocked: [blocked.example.com]
sandbox:
  agent: awf
tools:
  bash: ["curl:*"]
---

# SDK URL permission contract
`
	var defaultAllowed, defaultBlocked, optInAllowed, optInBlocked []string
	for _, tt := range []struct {
		name      string
		args      string
		agent     string
		bash      string
		extra     string
		want      string
		wantError string
	}{
		{name: "default", args: `[]`, want: "reject"},
		{name: "opt in", args: `["--allow-all-urls"]`, want: "approve-once"},
		{name: "quoted agent remains data", args: `[]`, agent: `  agent: 'x"],"--allow-all-urls","--deny-url'` + "\n", want: "reject"},
		{name: "literal denial", args: `["--deny-url=https://blocked.example"]`, want: "reject"},
		{name: "not a flag after delimiter", args: `["--", "--allow-all-urls"]`, want: "reject"},
		{name: "expression agent", args: `[]`, agent: `  agent: "${{ inputs.agent }}"` + "\n", wantError: "sidecar arguments"},
		{name: "expression bash", args: `[]`, bash: `"${{ inputs.command }}"`, wantError: "sidecar arguments"},
		{name: "expression arg without opt in", args: `["${{ inputs.extra }}"]`, wantError: "sidecar arguments"},
		{name: "expression arg with opt in", args: `["--allow-all-urls", "${{ inputs.extra }}"]`, wantError: "sidecar arguments"},
		{name: "expression max tool calls", args: `[]`, extra: "max-tool-calls: ${{ inputs.calls }}\n", wantError: "tool configuration"},
		{name: "conflicting denial", args: `["--allow-all-urls", "--deny-url", "https://blocked.example"]`, wantError: "cannot combine"},
		{name: "equals opt in", args: `["--allow-all-urls=true"]`, wantError: "does not support --allow-all-urls=<value>"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler(WithSkipValidation(true))
			source := fmt.Sprintf(workflow, tt.args)
			source = strings.Replace(source, "  args:", tt.agent+"  args:", 1)
			if tt.bash != "" {
				source = strings.Replace(source, `"curl:*"`, `"curl:*", `+tt.bash, 1)
			}
			source = strings.Replace(source, "network:\n", tt.extra+"network:\n", 1)
			data, err := compiler.ParseWorkflowString(source, "sdk-url-permissions.md")
			if err != nil {
				t.Fatal(err)
			}
			compiled, err := compiler.CompileToYAML(data, "sdk-url-permissions.md")
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("validation error = %v, want %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var generated struct {
				Jobs map[string]struct {
					Steps []struct {
						Name string            `yaml:"name"`
						Env  map[string]string `yaml:"env"`
						Run  string            `yaml:"run"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			if err := yaml.Unmarshal([]byte(compiled), &generated); err != nil {
				t.Fatal(err)
			}
			var env map[string]string
			var run string
			for _, step := range generated.Jobs["agent"].Steps {
				if step.Name == copilotExecutionStepName {
					env = step.Env
					run = step.Run
					break
				}
			}
			if env == nil {
				t.Fatal("compiled workflow is missing the Copilot execution step")
			}
			if !strings.Contains(run, `awf --config `) {
				t.Fatal("compiled Copilot execution step does not invoke AWF")
			}
			allowed := firewallDomainRules(t, run, "allowDomains")
			blocked := firewallDomainRules(t, run, "blockDomains")
			if !slices.Contains(allowed, "example.com") || !slices.Contains(blocked, "blocked.example.com") {
				t.Fatalf("generated AWF rules: allowed = %v, blocked = %v", allowed, blocked)
			}
			if tt.name == "default" {
				defaultAllowed, defaultBlocked = allowed, blocked
			}
			if tt.name == "opt in" {
				optInAllowed, optInBlocked = allowed, blocked
			}
			cmd := nodejstest.Command(t, nodejstest.Fixture(t, "copilot_sdk_url_permissions.cjs"), env["GH_AW_COPILOT_SDK_SERVER_ARGS"], env["GH_AW_COPILOT_SDK_TOOL_CONFIG"], tt.want, t.TempDir())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("compiled SDK URL permission check failed: %v\n%s", err, out)
			}
		})
	}
	if defaultAllowed != nil && optInAllowed != nil && (!slices.Equal(optInAllowed, defaultAllowed) || !slices.Equal(optInBlocked, defaultBlocked)) {
		t.Errorf("URL opt-in changed AWF rules: allowed = %v, blocked = %v; default allowed = %v, blocked = %v", optInAllowed, optInBlocked, defaultAllowed, defaultBlocked)
	}
}

func TestCopilotSDKEditDefaults(t *testing.T) {
	for _, tt := range []struct {
		name, settings, imported string
		wantEdit                 bool
	}{
		{"comments", "safe-outputs: {add-comment: {}}", "", false},
		{"review", "safe-outputs: {submit-pull-request-review: {}}", "", false},
		{"pull request", "safe-outputs: {create-pull-request: {}}", "", true},
		{"push", "safe-outputs: {push-to-pull-request-branch: {}}", "", true},
		{"asset", "safe-outputs: {upload-asset: {}}", "", true},
		{"artifact", "safe-outputs: {upload-artifact: {}}", "", true},
		{"issue attachment", "safe-outputs: {create-issue: {}}", "", true},
		{"issue update attachment", "safe-outputs: {update-issue: {}}", "", true},
		{"no attachments", "safe-outputs: {create-issue: {max-issue-artifacts: 0}}", "", false},
		{"issue artifact", "safe-outputs: {create-issue-artifact: {}}", "", true},
		{"pull request artifact", "safe-outputs: {create-pull-request-artifact: {}}", "", true},
		{"post action", "steps:\n  - uses: actions/cache@v6.1.0\n    with: {key: reports, path: reports}", "", true},
		{"masking steps", "secret-masking:\n  steps:\n    - run: cat report.txt", "", true},
		{"structural diff", "tools: {lsp: {languages: [go], structural-diffs: true}}", "", true},
		{"writable mount", "sandbox: {agent: {mounts: ['/host:/reports:rw']}}", "", true},
		{"mounted server", "mcp-servers:\n  reports:\n    container: reports\n    mounts: ['/reports:/reports:ro']", "", true},
		{"custom script", "safe-outputs:\n  scripts:\n    publish:\n      description: Publish report\n      script: return 1", "", true},
		{"custom driver", "engine: {id: copilot, driver: review.cjs}", "", true},
		{"workflow cache", "cache: {key: reports, path: /tmp/gh-aw/agent}", "", true},
		{"cache memory", "tools: {cache-memory: true}", "", true},
		{"repo", "tools: {repo-memory: true}", "", true},
		{"drive", "tools: {drive-memory: true}", "", true},
		{"post step", "post-steps:\n  - run: cat report.txt", "", true},
		{"no shell", "tools: {bash: false, cli-proxy: false}", "", true},
		{"restricted shell", "tools: {bash: [cat]}", "", true},
		{"enabled", "tools: {edit: true}", "", true},
		{"disabled", "tools: {edit: false, cache-memory: true}", "", false},
		{"import enabled", "", "edit: true", true},
		{"import disabled", "tools: {cache-memory: true}", "edit: false", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			settings := tt.settings
			if tt.imported != "" {
				shared := "---\ntools:\n  " + tt.imported + "\n---\n"
				if err := os.WriteFile(filepath.Join(dir, "shared.md"), []byte(shared), 0600); err != nil {
					t.Fatal(err)
				}
				settings += "\nimports: [./shared.md]"
			}
			if !strings.Contains(settings, "safe-outputs:") {
				settings += "\nsafe-outputs: {add-comment: {}}"
			}
			if !strings.Contains(settings, "engine:") {
				settings += "\nengine: {id: copilot, copilot-sdk: true}"
			}
			source := "---\non: workflow_dispatch\n" + settings + "\n---\n# Review\n"
			data, err := NewCompiler(WithSkipValidation(true)).ParseWorkflowString(source, filepath.Join(dir, "review.md"))
			if err != nil {
				t.Fatal(err)
			}
			run := NewMainEngineRun(data)
			config := buildCopilotSDKToolConfig(run, NewCopilotEngine().computeCopilotToolArguments(run))
			if config.Capabilities.Edit != tt.wantEdit || slices.Contains(config.Permissions.AllowedTools, "write") != tt.wantEdit {
				t.Errorf("want edit and write %t, got %+v", tt.wantEdit, config)
			}
			if config.Capabilities.Bash != (tt.name != "no shell") {
				t.Errorf("unexpected shell capability: %+v", config)
			}
		})
	}
}

func TestCopilotSDKExplicitEditDisableOverridesDriveMemory(t *testing.T) {
	workflowData := &WorkflowData{
		Engine: &EngineConfig{CopilotSDK: true},
		Tools: &Tools{
			ExplicitlyDisabledTools: map[string]struct{}{"edit": {}},
			Memory:                  memory.Config{Drive: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{ID: "notes"}}}},
		},
	}

	toolArgs := NewCopilotEngine().computeCopilotToolArguments(NewMainEngineRun(workflowData))
	if len(toolArgs) != 0 {
		t.Fatalf("computeCopilotToolArguments() = %#v, want no write permission", toolArgs)
	}
	config := buildCopilotSDKToolConfig(NewMainEngineRun(workflowData), toolArgs)
	if config.Capabilities.Edit {
		t.Fatal("Capabilities.Edit = true, want false for explicitly disabled edit")
	}
}

func TestCopilotSDKExpressionDiagnosticsDoNotExposeValues(t *testing.T) {
	const workflow = `---
on: workflow_dispatch
engine:
  id: copilot
  copilot-sdk: true
%s
network:
  allowed: [defaults]
tools:
  bash: [%s]
%s
---
# SDK diagnostics
`
	for _, tt := range []struct {
		name, engine, bash, extra, location, example string
	}{
		{"agent", `  agent: "${{ inputs.sensitive_agent }}"`, `"curl:*"`, "", "engine.agent", "engine.agent: reviewer"},
		{"arg", `  args: ["--other", "${{ inputs.sensitive_arg }}"]`, `"curl:*"`, "", "engine.args[1]", `engine.args: ["--no-custom-instructions"]`},
		{"bash", "", `"${{ inputs.sensitive_command }}"`, "", "check tools.bash", `tools: {bash: ["curl:*"]}`},
		{"budget", "", `"curl:*"`, "max-tool-calls: ${{ inputs.sensitive_budget }}", "max-tool-calls", "max-tool-calls: 100"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler(WithSkipValidation(true))
			data, err := compiler.ParseWorkflowString(fmt.Sprintf(workflow, tt.engine, tt.bash, tt.extra), "sdk-diagnostics.md")
			if err != nil {
				t.Fatal(err)
			}
			_, err = compiler.CompileToYAML(data, "sdk-diagnostics.md")
			if err == nil || !strings.Contains(err.Error(), tt.location) || !strings.Contains(err.Error(), tt.example) {
				t.Fatalf("validation error = %v, want location %q and example %q", err, tt.location, tt.example)
			}
			if strings.Contains(err.Error(), "sensitive_") {
				t.Fatalf("validation error exposes input value: %v", err)
			}
		})
	}
}

func TestCopilotSDKWebFetchContractFixtureMatchesCompiler(t *testing.T) {
	const workflowMarkdown = `---
on: workflow_dispatch
permissions:
  contents: read
safe-outputs:
  create-issue: false
engine:
  id: copilot
  copilot-sdk: true
tools:
  bash: false
  cli-proxy: false
  edit: false
  github: false
  web-fetch:
---

# SDK web fetch contract fixture
`
	compiler := NewCompiler(WithSkipValidation(true))
	workflowData, err := compiler.ParseWorkflowString(workflowMarkdown, "sdk-web-fetch-contract.md")
	if err != nil {
		t.Fatalf("ParseWorkflowString() error = %v", err)
	}

	var fixture struct {
		ServerArgs []string             `json:"serverArgs"`
		ToolConfig copilotSDKToolConfig `json:"toolConfig"`
	}
	fixtureJSON, err := os.ReadFile("../../actions/setup/js/testdata/copilot_sdk_web_fetch_contract.json")
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if err := json.Unmarshal(fixtureJSON, &fixture); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	copilotArgs, toolArgs := NewCopilotEngine().buildCopilotArgs(NewMainEngineRun(workflowData))
	var contractArgs []string
	for index := 0; index < len(copilotArgs); index++ {
		switch copilotArgs[index] {
		case "--disable-builtin-mcps", "--no-ask-user":
			contractArgs = append(contractArgs, copilotArgs[index])
		case "--allow-tool", "--deny-tool":
			if index+1 < len(copilotArgs) {
				contractArgs = append(contractArgs, copilotArgs[index], copilotArgs[index+1])
				index++
			}
		}
	}
	if !reflect.DeepEqual(contractArgs, fixture.ServerArgs) {
		t.Errorf("compiler server args = %#v, want fixture %#v", contractArgs, fixture.ServerArgs)
	}
	actualConfig := buildCopilotSDKToolConfig(NewMainEngineRun(workflowData), toolArgs)
	if !reflect.DeepEqual(actualConfig, fixture.ToolConfig) {
		t.Errorf("compiler tool config = %#v, want fixture %#v", actualConfig, fixture.ToolConfig)
	}
}
