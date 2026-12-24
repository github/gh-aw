package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/require"
)

func TestInlineSubAgentDeclarations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.md")
	shared := "# Shared\n\n## agent: `helper`\nHelp.\n\n## agent: `broken`\n---\nmodel: [\n---\nBad.\n"
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), "shared.md"), []byte(shared), 0600))
	source := "---\non: issues\nstrict: false\nimports: [shared.md]\nengine: copilot\n---\n# Review\n\n" +
		"## agent: `review`\n---\nname: reviewer\nmodel: gpt-5.6-luna\ndescription: Check\n---\nReview.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	var baseline string
	for _, fromFile := range []bool{true, false} {
		c := NewCompiler()
		// Match the string API's prompt transport before comparing lock bytes.
		c.inlinePrompt = true
		var data *WorkflowData
		var err error
		warnings := testutil.CaptureStderr(t, func() {
			if fromFile {
				data, err = c.ParseWorkflowFile(path)
			} else {
				data, err = c.ParseWorkflowString(source, path)
			}
		})
		require.NoError(t, err)
		require.Contains(t, warnings, `sub-agent "broken": could not parse frontmatter`)
		require.Len(t, data.SubAgents, 3)
		require.Equal(t, []parser.SubAgentModel{{Name: "review", Model: "gpt-5.6-luna"}}, data.SubAgentModels)
		require.Equal(t, []inlineSubAgentRoutingInfo{
			{name: "review", role: "reviewer", model: "gpt-5.6-luna", description: "Check", body: "Review."},
			{name: "helper", role: "helper", body: "Help."},
		}, inlineSubAgentRoutingMetadata(workflowEngineSettings(data)))
		yaml, err := c.CompileToYAML(data, path)
		require.NoError(t, err)
		if fromFile {
			baseline = yaml
		} else {
			require.Equal(t, baseline, yaml) //nolint:testifylint // Lock bytes, including key order, must match.
		}
		data.Engine.ID = "codex"
		require.Equal(t, "review", inlineSubAgentRoutingMetadata(workflowEngineSettings(data))[0].role)
		data.SubAgents[0].Content = "---\nmodel: auto\n---\nChanged."
		data.SubAgents[1] = parser.InlineSubAgent{Name: "direct", Content: "Direct."}
		require.Equal(t, []inlineSubAgentRoutingInfo{
			{name: "review", role: "review", model: "auto", body: "Changed."},
			{name: "direct", role: "direct", body: "Direct."},
		}, inlineSubAgentRoutingMetadata(workflowEngineSettings(data)))
	}
}

func TestBuildAWFConfigJSON_SubAgentRoutingPolicy(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot", ModelRouting: &CopilotModelRoutingConfig{
			Goal: "cost", Mode: "balanced", AllowedModels: []string{"gpt-6-sol"},
		}},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: "v0.28.33"}},
		ModelPolicy: modelpolicy.Resolved{
			Aliases: map[string][]string{"small": {"copilot/*haiku*"}},
			Blocked: []string{"gpt-5.4-mini"},
		},
		SubAgentModels: []parser.SubAgentModel{
			{Name: "concrete", Model: "claude-haiku-4.5"},
			{Name: "alias", Model: "small"},
			{Name: "blocked", Model: "gpt-5.4-mini"},
		},
	}
	build := func() map[string]any {
		t.Helper()
		configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
			EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data),
		})
		require.NoError(t, err)
		require.NoError(t, validateAWFConfigJSON(configJSON))
		var config map[string]any
		require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
		return config["apiProxy"].(map[string]any)
	}

	proxy := build()
	require.NotContains(t, proxy["routing"].(map[string]any), "candidateModels")
	require.Equal(t, []any{"github-copilot/gpt-6-sol"}, proxy["allowedModels"])

	setRoutingCandidateModelsProxyImage(data, "0.28.33")
	proxy = build()
	require.Equal(t, []any{"github-copilot/gpt-6-sol"}, proxy["routing"].(map[string]any)["candidateModels"])
	require.NotContains(t, proxy, "allowedModels", "candidates and sub-agent models must not become a request allow list")
	require.Equal(t, []any{"gpt-5.4-mini"}, proxy["disallowedModels"])
	models := routingModels{workflowEngineSettings(data), data.SubAgentModels}
	routing := bindInlineRouting(models.run, "", nil)
	warnings := routing.subAgentModelPolicyWarnings(models, nil, data.ModelPolicy.Blocked)
	require.Equal(t, []string{`sub-agent "blocked" model "gpt-5.4-mini" is outside models.allowed or models.blocked (or resolves to no models); AWF will reject its requests`}, warnings)

	warnings = routing.subAgentModelPolicyWarnings(models, []string{"gpt-6-sol", "claude-haiku-4.5"}, data.ModelPolicy.Blocked)
	require.Len(t, warnings, 1)
	require.Contains(t, warnings[0], `sub-agent "blocked"`)

	setRoutingCandidateModelsProxyImage(data, "0.28.31")
	proxy = build()
	require.NotContains(t, proxy["routing"].(map[string]any), "candidateModels")
	require.Equal(t, []any{"github-copilot/gpt-6-sol"}, proxy["allowedModels"])
	stderr := testutil.CaptureStderr(t, func() {
		warnRoutedSubAgentModels((&Compiler{}).report.Warning, nil, routingModels{workflowEngineSettings(data), data.SubAgentModels})
	})
	require.Contains(t, stderr, "configured image is older or its version is unknown")
	setRoutingCandidateModelsProxyImage(data, "latest")
	require.False(t, apiProxySupportsRoutingCandidateModelsWithCache(workflowEngineSettings(data), nil))

	setRoutingCandidateModelsProxyImage(data, "0.28.33")
	data.Network.Firewall.Version = "v0.28.31"
	proxy = build()
	require.NotContains(t, proxy["routing"].(map[string]any), "candidateModels")
	require.Equal(t, []any{"github-copilot/gpt-6-sol"}, proxy["allowedModels"])
	stderr = testutil.CaptureStderr(t, func() {
		warnRoutedSubAgentModels((&Compiler{}).report.Warning, nil, routingModels{workflowEngineSettings(data), data.SubAgentModels})
	})
	require.Contains(t, stderr, "sub-agent models are limited to engine.model-routing.allowed-models")
}

func setRoutingCandidateModelsProxyImage(data *WorkflowData, version string) {
	if data.Sandbox.Agent == nil {
		data.Sandbox.Agent = &AgentSandboxConfig{}
	}
	if data.Sandbox.Agent.Images == nil {
		data.Sandbox.Agent.Images = make(map[string]string)
	}
	data.Sandbox.Agent.Images[awfImageRoleAPIProxy] = "ghcr.io/github/gh-aw-firewall/api-proxy:" + version + "@sha256:" + strings.Repeat("a", 64)
}

func TestRoutedInlineSubAgentModelsAreRetainedAndWarned(t *testing.T) {
	source := filepath.Join(t.TempDir(), "routed.md")
	shared := filepath.Join(filepath.Dir(source), "shared.md")
	require.NoError(t, os.WriteFile(shared, []byte("# Shared\n\n## agent: `imported`\n---\nmodel: gpt-5.6-luna\n---\nWork.\n"), 0600))
	agentDir := filepath.Join(filepath.Dir(source), ".github", "agents")
	require.NoError(t, os.MkdirAll(agentDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(agentDir, "external.md"), []byte("---\nmodel: claude-sonnet-4.6\n---\nWork.\n"), 0600))
	content := `---
on: issues
permissions:
  contents: read
strict: false
imports:
  - shared.md
  - .github/agents/external.md
engine:
  id: copilot
  model-routing:
    goal: cost
    mode: balanced
    allowed-models: [gpt-6-sol]
sandbox:
  agent:
    id: awf
    version: v0.28.33
models:
  blocked: [gpt-5.4-mini]
---
# Routed workflow

## agent: ` + "`concrete`" + `
---
model: claude-haiku-4.5
---
Work.

## agent: ` + "`alias`" + `
---
model: small
---
Work.

## agent: ` + "`blocked`" + `
---
model: gpt-5.4-mini
---
Work.
`
	require.NoError(t, os.WriteFile(source, []byte(content), 0600))
	compiler := NewCompiler()
	var data *WorkflowData
	var err error
	stderr := testutil.CaptureStderr(t, func() {
		data, err = compiler.ParseWorkflowFile(source)
	})
	require.NoError(t, err)
	require.Equal(t, []parser.SubAgentModel{
		{Name: "concrete", Model: "claude-haiku-4.5"},
		{Name: "alias", Model: "small"},
		{Name: "blocked", Model: "gpt-5.4-mini"},
		{Name: "imported", Model: "gpt-5.6-luna"},
		{Name: "external.md", Model: "claude-sonnet-4.6"},
	}, data.SubAgentModels)
	require.Contains(t, stderr, `sub-agent "blocked" model "gpt-5.4-mini"`)
	require.Contains(t, stderr, "configured image is older or its version is unknown")
	require.GreaterOrEqual(t, compiler.BatchReport().WarningCount, 1)
	setRoutingCandidateModelsProxyImage(data, "0.28.33")
	configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
		EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data),
	})
	require.NoError(t, err)
	require.Contains(t, configJSON, `"candidateModels":["github-copilot/gpt-6-sol"]`)
	require.NotContains(t, configJSON, `"allowedModels"`)
	require.Contains(t, configJSON, `"disallowedModels":["gpt-5.4-mini"]`)
}

func TestModelRoutingCandidateExpressionsAndImportedCandidates(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{
			ID: "copilot",
			ModelRouting: &CopilotModelRoutingConfig{
				Goal: "cost", Mode: "balanced", AllowedModels: []string{"gpt-6-sol"},
			},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: "v0.28.33"}},
	}
	data.Engine = mergeImportedModelRoutingConfigs(data.Engine, []string{
		`{"id":"copilot","model-routing":{"goal":"cost","mode":"economy","allowed-models":["claude-haiku-4.5","${{ inputs.extra-model }}"]}}`,
	}, false)
	setRoutingCandidateModelsProxyImage(data, "0.28.33")

	configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
		EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data),
	})
	require.NoError(t, err)
	require.NoError(t, validateAWFConfigJSON(configJSON))
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	apiProxy := config["apiProxy"].(map[string]any)
	require.Equal(t, []any{
		"github-copilot/gpt-6-sol",
		"github-copilot/claude-haiku-4.5",
		"github-copilot/${{ inputs.extra-model }}",
	}, apiProxy["routing"].(map[string]any)["candidateModels"])
	require.Equal(t, map[string]any{"goal": "cost", "mode": "balanced"}, apiProxy["routing"].(map[string]any)["objective"])

	_, _, err = intersectModelRoutingPolicy(
		[]modelRoutingCandidateGroup{{Name: "${{ inputs.extra-model }}", Patterns: []string{"github-copilot/${{ inputs.extra-model }}"}}},
		[]string{"gpt-6-sol"}, nil, false,
	)
	require.ErrorContains(t, err, "cannot be checked against models.allowed or models.blocked")
}

func TestImportedWorkflowModelRoutingCandidatesAreMerged(t *testing.T) {
	dir := t.TempDir()
	shared := filepath.Join(dir, "shared.md")
	source := filepath.Join(dir, "routed.md")
	require.NoError(t, os.WriteFile(shared, []byte(`---
engine:
  id: copilot
  model-routing:
    goal: cost
    mode: economy
    allowed-models: [claude-haiku-4.5]
---
# Shared workflow
`), 0600))
	require.NoError(t, os.WriteFile(source, []byte(`---
on:
  workflow_dispatch:
    inputs:
      model:
        type: string
        required: true
strict: false
imports:
  - shared.md
engine:
  id: copilot
  model-routing:
    goal: cost
    mode: balanced
    allowed-models: ["${{ inputs.model }}", gpt-6-sol]
sandbox:
  agent:
    id: awf
    version: v0.28.33
---
# Routed workflow
`), 0600))

	data, err := NewCompiler().ParseWorkflowFile(source)
	require.NoError(t, err)
	require.Equal(t, []string{"${{ inputs.model }}", "gpt-6-sol", "claude-haiku-4.5"}, data.Engine.ModelRouting.AllowedModels)
	setRoutingCandidateModelsProxyImage(data, "0.28.33")

	configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
		EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data),
	})
	require.NoError(t, err)
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	require.Equal(t, []any{
		"github-copilot/${{ inputs.model }}",
		"github-copilot/gpt-6-sol",
		"github-copilot/claude-haiku-4.5",
	}, config["apiProxy"].(map[string]any)["routing"].(map[string]any)["candidateModels"])
}

func TestImportedWorkflowModelRoutingOmittedAllowedModelsMeansAnyModel(t *testing.T) {
	routingImport := func(allowedModels string) string {
		content := "---\nengine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: robust\n"
		if allowedModels != "" {
			content += "    allowed-models: " + allowedModels + "\n"
		}
		return content + "---\n# Shared routing\n"
	}
	tests := []struct {
		name          string
		mainRouting   string
		imports       map[string]string
		importOrder   []string
		expectedModel []string
	}{
		{
			name:          "main omits allowed-models, import lists models",
			mainRouting:   "  model-routing:\n    goal: cost\n    mode: economy\n",
			imports:       map[string]string{"routing.md": routingImport("[claude-sonnet-5]")},
			importOrder:   []string{"routing.md"},
			expectedModel: nil,
		},
		{
			name:          "main lists models, import omits allowed-models",
			mainRouting:   "  model-routing:\n    goal: cost\n    mode: economy\n    allowed-models: [gpt-6-sol]\n",
			imports:       map[string]string{"routing.md": routingImport("")},
			importOrder:   []string{"routing.md"},
			expectedModel: nil,
		},
		{
			name:          "main without routing, omitted import before listed import",
			imports:       map[string]string{"omitted.md": routingImport(""), "listed.md": routingImport("[claude-sonnet-5]")},
			importOrder:   []string{"omitted.md", "listed.md"},
			expectedModel: nil,
		},
		{
			name:          "main without routing, listed import before omitted import",
			imports:       map[string]string{"omitted.md": routingImport(""), "listed.md": routingImport("[claude-sonnet-5]")},
			importOrder:   []string{"listed.md", "omitted.md"},
			expectedModel: nil,
		},
		{
			name:          "main without routing, import lists models",
			imports:       map[string]string{"routing.md": routingImport("[claude-sonnet-5]")},
			importOrder:   []string{"routing.md"},
			expectedModel: []string{"claude-sonnet-5"},
		},
		{
			name:          "main and import list models",
			mainRouting:   "  model-routing:\n    goal: cost\n    mode: economy\n    allowed-models: [gpt-6-sol]\n",
			imports:       map[string]string{"routing.md": routingImport("[claude-sonnet-5, gpt-6-sol]")},
			importOrder:   []string{"routing.md"},
			expectedModel: []string{"gpt-6-sol", "claude-sonnet-5"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.imports {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0600))
			}
			var importsYAML strings.Builder
			for _, name := range tt.importOrder {
				importsYAML.WriteString("  - " + name + "\n")
			}
			source := filepath.Join(dir, "routed.md")
			require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\npermissions:\n  contents: read\n  copilot-requests: write\nstrict: false\nimports:\n"+
				importsYAML.String()+"engine:\n  id: copilot\n"+tt.mainRouting+"---\n# Routed workflow\n"), 0600))

			data, err := NewCompiler().ParseWorkflowFile(source)
			require.NoError(t, err)
			require.NotNil(t, data.Engine.ModelRouting)
			require.Equal(t, tt.expectedModel, data.Engine.ModelRouting.AllowedModels)
			setRoutingCandidateModelsProxyImage(data, "0.28.33")

			configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
				EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data),
			})
			require.NoError(t, err)
			var config map[string]any
			require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
			routing := config["apiProxy"].(map[string]any)["routing"].(map[string]any)
			if tt.expectedModel == nil {
				require.NotContains(t, routing, "candidateModels")
				return
			}
			expected := make([]any, 0, len(tt.expectedModel))
			for _, model := range tt.expectedModel {
				expected = append(expected, "github-copilot/"+model)
			}
			require.Equal(t, expected, routing["candidateModels"])
		})
	}
}
