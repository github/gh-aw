//go:build !integration

package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunListDomains_NoWorkflows(t *testing.T) {
	// Change to a temp directory with no workflows
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err, "Failed to get current directory")
	err = os.Chdir(tmpDir)
	require.NoError(t, err, "Failed to change to temp directory")
	defer os.Chdir(originalDir) //nolint:errcheck

	// Create the .github/workflows directory but with no markdown files
	err = os.MkdirAll(".github/workflows", 0755)
	require.NoError(t, err, "Failed to create workflows directory")

	t.Run("no workflows text output", func(t *testing.T) {
		err := RunListDomains(false)
		require.NoError(t, err, "RunListDomains should not error with no workflows")
	})

	t.Run("no workflows JSON output", func(t *testing.T) {
		err := RunListDomains(true)
		require.NoError(t, err, "RunListDomains should not error with no workflows in JSON mode")
	})
}

func TestRunListDomains_WithWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err, "Failed to get current directory")
	err = os.Chdir(tmpDir)
	require.NoError(t, err, "Failed to change to temp directory")
	defer os.Chdir(originalDir) //nolint:errcheck

	err = os.MkdirAll(".github/workflows", 0755)
	require.NoError(t, err, "Failed to create workflows directory")

	// Write a workflow file with network config
	workflowContent := `---
on: workflow_dispatch
engine: copilot
network:
  allowed:
    - github
    - node
---
# Test Workflow
Do something.
`
	workflowPath := filepath.Join(".github", "workflows", "test-workflow.md")
	err = os.WriteFile(workflowPath, []byte(workflowContent), 0600)
	require.NoError(t, err, "Failed to write workflow file")
	err = os.WriteFile(filepath.Join(".github", "workflows", "docs.md"), []byte("# Workflow documentation\n"), 0600)
	require.NoError(t, err, "Failed to write documentation file")

	t.Run("text output", func(t *testing.T) {
		err := RunListDomains(false)
		require.NoError(t, err, "RunListDomains should not error")
	})

	t.Run("JSON output", func(t *testing.T) {
		// Capture stdout by redirecting
		err := RunListDomains(true)
		require.NoError(t, err, "RunListDomains JSON should not error")
	})
}

func TestRunListDomainsReturnsErrorForUnresolvableWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(tmpDir))
	defer os.Chdir(originalDir) //nolint:errcheck

	require.NoError(t, os.MkdirAll(".github/workflows", 0755))
	require.NoError(t, os.WriteFile(filepath.Join(".github", "workflows", "01-valid.md"), []byte(`---
on: workflow_dispatch
engine: copilot
---
# Valid workflow
`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(".github", "workflows", "02-invalid.md"), []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
sandbox:
  agent:
    args:
      - --allow-domains=extra.example.com
---
# Invalid workflow
`), 0600))

	err = RunListDomains(true)
	require.ErrorContains(t, err, "resolve domains for")
	require.ErrorContains(t, err, "02-invalid.md")
}

func TestRunWorkflowDomains_JSONOutput(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err, "Failed to get current directory")
	err = os.Chdir(tmpDir)
	require.NoError(t, err, "Failed to change to temp directory")
	defer os.Chdir(originalDir) //nolint:errcheck

	err = os.MkdirAll(".github/workflows", 0755)
	require.NoError(t, err, "Failed to create workflows directory")

	workflowContent := `---
on: workflow_dispatch
engine: copilot
network:
  allowed:
    - github
  blocked:
    - malicious.example.com
---
# Test
`
	workflowPath := filepath.Join(".github", "workflows", "my-workflow.md")
	err = os.WriteFile(workflowPath, []byte(workflowContent), 0600)
	require.NoError(t, err, "Failed to write workflow file")

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() {
		os.Stdout = oldStdout
		r.Close()
		w.Close()
	})
	os.Stdout = w

	err = RunWorkflowDomains("my-workflow", true)
	require.NoError(t, err, "RunWorkflowDomains JSON should not error")
	require.NoError(t, w.Close())
	os.Stdout = oldStdout

	output, err := io.ReadAll(r)
	require.NoError(t, err)
	var detail WorkflowDomainsDetail
	require.NoError(t, json.Unmarshal(output, &detail))
	assert.Equal(t, "my-workflow", detail.Workflow)
	assert.Equal(t, "copilot", detail.Engine)
	assert.Contains(t, detail.GetAllowedDomains(), "github.com")
	assert.Equal(t, []string{"malicious.example.com"}, detail.GetBlockedDomains())
}

func TestRunWorkflowDomainsMatchesEmittedBehaviorFirewall(t *testing.T) {
	goose, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "shared", "goose.md"))
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "goose.md"), goose, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "extra.md"), []byte(`---
network:
  allowed: [imported.example.com]
  blocked: [blocked.example.com]
---
`), 0600))
	path := filepath.Join(dir, "test.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: write
engine:
  id: goose
model: copilot/gpt-5.4
max-ai-credits: 5
network:
  allowed: []
  blocked: ["npm.pkg.github.com, blocked.example.com"]
runtimes:
  python:
    version: "3.12"
imports: [goose.md, extra.md]
---
Run the test.
`), 0600))

	require.NoError(t, workflow.NewCompiler().CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "test.lock.yml"))
	require.NoError(t, err)
	compiled := string(lock)
	configEnd := strings.Index(compiled, `> "${RUNNER_TEMP}/gh-aw/awf-config.json"`)
	require.NotEqual(t, -1, configEnd)
	printf := `printf '%s\n' "`
	configStart := strings.LastIndex(compiled[:configEnd], printf)
	require.NotEqual(t, -1, configStart)
	config := strings.ReplaceAll(compiled[configStart:configEnd], `\"`, `"`)
	rules := func(field string) []string {
		t.Helper()
		match := regexp.MustCompile(`"` + field + `"\s*:\s*(\[[^\]]*\])`).FindStringSubmatch(config)
		require.Len(t, match, 2)
		var result []string
		require.NoError(t, json.Unmarshal([]byte(match[1]), &result))
		return result
	}

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() {
		os.Stdout = oldStdout
		r.Close()
		w.Close()
	})
	os.Stdout = w
	err = RunWorkflowDomains(path, true)
	require.NoError(t, w.Close())
	os.Stdout = oldStdout
	require.NoError(t, err)
	output, err := io.ReadAll(r)
	require.NoError(t, err)
	var detail WorkflowDomainsDetail
	require.NoError(t, json.Unmarshal(output, &detail))
	assert.Equal(t, "goose", detail.Engine)
	assert.ElementsMatch(t, rules("allowDomains"), detail.AllowedDomains)
	assert.ElementsMatch(t, rules("blockDomains"), detail.BlockedDomains)
	assert.Subset(t, detail.AllowedDomains, []string{"github.com", "release-assets.githubusercontent.com", "imported.example.com", "pypi.org"})
	assert.Subset(t, detail.BlockedDomains, []string{"npm.pkg.github.com", "blocked.example.com"})
	assert.NotContains(t, detail.AllowedDomains, "api.githubcopilot.com")
}

func TestRunWorkflowDomainsMatchesDurableClaudeFirewall(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "durable.md")
	source := `---
on: workflow_dispatch
engine:
  id: claude
  env:
    GEMINI_API_BASE_URL: https://gemini-api.example.com
  durable: {}
network:
  allowed: []
---
Run the test.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	require.NoError(t, workflow.NewCompiler().CompileWorkflow(path))

	lock, err := os.ReadFile(filepath.Join(dir, "durable.lock.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), "gemini-api.example.com")

	_, allowed, _, err := extractWorkflowDomainConfig(path)
	require.NoError(t, err)
	assert.Contains(t, allowed, "gemini-api.example.com")
}

func TestRunWorkflowDomains_TextOutput(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err, "Failed to get current directory")
	err = os.Chdir(tmpDir)
	require.NoError(t, err, "Failed to change to temp directory")
	defer os.Chdir(originalDir) //nolint:errcheck

	err = os.MkdirAll(".github/workflows", 0755)
	require.NoError(t, err, "Failed to create workflows directory")

	workflowContent := `---
on: workflow_dispatch
engine: copilot
network:
  allowed:
    - github
---
# Test
`
	workflowPath := filepath.Join(".github", "workflows", "my-workflow.md")
	err = os.WriteFile(workflowPath, []byte(workflowContent), 0600)
	require.NoError(t, err, "Failed to write workflow file")

	err = RunWorkflowDomains("my-workflow", false)
	require.NoError(t, err, "RunWorkflowDomains text should not error")
}

func TestWorkflowDomainsDetail_JSONMarshaling(t *testing.T) {
	tests := []struct {
		name     string
		buckets  DomainBuckets
		expected string
	}{
		{
			name: "populated lists",
			buckets: DomainBuckets{
				AllowedDomains: []string{"api.github.com", "github.com"},
				BlockedDomains: []string{"malicious.example.com"},
			},
			expected: `{"workflow":"my-workflow","engine":"copilot","allowed_domains":["api.github.com","github.com"],"blocked_domains":["malicious.example.com"]}`,
		},
		{
			name: "empty lists",
			buckets: DomainBuckets{
				AllowedDomains: []string{},
				BlockedDomains: []string{},
			},
			expected: `{"workflow":"my-workflow","engine":"copilot","allowed_domains":[],"blocked_domains":[]}`,
		},
		{
			name:     "nil lists",
			expected: `{"workflow":"my-workflow","engine":"copilot","allowed_domains":null,"blocked_domains":null}`,
		},
		{
			name: "allowed only",
			buckets: DomainBuckets{
				AllowedDomains: []string{"api.github.com"},
			},
			expected: `{"workflow":"my-workflow","engine":"copilot","allowed_domains":["api.github.com"],"blocked_domains":null}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			detail := WorkflowDomainsDetail{
				Workflow:      "my-workflow",
				Engine:        "copilot",
				DomainBuckets: tt.buckets,
			}
			jsonBytes, err := json.Marshal(detail)
			require.NoError(t, err)
			assert.JSONEq(t, tt.expected, string(jsonBytes))

			var decoded WorkflowDomainsDetail
			require.NoError(t, json.Unmarshal(jsonBytes, &decoded))
			assert.Equal(t, detail, decoded)
			assert.Equal(t, tt.buckets.AllowedDomains, decoded.GetAllowedDomains())
			assert.Equal(t, tt.buckets.BlockedDomains, decoded.GetBlockedDomains())
		})
	}
}

func TestWorkflowDomainsSummary_JSONMarshaling(t *testing.T) {
	summary := WorkflowDomainsSummary{
		Workflow: "my-workflow",
		Engine:   "copilot",
		Allowed:  10,
		Blocked:  2,
	}

	jsonBytes, err := json.MarshalIndent(summary, "", "  ")
	require.NoError(t, err, "Should marshal WorkflowDomainsSummary to JSON")

	jsonStr := string(jsonBytes)
	assert.Contains(t, jsonStr, `"workflow": "my-workflow"`, "JSON should contain workflow name")
	assert.Contains(t, jsonStr, `"engine": "copilot"`, "JSON should contain engine")
	assert.Contains(t, jsonStr, `"allowed": 10`, "JSON should contain allowed count")
	assert.Contains(t, jsonStr, `"blocked": 2`, "JSON should contain blocked count")
}

func TestBuildDomainItems(t *testing.T) {
	allowed := []string{"api.github.com", "github.com"}
	blocked := []string{"malicious.example.com"}

	items := buildDomainItems(allowed, blocked)
	require.Len(t, items, 3, "Should have 3 items total")

	// First two should be allowed
	assert.Equal(t, "api.github.com", items[0].Domain, "First item should be api.github.com")
	assert.Contains(t, items[0].Status, "Allowed", "First item should be allowed")

	assert.Equal(t, "github.com", items[1].Domain, "Second item should be github.com")
	assert.Contains(t, items[1].Status, "Allowed", "Second item should be allowed")

	// Last one should be blocked
	assert.Equal(t, "malicious.example.com", items[2].Domain, "Third item should be malicious.example.com")
	assert.Contains(t, items[2].Status, "Blocked", "Third item should be blocked")
}

func TestBuildDomainItems_EcosystemAnnotation(t *testing.T) {
	allowed := []string{"registry.npmjs.org", "pypi.org"}
	items := buildDomainItems(allowed, nil)

	require.Len(t, items, 2, "Should have 2 items")

	// registry.npmjs.org should be in the node ecosystem
	assert.Equal(t, "registry.npmjs.org", items[0].Domain, "First domain should be registry.npmjs.org")
	assert.Equal(t, "node", items[0].Ecosystem, "registry.npmjs.org should be in node ecosystem")

	// pypi.org should be in the python ecosystem
	assert.Equal(t, "pypi.org", items[1].Domain, "Second domain should be pypi.org")
	assert.Equal(t, "python", items[1].Ecosystem, "pypi.org should be in python ecosystem")
}

func TestNewDomainsCommand(t *testing.T) {
	cmd := NewDomainsCommand()
	assert.NotNil(t, cmd, "NewDomainsCommand should return a command")
	assert.Equal(t, "domains [workflow]", cmd.Use, "Command use should be 'domains [workflow]'")
	assert.NotEmpty(t, cmd.Short, "Command should have a short description")
	assert.NotEmpty(t, cmd.Long, "Command should have a long description")

	// Check --json flag exists
	jsonFlag := cmd.Flags().Lookup("json")
	assert.NotNil(t, jsonFlag, "Command should have --json flag")

	// Check max 1 argument
	err := cmd.Args(cmd, []string{"a", "b"})
	require.Error(t, err, "Command should reject more than 1 argument")

	err = cmd.Args(cmd, []string{})
	require.NoError(t, err, "Command should accept 0 arguments")

	err = cmd.Args(cmd, []string{"workflow-name"})
	require.NoError(t, err, "Command should accept 1 argument")
}

func TestExtractWorkflowDomainConfig(t *testing.T) {
	tmpDir := t.TempDir()

	t.Run("runtime opt-in adds only the requested ecosystem", func(t *testing.T) {
		path := filepath.Join(tmpDir, "runtime.md")
		require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: claude
network:
  allowed: []
runtimes:
  python:
    version: 3.12
---
# Test
`), 0600))
		_, domains, _, err := extractWorkflowDomainConfig(path)
		require.NoError(t, err)
		assert.Contains(t, domains, "pypi.org")
		assert.NotContains(t, domains, "registry.npmjs.org")
	})

	t.Run("raw AWF domain overrides are rejected", func(t *testing.T) {
		for _, args := range [][]string{
			{"--allow-domains=extra.example.com"},
			{"--allow-domains", "extra.example.com"},
			{"--block-domains=blocked.example.com"},
			{"--config=/tmp/custom-awf-config.json"},
		} {
			path := filepath.Join(tmpDir, "raw-awf-args.md")
			content, err := json.Marshal(map[string]any{
				"on":     "workflow_dispatch",
				"engine": "claude",
				"strict": false,
				"sandbox": map[string]any{
					"agent": map[string]any{"args": args},
				},
			})
			require.NoError(t, err)
			source := "---\n" + string(content) + "\n---\n# Test\n"
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			_, _, _, err = extractWorkflowDomainConfig(path)
			require.ErrorContains(t, err, "raw AWF domain override")
		}
	})

	t.Run("raw AWF config override in firewall args is rejected", func(t *testing.T) {
		path := filepath.Join(tmpDir, "raw-awf-firewall-args.md")
		require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: claude
strict: false
---
# Test
`), 0600))
		compiler := workflow.NewCompiler()
		data, err := compiler.ParseWorkflowFile(path)
		require.NoError(t, err)
		data.Network.Firewall = &workflow.FirewallConfig{Args: []string{"--config=/tmp/custom-awf-config.json"}}
		_, _, err = compiler.AgentFirewallDomains(data)
		require.ErrorContains(t, err, "raw AWF domain override")
	})

	t.Run("workflow with network config", func(t *testing.T) {
		content := `---
on: workflow_dispatch
engine: claude
network:
  allowed:
    - github
    - python
  blocked:
    - bad.example.com
---
# Test
`
		path := filepath.Join(tmpDir, "test.md")
		err := os.WriteFile(path, []byte(content), 0600)
		require.NoError(t, err, "Failed to write test file")

		engineID, allowed, blocked, err := extractWorkflowDomainConfig(path)
		require.NoError(t, err)
		assert.Equal(t, "claude", engineID, "Engine should be claude")
		assert.Contains(t, allowed, "github.com")
		assert.Contains(t, allowed, "pypi.org")
		assert.Equal(t, []string{"bad.example.com"}, blocked)
	})

	t.Run("workflow with network defaults shorthand", func(t *testing.T) {
		content := `---
on: workflow_dispatch
engine: copilot
network: defaults
---
# Test
`
		path := filepath.Join(tmpDir, "defaults.md")
		err := os.WriteFile(path, []byte(content), 0600)
		require.NoError(t, err, "Failed to write test file")

		engineID, domains, _, err := extractWorkflowDomainConfig(path)
		require.NoError(t, err)
		assert.Equal(t, "copilot", engineID, "Engine should be copilot")
		assert.NotEmpty(t, domains, "Shorthand defaults should resolve default ecosystem domains")
	})

	t.Run("workflow with non-JSON legacy network.firewall scalar preserves decoded domains", func(t *testing.T) {
		content := `---
on: workflow_dispatch
engine: copilot
network:
  blocked:
    - example.com
  firewall:
    version: .nan
---
# Test
`
		path := filepath.Join(tmpDir, "legacy-firewall-nan.md")
		err := os.WriteFile(path, []byte(content), 0600)
		require.NoError(t, err, "Failed to write test file")

		_, _, _, err = extractWorkflowDomainConfig(path)
		require.Error(t, err)
	})

	t.Run("workflow without network config defaults to copilot", func(t *testing.T) {
		content := `---
on: workflow_dispatch
engine: copilot
---
# Test
`
		path := filepath.Join(tmpDir, "no-network.md")
		err := os.WriteFile(path, []byte(content), 0600)
		require.NoError(t, err, "Failed to write test file")

		engineID, allowed, _, err := extractWorkflowDomainConfig(path)
		require.NoError(t, err)
		assert.Equal(t, "copilot", engineID, "Engine should be copilot")
		assert.NotEmpty(t, allowed, "compiler applies the default network policy")
	})

	t.Run("nonexistent file returns an error", func(t *testing.T) {
		_, _, _, err := extractWorkflowDomainConfig(filepath.Join(tmpDir, "missing.md"))
		require.Error(t, err)
	})

	t.Run("explicit API targets are agent egress", func(t *testing.T) {
		for _, engine := range []string{"copilot", "claude", "codex", "gemini", "pi"} {
			t.Run(engine, func(t *testing.T) {
				path := filepath.Join(tmpDir, engine+"-target.md")
				content := "---\non: workflow_dispatch\nengine:\n  id: " + engine + "\n  api-target: llm.example.com\nnetwork:\n  allowed: []\n---\n# Test\n"
				require.NoError(t, os.WriteFile(path, []byte(content), 0600))
				_, allowed, _, err := extractWorkflowDomainConfig(path)
				require.NoError(t, err)
				assert.Contains(t, allowed, "llm.example.com")
			})
		}
	})

	t.Run("missing imports return an error", func(t *testing.T) {
		path := filepath.Join(tmpDir, "missing-import.md")
		require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\nimports: [missing.md]\n---\n# Test\n"), 0600))
		_, _, _, err := extractWorkflowDomainConfig(path)
		require.Error(t, err)
	})
}

func TestRunListDomains_RepoRoot(t *testing.T) {
	originalDir, err := os.Getwd()
	require.NoError(t, err, "Failed to get current directory")

	repoRoot := filepath.Join(originalDir, "..", "..")
	err = os.Chdir(repoRoot)
	require.NoError(t, err, "Failed to change to repository root")
	defer os.Chdir(originalDir) //nolint:errcheck

	t.Run("JSON output from repo root", func(t *testing.T) {
		err := RunListDomains(true)
		require.NoError(t, err, "RunListDomains JSON should not error from repo root")
	})

	t.Run("text output from repo root", func(t *testing.T) {
		err := RunListDomains(false)
		require.NoError(t, err, "RunListDomains text should not error from repo root")
	})
}

func TestRunListDomains_JSONFormat(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	require.NoError(t, err, "Failed to get current directory")
	err = os.Chdir(tmpDir)
	require.NoError(t, err, "Failed to change to temp directory")
	defer os.Chdir(originalDir) //nolint:errcheck

	err = os.MkdirAll(".github/workflows", 0755)
	require.NoError(t, err, "Failed to create workflows directory")

	// Write two workflow files
	for _, wf := range []struct{ name, engine string }{
		{"wf-a", "copilot"},
		{"wf-b", "claude"},
	} {
		content := "---\non: workflow_dispatch\nengine: " + wf.engine + "\n---\n# Test\n"
		path := filepath.Join(".github", "workflows", wf.name+".md")
		err = os.WriteFile(path, []byte(content), 0600)
		require.NoError(t, err, "Failed to write workflow file")
	}

	// Capture JSON by redirecting stdout
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err, "Failed to create pipe")
	os.Stdout = w

	err = RunListDomains(true)
	require.NoError(t, err, "RunListDomains should not error")

	w.Close()
	os.Stdout = oldStdout

	outputBytes, err := io.ReadAll(r)
	require.NoError(t, err, "Failed to read pipe output")
	r.Close()

	output := string(outputBytes)
	assert.NotEmpty(t, output, "JSON output should not be empty")

	var summaries []WorkflowDomainsSummary
	err = json.Unmarshal(outputBytes, &summaries)
	require.NoError(t, err, "JSON output should be valid JSON array")
	assert.Len(t, summaries, 2, "Should have 2 workflow summaries")
}
