//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const programWorkerWorkflow = "---\non:\n  workflow_dispatch:\n    inputs:\n      aw_context:\n        type: string\n        required: false\npermissions:\n  contents: read\nengine: copilot\ntools:\n  work-queue:\n    worker: true\nsafe-outputs:\n  noop:\n---\nWork the assigned Claim.\n"

// compileProgramWorkflow compiles .github/workflows/test.md in a temporary repository that
// contains the shared program engine definition and the given workflow-relative files.
func compileProgramWorkflow(t *testing.T, frontmatter string, files map[string]string) (string, error) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	definition, err := os.ReadFile("../../.github/workflows/shared/program.md")
	require.NoError(t, err)
	files["shared/program.md"] = string(definition)
	files["test.md"] = "---\n" + frontmatter + "---\nRun the program.\n"
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	compiler := NewCompiler(WithVersion("test"))
	compiler.gitRoot = root
	if err := compiler.CompileWorkflow(filepath.Join(dir, "test.md")); err != nil {
		return "", err
	}
	lock, err := os.ReadFile(filepath.Join(dir, "test.lock.yml"))
	require.NoError(t, err)
	return string(lock), nil
}

const programEngineFrontmatter = "on: workflow_dispatch\npermissions:\n  contents: read\nengine:\n  id: program\nimports:\n  - shared/program.md\n"

func TestProgramDispatcherRunsInAgentSandbox(t *testing.T) {
	lock, err := compileProgramWorkflow(t, programEngineFrontmatter+
		"program: programs/test.ts\nstrict: true\ntools:\n  work-queue: true\nsafe-outputs:\n  threat-detection: false\n  dispatch-workflow:\n    workflows: [worker]\n    max: 3\n",
		map[string]string{"programs/test.ts": "console.log('dispatch');\n", "worker.md": programWorkerWorkflow})
	require.NoError(t, err)

	var compiled struct {
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Name string            `yaml:"name"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
	agent, ok := compiled.Jobs["agent"]
	require.True(t, ok, "program runs in the agent job")
	for scope, level := range agent.Permissions {
		assert.NotEqual(t, "write", level, "agent job must not gain %s: write", scope)
	}

	var run string
	for _, step := range agent.Steps {
		if step.Name != "Run program" {
			continue
		}
		assert.Equal(t, ".github/workflows/programs/test.ts", step.Env["GH_AW_PROGRAM"])
		run = step.Run
		for name, value := range step.Env {
			// GH_TOKEN feeds the host-side read-only gh proxy and is excluded from the sandbox.
			if name != "GH_TOKEN" {
				assert.NotContains(t, value, "secrets.", "execution env %s must not carry secrets", name)
			}
		}
	}
	require.NotEmpty(t, run, "Run program step is emitted")
	assert.Contains(t, run, "awf --config", "program runs inside AWF")
	assert.Contains(t, run, "--exclude-env GH_TOKEN")
	assert.Contains(t, run, "program_harness.cjs")

	agentSection := lock[strings.Index(lock, "\n  agent:\n"):]
	agentSection = agentSection[:strings.Index(agentSection[1:], "\n  conclusion:\n")+1]
	assert.Contains(t, agentSection, `GH_AW_MCP_CLI_SERVERS='["safeoutputs","work-queue"]'`, "work-queue CLI is mounted for the program")
	for _, secret := range []string{"GH_AW_WORK_QUEUE_TOKEN", "COPILOT_GITHUB_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY"} {
		assert.NotContains(t, agentSection, "secrets."+secret)
	}

	safeOutputs, ok := compiled.Jobs["safe_outputs"]
	require.True(t, ok, "trusted safe_outputs job commits staged intents")
	var controls bool
	for _, step := range safeOutputs.Steps {
		controls = controls || step.Name == "Process trusted work queue controls"
	}
	assert.True(t, controls, "safe_outputs processes the staged work-queue intents")
}

func TestProgramConfigurationErrors(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter string
		files       map[string]string
		want        string
	}{
		{
			name:        "engine without program capability",
			frontmatter: "on: workflow_dispatch\nengine: copilot\nprogram: x.ts\n",
			files:       map[string]string{"x.ts": ""},
			want:        `program: is not supported by engine "copilot"`,
		},
		{
			name:        "program engine without program",
			frontmatter: programEngineFrontmatter,
			want:        `engine "program" runs a program; set program:`,
		},
		{name: "parent traversal", frontmatter: programEngineFrontmatter + "program: ../x.ts\n", want: "does not match pattern"},
		{name: "absolute path", frontmatter: programEngineFrontmatter + "program: /abs.ts\n", want: "does not match pattern"},
		{name: "unsupported extension", frontmatter: programEngineFrontmatter + "program: x.py\n", files: map[string]string{"x.py": ""}, want: "does not match pattern"},
		{name: "hidden directory", frontmatter: programEngineFrontmatter + "program: .hidden/x.ts\n", want: "does not match pattern"},
		{name: "missing file", frontmatter: programEngineFrontmatter + "program: programs/missing.ts\n", want: "program: programs/missing.ts was not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := tt.files
			if files == nil {
				files = map[string]string{}
			}
			_, err := compileProgramWorkflow(t, tt.frontmatter, files)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

// The schema rejects these paths during normal compilation; the resolver enforces the
// same rule for callers that skip schema validation.
func TestResolveProgramRejectsInvalidPaths(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(loadProgramDefinition(t))
	require.NoError(t, err)
	compiler := NewCompiler()
	compiler.gitRoot = t.TempDir()
	for _, program := range []any{"../x.ts", "/abs.ts", "x.py", ".hidden/x.ts", "a//b.ts", strings.Repeat("a", 254) + ".ts", 42} {
		_, err := compiler.resolveProgram(map[string]any{"program": program}, engine, filepath.Join(compiler.gitRoot, "test.md"))
		require.Error(t, err, "program %v", program)
		assert.Contains(t, err.Error(), "is invalid")
	}
}
