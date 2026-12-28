//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/require"
)

func TestPiSubagentValidation(t *testing.T) {
	for _, test := range []struct {
		name        string
		frontmatter string
		driver      string
		wantError   string
	}{
		{"bare model", "description: Read files\nmodel: claude-haiku-4.5", "", ""},
		{"alias model", "description: Read files\nmodel: small", "", ""},
		{"maximum effort", "description: Read files\nmodel: small?effort=max", "", ""},
		{"inherited model", "description: Read files", "", ""},
		{"SDK mode", "description: Read files", "pi_agent_core_driver.cjs", ""},
		{"RPC mode", "description: Read files", "pi_rpc_driver.cjs", ""},
		{"missing description", "model: small", "", "description"},
		{"invalid model type", "description: Read files\nmodel: 123", "", "non-empty string"},
		{"different provider", "description: Read files\nmodel: anthropic/claude-haiku-4-5", "", "parent's provider"},
		{"glob", "description: Read files\nmodel: '*haiku*'", "", "literal"},
		{"wrong name", "description: Read files\nname: writer", "", "marker"},
		{"unsupported parameter", "description: Read files\nmodel: small?temperature=0", "", "effort"},
		{"unsupported effort", "description: Read files\nmodel: small?effort=invalid", "", "thinking effort"},
		{"invalid tools", "description: Read files\ntools: {read: true}", "", "list of tool names"},
		{"tool list", "description: Read files\ntools: [read, grep]", "", ""},
		{"custom driver", "description: Read files", "custom.cjs", "custom driver"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := &WorkflowData{
				Model:     "copilot/gpt-5.6-luna",
				Engine:    &EngineConfig{ID: "pi", Driver: test.driver},
				SubAgents: []parser.InlineSubAgent{{Name: "reader", Content: "---\n" + test.frontmatter + "\n---\nRead."}},
			}
			err := validatePiSubagents(workflowEngineSettings(data))
			if test.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.wantError)
			}
		})
	}
}

func TestPiSubagentsFromImports(t *testing.T) {
	dir := t.TempDir()
	shared := "# Shared\n\n## agent: `reader`\n---\ndescription: Read files\nmodel: small\n---\nRead.\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(shared), 0600))
	workflow := "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nengine: pi\nimports:\n  - shared.md\n---\n# Work\nDelegate to reader.\n"
	source := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(source, []byte(workflow), 0600))
	data, err := NewCompiler().ParseWorkflowFile(source)
	require.NoError(t, err)
	require.Len(t, data.SubAgents, 1)
	require.Equal(t, "reader", data.SubAgents[0].Name)
	require.NoError(t, validatePiSubagents(workflowEngineSettings(data)))
	generated, err := NewCompiler().CompileToYAML(data, source)
	require.NoError(t, err)
	require.Contains(t, generated, "GH_AW_INFO_SUB_AGENT_MODELS")
	require.Contains(t, generated, `"name\":\"reader\"`)
	require.NoError(t, os.WriteFile(source, []byte(workflow+shared), 0600))
	_, err = NewCompiler().ParseWorkflowFile(source)
	require.ErrorContains(t, err, "defined more than once")
}

func TestPiSubagentArgumentsAreIsolated(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "pi", Bare: true, Config: `{"session":{"enabled":true,"id":"parent"}}`,
			Args: []string{"--session", "parent.jsonl", "--mode", "rpc", "--extension", "custom.cjs"}},
		Tools: NewTools(map[string]any{"bash": false, "edit": false}),
	}
	env := make(map[string]string)
	NewPiEngine().applyPiConfigEnv(env, NewMainEngineRun(data))
	args := env["GH_AW_PI_SUBAGENT_ARGS"]
	require.Contains(t, args, `"--no-session"`)
	require.Contains(t, args, `"--no-context-files"`)
	require.Contains(t, args, `"edit,write"`)
	require.NotContains(t, args, "parent.jsonl")
	require.NotContains(t, args, "rpc")
	require.NotContains(t, args, "custom.cjs")
	require.True(t, piSessionSettings(workflowEngineSettings(data)).Enabled, "child isolation must not mutate the parent configuration")
}

func TestPiSubagentInheritsOnlyToolArguments(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "pi", ChildSessions: true,
			Args: []string{"--api-key", "private-value", "--tools=read,grep", "-xt", "write", "--name", "--tools", "--", "--tools", "bash"}},
	}
	env := make(map[string]string)
	NewPiEngine().applyPiConfigEnv(env, NewMainEngineRun(data))
	require.Contains(t, env["GH_AW_PI_SUBAGENT_ARGS"], `"--tools","read,grep","-xt","write"`)
	require.NotContains(t, env["GH_AW_PI_SUBAGENT_ARGS"], "private-value")
	require.NotContains(t, env["GH_AW_PI_SUBAGENT_ARGS"], "bash")
	require.NoError(t, validatePiSubagents(workflowEngineSettings(data)))
	data.Engine.Args = []string{"--tools", "${{ secrets.TOKEN }}"}
	require.ErrorContains(t, validatePiSubagents(workflowEngineSettings(data)), "literal tool names")
}

func TestPiDurableSubagentsRemainEphemeral(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "pi", Durable: &DurableConfig{RetentionDays: 7}},
		Tools:  NewTools(map[string]any{}),
	}
	env := make(map[string]string)
	NewPiEngine().applyPiConfigEnv(env, NewMainEngineRun(data))
	require.Contains(t, env["GH_AW_PI_SUBAGENT_ARGS"], `"--no-session"`)
	require.NotContains(t, env["GH_AW_PI_SUBAGENT_ARGS"], "durable-sessions")
	require.NotNil(t, data.Engine.Durable, "child isolation must not disable parent continuation")
}

func TestPiChildSessionsOverrideInheritedEnvInBothPhases(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			source := fmt.Sprintf("---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nenv:\n  GH_AW_CHILD_SESSIONS: '1'\nengine:\n  id: pi\n  child-sessions: %t\n  env:\n    GH_AW_CHILD_SESSIONS: '1'\nsafe-outputs:\n  noop:\n---\nInspect.\n", enabled)
			generated := compileWorkflowAndReadLock(t, source)
			jobs := lockJobs(t, generated)
			want := "0"
			if enabled {
				want = "1"
			}
			require.Equal(t, want, findCompiledEnvValue(t, jobs["agent"]["steps"], "GH_AW_CHILD_SESSIONS"))
			require.Equal(t, "0", findCompiledEnvValue(t, jobs["detection"]["steps"], "GH_AW_CHILD_SESSIONS"))
		})
	}
}

func TestPiCompiledDisabledBash(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "workflow.md")
	content := "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nengine:\n  id: pi\n  model-routing: false\ntools:\n  bash: false\n  cli-proxy: false\n  edit: false\n---\n# Work\nReturn a short answer.\n"
	require.NoError(t, os.WriteFile(source, []byte(content), 0600))
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(source)
	require.NoError(t, err)
	require.True(t, data.Tools.BashDisabled)
	require.NotContains(t, data.Tools.ToMap(), "bash", "normalization removes the disabled tool")
	generated, err := compiler.CompileToYAML(data, source)
	require.NoError(t, err)
	require.JSONEq(t, `{"bash":false,"edit":false}`, agentStepEnvValue(t, generated, "GH_AW_PI_TOOL_POLICY"))
	require.Contains(t, agentStepEnvValue(t, generated, "GH_AW_PI_SUBAGENT_ARGS"), `"--exclude-tools","bash"`)
	require.Contains(t, generated, "--exclude-tools bash")
	data.Engine.Driver = "custom.cjs"
	data.Tools.Edit = nil
	require.ErrorContains(t, validatePiEngineConfig(workflowEngineSettings(data)), "tool restrictions require")
}

func TestPiChildSessionsFrontmatter(t *testing.T) {
	for _, tc := range []struct {
		name, engine, wantError string
		enabled                 bool
	}{
		{name: "opt-in", engine: "id: pi\n  child-sessions: true", enabled: true},
		{name: "inline runtime", engine: "runtime:\n    id: pi\n  child-sessions: true", enabled: true},
		{name: "default off", engine: "id: pi"},
		{name: "explicit false", engine: "id: pi\n  child-sessions: false"},
		{name: "unsupported engine", engine: "id: copilot\n  child-sessions: true", wantError: "engine.child-sessions is not supported"},
		{name: "custom Pi driver", engine: "id: pi\n  child-sessions: true\n  driver: custom.cjs", wantError: "custom driver"},
		{name: "custom aliased Pi driver", engine: "id: pi-experimental\n  model-routing: false\n  child-sessions: true\n  driver: custom.cjs", wantError: "custom driver"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "workflow.md")
			content := "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nengine:\n  " + tc.engine + "\n---\n# Work\nReturn a short answer.\n"
			require.NoError(t, os.WriteFile(source, []byte(content), 0600))
			compiler := NewCompiler()
			data, err := compiler.ParseWorkflowFile(source)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			generated, err := compiler.CompileToYAML(data, source)
			require.NoError(t, err)
			if tc.enabled {
				require.Equal(t, "1", agentStepEnvValue(t, generated, "GH_AW_CHILD_SESSIONS"))
				require.Equal(t, 1, strings.Count(generated, "GH_AW_CHILD_SESSIONS:"))
			} else {
				require.Equal(t, "0", agentStepEnvValue(t, generated, "GH_AW_CHILD_SESSIONS"))
			}
		})
	}
}

func TestPiInlineActivationTargets(t *testing.T) {
	registry := GetGlobalEngineRegistry()
	for _, engine := range registry.GetSupportedEngines() {
		t.Run(engine, func(t *testing.T) {
			data := &WorkflowData{
				Engine: &EngineConfig{ID: engine},
				Prompt: PromptConfig{MarkdownContent: "## agent: `reader`\nRead."},
			}
			step := newJobBuilderCompiler().generateInterpolationAndTemplateStep(engineBinding{engineRegistry: registry}, nil, data, false)
			require.NotNil(t, step)
			require.Equal(t, GetEngineSubAgentDir(engine), step.Env["GH_AW_SUB_AGENT_DIR"])
			require.Equal(t, GetEngineSkillDir(engine), step.Env["GH_AW_SKILL_DIR"])
			require.Equal(t, parser.GetEngineSubAgentExt(engine), step.Env["GH_AW_SUB_AGENT_EXT"])
		})
	}
	require.Equal(t, ".pi/agents", GetEngineSubAgentDir("pi"))
	require.Equal(t, ".pi/skills", GetEngineSkillDir("pi"))
	require.Equal(t, ".md", parser.GetEngineSubAgentExt("pi"))
}
