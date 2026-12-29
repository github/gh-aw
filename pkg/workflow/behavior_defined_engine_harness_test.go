//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
)

// newHarnessEngineDefinition returns a minimal EngineDefinition with harness-script set.
func newHarnessEngineDefinition() *EngineDefinition {
	return &EngineDefinition{
		ID:          "testharness",
		DisplayName: "TestHarness",
		Description: "A test engine with a harness script",
		Behaviors: &EngineBehaviorDefinition{
			Execution: &EngineExecutionDefinition{
				CommandName: "testharness-cli",
				Args:        []string{"run"},
				StepName:    "Execute TestHarness CLI",
			},
			HarnessScript: `"use strict";
// Minimal test harness
const cmd = process.argv[2];
const { spawnSync } = require("child_process");
spawnSync(cmd, process.argv.slice(3), { stdio: "inherit" });
`,
		},
	}
}

func TestMainLaunchKeepsSetupSeparateFromInterpolatedCommand(t *testing.T) {
	launch := engineExecution{
		setup:   installation{{typed: actions.RunStep{Run: "prepare"}}},
		header:  executionHeader(NewMainEngineRun(&WorkflowData{}), "Launch", ""),
		command: `${{ vars.ENGINE_COMMAND }} "$@"`,
		env:     map[string]string{"ENDPOINT": "${{ vars.API_URL }}"},
	}
	launch.header = actions.WithAuthorText(launch.header)
	typed := launch.prepared(&mainLaunch{})
	require.Len(t, typed, 2)
	require.Equal(t, launch.setup[0], typed[0])
	rendered := strings.Join(typed.actions()[1], "\n")
	require.Contains(t, rendered, launch.command)
	require.Contains(t, rendered, "ENDPOINT: ${{ vars.API_URL }}")
	require.Equal(t, 1, strings.Count(rendered, `export GH_AW_AWF_EXECUTION_COMPONENT="agent"`))
}

func TestMainLaunchPublicBindingOrder(t *testing.T) {
	values := &launchValues{}
	values.bind("${{ github.ref }}")
	values.bind("${{ github.sha }}")
	launch := engineExecution{
		header: executionHeader(nil, "", ""), command: "test", values: values,
		env: map[string]string{"Z_CUSTOM": "value"},
	}
	steps := launch.steps(nil)
	require.Len(t, steps, 1)
	require.Contains(t, strings.Join(steps[0], "\n"), "id: agentic_execution")
	require.Equal(t, []string{
		"          Z_CUSTOM: value",
		`          GH_AW_LAUNCH_VALUE_0: "${{ github.ref }}"`,
		`          GH_AW_LAUNCH_VALUE_1: "${{ github.sha }}"`,
	}, []string(steps[0][len(steps[0])-3:]))
}

func TestMainLaunchAuthoredArguments(t *testing.T) {
	for _, arg := range []string{"--label=prefix-${{ github.ref }}", "${{ env.LABEL || 'default' }}"} {
		run := NewMainEngineRun(&WorkflowData{Engine: &EngineConfig{ID: "claude", Args: []string{arg}}})
		launch := NewClaudeEngine().prepareExecution(run, "agent.log", actionPinServices{})
		require.Contains(t, stepsToString(launch.steps(nil)), arg)
		require.Contains(t, stepsToString(launch.prepared(&mainLaunch{}).actions()), arg)
	}
}

func TestMainLaunchAuthoredOptions(t *testing.T) {
	const expr = "${{ env.TURNS || 5 }}"
	for name, configure := range map[string]func(*WorkflowData){
		"max-turns":     func(d *WorkflowData) { d.Budgets = budgets.Config{MaxTurns: expr} },
		"agent args":    func(d *WorkflowData) { d.Sandbox.Agent.Args = []string{expr} },
		"mounts":        func(d *WorkflowData) { d.Sandbox.Agent.Mounts = []string{"/tmp/" + expr + ":/data"} },
		"firewall args": func(d *WorkflowData) { d.Network.Firewall.Args = []string{expr} },
	} {
		t.Run(name, func(t *testing.T) {
			data := &WorkflowData{
				Engine:  &EngineConfig{ID: "claude"},
				Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}},
				Network: NetworkPermissions{Allowed: []string{"defaults"}, Firewall: &FirewallConfig{Enabled: true}},
			}
			configure(data)
			engine := NewClaudeEngine()
			launch := engine.prepareExecution(NewMainEngineRun(data), "agent.log", actionPinServices{})
			require.Contains(t, stepsToString(launch.prepared(&mainLaunch{}).actions()), expr)
			data.Engine.Durable = &DurableConfig{RetentionDays: 7}
			plan, err := engine.getDurableExecutionPlan(NewMainEngineRun(data), "agent.log", actionPinServices{}, &mainLaunch{})
			require.NoError(t, err)
			require.Contains(t, stepsToString(plan.setup.actions()), expr)
		})
	}
}

func TestMainLaunchSandboxCommand(t *testing.T) {
	const command = "${{ vars.AWF_COMMAND }}"
	run := NewMainEngineRun(&WorkflowData{
		Engine:  &EngineConfig{ID: "claude"},
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf", Command: command}},
	})
	launch := NewClaudeEngine().prepareExecution(run, "agent.log", actionPinServices{})
	require.Contains(t, stepsToString(launch.steps(nil)), command)
	require.Contains(t, stepsToString(launch.prepared(&mainLaunch{}).actions()), command)
}

func TestMainLaunchAuthorCommandOnly(t *testing.T) {
	const command = `check "${{ github.ref }}"`
	_, err := actions.LowerStep(actions.RunStep{Run: command}, "", &actions.Workflow{})
	require.Error(t, err)
	for _, site := range []string{"", "python-packages"} {
		step := verificationStep("Check", command, site)
		fields, err := actions.LowerStep(step.typed, "", &actions.Workflow{})
		require.NoError(t, err)
		require.Equal(t, command+"\n", fields["run"])
		require.Contains(t, renderedSharedStep(step.typed), "run: |\n          "+command+"\n")
	}
}

func TestMainLaunchPreservesSetupExpressions(t *testing.T) {
	def := newHarnessEngineDefinition()
	def.Behaviors.ConfigFile = &EngineConfigFileDefinition{StepName: "Write Config", Path: "config", Content: "${{ github.ref }}"}
	def.Behaviors.LogParser = `function parseLog() { return "${{ github.job }}"; }`
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	steps := engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{Engine: &EngineConfig{ID: def.ID}}), "agent.log")
	require.Len(t, steps, 4)
	require.Contains(t, strings.Join(steps[0], "\n"), "${{ github.ref }}")
	require.Contains(t, strings.Join(steps[2], "\n"), "${{ github.job }}")
	require.Contains(t, strings.Join(steps[2], "\n"), "if: always()")
}

func TestMainLaunchIgnoresHarnessStepLookalike(t *testing.T) {
	def := newHarnessEngineDefinition()
	def.Behaviors.HarnessScript += "// id: agentic_execution\n"
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	data := &WorkflowData{Engine: &EngineConfig{ID: engine.GetID()}}
	c := newJobBuilderCompiler()
	var output strings.Builder
	c.generateEngineExecutionSteps(data, c.engines, &output, &preparedAgent{engine: engine}, "/tmp/test.log")
	setup, launch, ok := strings.Cut(output.String(), "      - name: Execute TestHarness CLI")
	require.True(t, ok)
	require.Contains(t, setup, "// id: agentic_execution")
	require.NotContains(t, setup, agentExecutionEvidencePath)
	require.Equal(t, 1, strings.Count(launch, `export GH_AW_AWF_EXECUTION_COMPONENT="agent"`))

	steps := engine.GetExecutionSteps(NewMainEngineRun(data), "/tmp/test.log")
	steps[0] = append(steps[0], "          id: agentic_execution")
	steps[1][1] = "        id: agentic_execution # adapter launch"
	var result agentResult
	result.steps = result.external.Execution(steps, newMainLaunch(data).decorateExternal)
	require.NoError(t, result.steps.Err())
	rendered := testRenderedList(result.steps)
	require.Len(t, rendered, 2)
	require.Contains(t, rendered[0], "// id: agentic_execution")
	require.NotContains(t, rendered[0], agentExecutionEvidencePath)
	require.Equal(t, 1, strings.Count(rendered[1], `export GH_AW_AWF_EXECUTION_COMPONENT="agent"`))
}

func TestExternalLaunchPreservesSource(t *testing.T) {
	var result agentResult
	main := mainLaunch{bindings: []launchBinding{{"NEW_VALUE", "added"}}}
	steps := []GitHubActionStep{{
		"      - id: agentic_execution # adapter launch",
		"        name: Custom engine",
		"        run: |",
		"          set -o pipefail",
		"          echo 'id: other'",
		"        env:",
		"          EXISTING: 'keep me' # original",
	}}
	list := result.external.Execution(steps, main.decorateExternal)
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	want := `      - name: Custom engine
        id: agentic_execution # adapter launch
        env:
          EXISTING: "keep me" # original
          NEW_VALUE: "added"
        run: |
          set -o pipefail
`
	evidence := componentExecutionEvidenceShellLines("agent", "started", agentExecutionEvidencePath)
	require.Equal(t, want+"          "+strings.Join(evidence, "\n          ")+"\n          echo 'id: other'\n", out.String())
}

func TestExternalLaunchBindingsWithoutBash(t *testing.T) {
	for _, step := range []GitHubActionStep{
		{"      - id: agentic_execution", "        shell: python", `        run: print("ready")`},
		{"      - id: agentic_execution", "        uses: org/action@v1 # pin"},
	} {
		var result agentResult
		main := mainLaunch{bindings: []launchBinding{{"NEW_VALUE", "added"}}}
		list := result.external.Execution([]GitHubActionStep{step}, main.decorateExternal)
		var out strings.Builder
		require.NoError(t, list.WriteYAML(&out))
		require.Contains(t, out.String(), step[len(step)-1])
		require.Contains(t, out.String(), `NEW_VALUE: "added"`)
		require.NotContains(t, out.String(), agentExecutionEvidencePath)
	}
}

func TestExternalLaunchMaterializesDependentAliases(t *testing.T) {
	var result agentResult
	main := mainLaunch{bindings: []launchBinding{{"ONLY_LAUNCH", "added"}}}
	list := result.external.Execution([]GitHubActionStep{{
		"      - name: Setup",
		"        env:",
		"          KEY: &value original",
		"        run: echo setup",
		"      - id: agentic_execution",
		"        env: &launch_env",
		"          KEY: *value",
		"        run: echo launch",
		"      - run: echo done",
		"        env: *launch_env",
	}}, main.decorateExternal)
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	var steps []struct{ Env map[string]string }
	require.NoError(t, yaml.Unmarshal([]byte(out.String()), &steps))
	require.Len(t, steps, 3)
	require.Equal(t, "added", steps[1].Env["ONLY_LAUNCH"])
	require.Equal(t, map[string]string{"KEY": "original"}, steps[2].Env)
}

func TestExternalNodeOverridesKeepAnchors(t *testing.T) {
	lines := GitHubActionStep{
		"      - &setup_node",
		"        name: Setup Node.js",
		"        uses: actions/setup-node@v4",
		"        with: &node_inputs",
		"          node-version: '20'",
	}
	step := acceptInstallation([]GitHubActionStep{lines})[0]
	require.Equal(t, installNode, step.kind)
	got := rewriteNodeSetupStep(step, "custom/setup@v1", "24")
	text := strings.Join(got.lines, "\n")
	require.Contains(t, text, "&setup_node")
	require.Contains(t, text, "&node_inputs")
	var steps []struct {
		Uses string
		With map[string]string
	}
	require.NoError(t, yaml.Unmarshal([]byte(text), &steps))
	require.Equal(t, "custom/setup@v1", steps[0].Uses)
	require.Equal(t, "24", steps[0].With["node-version"])
}

func TestExternalNodeOverridesOnlyActionInputs(t *testing.T) {
	lines := GitHubActionStep{
		"      - name: Setup Node.js",
		"        if: runner.os == 'Linux'",
		"        uses: actions/setup-node@v4 # old",
		"        with:",
		"          node-version: '20'",
		"          cache: npm",
		"          info: |",
		"            node-version: untouched",
	}
	step := acceptInstallation([]GitHubActionStep{lines})[0]
	require.Equal(t, "runner.os == 'Linux'", step.condition)
	got := rewriteNodeSetupStep(step, "custom/setup@v1", "24")
	text := strings.Join(got.lines, "\n")
	require.Contains(t, text, "uses: custom/setup@v1")
	require.NotContains(t, text, "# old")
	require.Contains(t, text, "24")
	require.Contains(t, text, strings.Join(lines[5:], "\n"))
	require.Contains(t, text, lines[1])
}

// TestBehaviorDefinedEngineHarnessScript verifies that harness-script is wired correctly
// into the engine's execution steps.
func TestBehaviorDefinedEngineHarnessScript(t *testing.T) {
	def := newHarnessEngineDefinition()
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	t.Run("harness_write_step_included", func(t *testing.T) {
		workflowData := &WorkflowData{DisplayName: "test"}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")

		// Steps: [harness write, execution]
		require.Len(t, steps, 2, "should generate harness-write step and execution step")

		harnessStepContent := strings.Join(steps[0], "\n")
		assert.Contains(t, harnessStepContent, "Write TestHarness harness script", "step name should include engine display name")
		assert.Contains(t, harnessStepContent, "testharness_harness.cjs", "step should write the correct harness filename")
		assert.Contains(t, harnessStepContent, "gh-aw/actions", "step should write to the setup action destination directory")
		assert.Contains(t, harnessStepContent, `mkdir -p "${RUNNER_TEMP}/gh-aw/actions"`, "setup action directory should be quoted for shellcheck")
		assert.Contains(t, harnessStepContent, `> "${RUNNER_TEMP}/gh-aw/actions/testharness_harness.cjs"`, "harness output path should be quoted for shellcheck")
		assert.Contains(t, harnessStepContent, `chmod 755 "${RUNNER_TEMP}/gh-aw/actions/testharness_harness.cjs"`, "chmod path should be quoted for shellcheck")
		assert.Contains(t, harnessStepContent, harnessScriptHeredocDelimiter, "step should use heredoc delimiter")
		assert.Contains(t, harnessStepContent, "use strict", "step should embed harness script content")
	})

	t.Run("execution_step_uses_node_harness", func(t *testing.T) {
		workflowData := &WorkflowData{DisplayName: "test"}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.Len(t, steps, 2, "should generate harness-write step and execution step")

		execStepContent := strings.Join(steps[1], "\n")
		assert.Contains(t, execStepContent, "id: agentic_execution", "execution step should have agentic_execution ID")
		assert.Contains(t, execStepContent, "GH_AW_NODE_EXEC", "execution should use node runtime resolution command")
		assert.Contains(t, execStepContent, "testharness_harness.cjs", "execution should invoke the harness file")
		assert.Contains(t, execStepContent, "testharness-cli", "execution should pass command name to harness")
		// When harness is set, inline prompt substitution must NOT appear
		assert.NotContains(t, execStepContent, `"$(cat /tmp/gh-aw/aw-prompts/prompt.txt)"`, "harness execution must not include inline prompt substitution")
	})

	t.Run("awf_reflect_enabled_when_firewall_on", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "test",
			Network: NetworkPermissions{
				Allowed:  []string{"defaults"},
				Firewall: &FirewallConfig{Enabled: true},
			},
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.GreaterOrEqual(t, len(steps), 2, "should have at least harness-write and execution steps")

		// AWF_REFLECT_ENABLED must be set when firewall is on and harness-script is present
		execStepContent := strings.Join(steps[len(steps)-1], "\n")
		assert.Contains(t, execStepContent, "AWF_REFLECT_ENABLED: 1", "AWF_REFLECT_ENABLED must be set when harness-script and firewall are both active")
	})

	t.Run("awf_forced_and_reflect_enabled_without_explicit_firewall", func(t *testing.T) {
		// harness-script always forces AWF so the harness can read /reflect from the API proxy.
		// AWF_REFLECT_ENABLED must therefore be present even when no explicit firewall is configured.
		workflowData := &WorkflowData{DisplayName: "test"}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.GreaterOrEqual(t, len(steps), 2, "should have at least harness-write and execution steps")

		execStepContent := strings.Join(steps[len(steps)-1], "\n")
		assert.Contains(t, execStepContent, "AWF_REFLECT_ENABLED: 1", "AWF_REFLECT_ENABLED must be set when harness-script forces AWF execution")
		assert.Contains(t, execStepContent, "awf --config", "execution step must use AWF when harness-script is present")
	})

	t.Run("env_vars_still_set", func(t *testing.T) {
		workflowData := &WorkflowData{DisplayName: "test"}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.GreaterOrEqual(t, len(steps), 2)

		execStepContent := strings.Join(steps[len(steps)-1], "\n")
		assert.Contains(t, execStepContent, "GH_AW_PROMPT:", "GH_AW_PROMPT must be set for harness to read prompt file")
		assert.Contains(t, execStepContent, "RUNNER_TEMP:", "RUNNER_TEMP must be set")
	})

	t.Run("protected_session_capture_uses_runner_only_log", func(t *testing.T) {
		def := newHarnessEngineDefinition()
		def.Behaviors.Execution.ProtectedSessionCapture = true
		def.Behaviors.Execution.Env = map[string]string{"RUNNER_TEMP": "/tmp/overridden"}
		def.Behaviors.LogParser = `function parseLog() { return { markdown: "", logEntries: [] }; }`
		protectedEngine, err := NewBehaviorDefinedEngine(def)
		require.NoError(t, err)

		steps := protectedEngine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{
			DisplayName: "test",
			Engine: &EngineConfig{Env: map[string]string{
				"RUNNER_TEMP": "/tmp/engine-overridden",
			}},
			Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Env: map[string]string{
				"RUNNER_TEMP":                     "/tmp/agent-overridden",
				"GH_AW_PROTECTED_SESSION_CAPTURE": "0",
			}}},
		}), "/tmp/gh-aw/agent-stdio.log")
		require.Len(t, steps, 3)
		execStepContent := strings.Join(steps[len(steps)-1], "\n")

		assert.Contains(t, execStepContent, "GH_AW_PROTECTED_SESSION_CAPTURE: 1")
		assert.Contains(t, execStepContent, "RUNNER_TEMP: ${{ runner.temp }}")
		assert.NotContains(t, execStepContent, "/tmp/overridden")
		assert.NotContains(t, execStepContent, "/tmp/engine-overridden")
		assert.NotContains(t, execStepContent, "/tmp/agent-overridden")
		assert.Contains(t, execStepContent, `--capture-command-output "${RUNNER_TEMP}/gh-aw-protected-capture-${GH_AW_PROTECTED_CAPTURE_ID}"`)
		assert.Contains(t, execStepContent, "GH_AW_PROTECTED_CAPTURE_ID: "+protectedSessionCaptureID)
		assert.Contains(t, execStepContent, `exec "$GH_AW_NODE_EXEC"`)
		assert.NotContains(t, execStepContent, "tee ")
		assert.Contains(t, execStepContent, `printf "%s" "$gh_aw_exit_code" > /tmp/gh-aw/agent_execution_exit_code.txt`)
		assert.NotContains(t, execStepContent, "tee -a /tmp/gh-aw/agent-stdio.log")
		assert.Equal(t, protectedSessionCaptureLogPath, protectedEngine.GetLogFileForParsing())

		compiler := newJobBuilderCompiler()
		var result agentResult
		result.addAgentSection(&WorkflowData{}, "pre-steps", stepList{{
			"name": "Configure secret", "run": "echo ready",
			"env": map[string]any{"VALUE": "${{ secrets.CAPTURE_TEST_SECRET }}"},
		}})
		result.add(compiler.generateLogParsing(&WorkflowData{}, protectedEngine, &result))
		result.steps.Append(compiler.writeTrackedSecretRedactionStep(result.steps.Secrets(), &WorkflowData{}, nil))
		parserStepYAML := renderAgentSteps(t, &result)
		assert.Contains(t, parserStepYAML, "GH_AW_AGENT_OUTPUT: "+protectedSessionCaptureLogPath)
		assert.Contains(t, parserStepYAML, `GH_AW_PROTECTED_SESSION_CAPTURE: "1"`)
		assert.Contains(t, parserStepYAML, "id: parse_agent_logs")
		redactionStepStart := strings.Index(parserStepYAML, "      - name: Redact secrets in logs\n")
		require.NotEqual(t, -1, redactionStepStart)
		parserYAML := parserStepYAML[:redactionStepStart]
		redactionYAML := parserStepYAML[redactionStepStart:]
		assert.Contains(t, parserYAML, "GH_AW_SECRET_NAMES: \"CAPTURE_TEST_SECRET\"")
		assert.Contains(t, parserYAML, "SECRET_CAPTURE_TEST_SECRET: ${{ secrets.CAPTURE_TEST_SECRET }}")
		assert.Contains(t, redactionYAML, "SECRET_CAPTURE_TEST_SECRET: ${{ secrets.CAPTURE_TEST_SECRET }}")
	})

	t.Run("default_session_capture_remains_shared", func(t *testing.T) {
		steps := engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{DisplayName: "test"}), "/tmp/gh-aw/agent-stdio.log")
		require.Len(t, steps, 2)
		execStepContent := strings.Join(steps[1], "\n")

		assert.NotContains(t, execStepContent, "GH_AW_PROTECTED_SESSION_CAPTURE")
		assert.NotContains(t, execStepContent, "gh-aw-protected-capture")
		assert.Contains(t, execStepContent, "tee -a /tmp/gh-aw/agent-stdio.log")
	})

	t.Run("harness_filename", func(t *testing.T) {
		assert.Equal(t, "testharness_harness.cjs", engine.harnessScriptFilename())
	})

	t.Run("heredoc_delimiter_collision_skips_harness_write_step", func(t *testing.T) {
		// An engine whose harness-script contains the heredoc delimiter at line start must
		// not generate a harness write step (to avoid premature heredoc termination).
		collisionDef := &EngineDefinition{
			ID:          "collision",
			DisplayName: "Collision",
			Behaviors: &EngineBehaviorDefinition{
				Execution: &EngineExecutionDefinition{
					CommandName: "collision-cli",
					StepName:    "Execute",
				},
				HarnessScript: "// legit JS\n" + harnessScriptHeredocDelimiter + "\nconsole.log('hi');",
			},
		}
		eng, err := NewBehaviorDefinedEngine(collisionDef)
		require.NoError(t, err)
		harnessStep := eng.buildHarnessWriteStep("")
		assert.Nil(t, harnessStep, "harness write step must be skipped when script contains the heredoc delimiter")
	})
}

func TestBehaviorDefinedEngineRejectsExpressionsInScripts(t *testing.T) {
	const script = `console.log("${{ inputs.value }}")`
	def := newHarnessEngineDefinition()
	def.Behaviors.HarnessScript = script
	_, err := NewBehaviorDefinedEngine(def)
	require.ErrorContains(t, err, "behaviors.harness-script")

	def = newHarnessEngineDefinition()
	def.Behaviors.MCP = &EngineMCPDefinition{ConfigAdapter: script}
	_, err = NewBehaviorDefinedEngine(def)
	require.ErrorContains(t, err, "behaviors.mcp.config-adapter")
}

func TestBehaviorDefinedEngineCustomCommandWithHarnessInstallsNode(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)

	steps := engine.GetInstallationSteps(NewMainEngineRun(&WorkflowData{
		DisplayName: "test",
		Engine:      &EngineConfig{Command: "/custom/testharness"},
		Network: NetworkPermissions{
			Firewall: &FirewallConfig{Enabled: true},
		},
	}))
	stepContent := strings.Join(flattenSteps(steps), "\n")

	assert.Contains(t, stepContent, "Setup Node.js")
	assert.Contains(t, stepContent, "Install AWF binary")
	assert.NotContains(t, stepContent, "Copy Copilot CLI to daemon-visible path")
}

func TestBehaviorDefinedEngineMCPCapability(t *testing.T) {
	t.Run("defaults to supported", func(t *testing.T) {
		engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
		require.NoError(t, err)
		assert.True(t, engine.GetCapabilities().MCP)
	})

	t.Run("uses engine definition", func(t *testing.T) {
		def := newHarnessEngineDefinition()
		def.MCP = new(false)
		engine, err := NewBehaviorDefinedEngine(def)
		require.NoError(t, err)
		assert.False(t, engine.GetCapabilities().MCP)
	})
}

func TestBehaviorDefinedEngineHarnessValidatesAuthSecret(t *testing.T) {
	def := newHarnessEngineDefinition()
	def.Auth = []AuthBinding{{Role: "api-key", Secret: "TESTHARNESS_API_KEY"}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	step := strings.Join(engine.GetSecretValidationStep(&WorkflowData{
		Tools: NewTools(map[string]any{"github": map[string]any{}}),
	}), "\n")
	assert.Contains(t, step, "Validate TESTHARNESS_API_KEY secret")
	assert.Contains(t, step, "TESTHARNESS_API_KEY: ${{ secrets.TESTHARNESS_API_KEY }}")
	assert.NotContains(t, step, "GITHUB_MCP_SERVER_TOKEN")
}

func TestBehaviorDefinedEngineHarnessPassesAuthSecretToAWF(t *testing.T) {
	def := newHarnessEngineDefinition()
	def.Auth = []AuthBinding{{Role: "api-key", Secret: "TESTHARNESS_API_KEY"}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	steps := engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{DisplayName: "test"}), "/tmp/test.log")
	require.Len(t, steps, 2)

	executionStep := strings.Join(steps[1], "\n")
	assert.Contains(t, executionStep, "TESTHARNESS_API_KEY: ${{ secrets.TESTHARNESS_API_KEY }}")
	assert.NotContains(t, executionStep, "--exclude-env TESTHARNESS_API_KEY")
}

// TestBehaviorDefinedEngineNoHarnessScript verifies that engines without harness-script
// continue to use the direct command execution path (inline prompt substitution).
func TestBehaviorDefinedEngineNoHarnessScript(t *testing.T) {
	def := &EngineDefinition{
		ID:          "noharness",
		DisplayName: "NoHarness",
		Behaviors: &EngineBehaviorDefinition{
			Execution: &EngineExecutionDefinition{
				CommandName: "noharness-cli",
				Args:        []string{"run"},
				StepName:    "Execute NoHarness CLI",
			},
		},
	}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	workflowData := &WorkflowData{DisplayName: "test"}
	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")

	// No config-file, no harness: only the execution step
	require.Len(t, steps, 1, "should generate only execution step when no harness-script and no config-file")

	execStepContent := strings.Join(steps[0], "\n")
	assert.Contains(t, execStepContent, "noharness-cli run", "should invoke the command directly")
	assert.Contains(t, execStepContent, `"$(cat /tmp/gh-aw/aw-prompts/prompt.txt)"`, "direct execution must include inline prompt substitution")
	assert.NotContains(t, execStepContent, "GH_AW_NODE_EXEC", "should not use node harness when harness-script is absent")
	assert.NotContains(t, execStepContent, "GHAW_HARNESS_SCRIPT_EOF", "no harness write step should be present")

	def.Behaviors.Execution.ProtectedSessionCapture = true
	def.Behaviors.LogParser = `function parseLog() { return { markdown: "", logEntries: [] }; }`
	protectedEngine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	protectedSteps := protectedEngine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
	require.Len(t, protectedSteps, 2)
	protectedStepContent := strings.Join(protectedSteps[len(protectedSteps)-1], "\n")
	assert.Contains(t, protectedStepContent, "GH_AW_PROTECTED_SESSION_CAPTURE: 1")
	assert.Contains(t, protectedStepContent, "awf --config")
	assert.Contains(t, protectedStepContent, "gh-aw-protected-capture")
	assert.Contains(t, protectedStepContent, "exec noharness-cli run")
}

func TestBehaviorDefinedEngineChildSessions(t *testing.T) {
	dir := t.TempDir()
	definition := `---
engine:
  id: testharness
  behaviors:
    capabilities:
      child-sessions: true
    execution:
      command-name: testharness-cli
      step-name: Execute TestHarness CLI
---
# Engine`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "engine.md"), []byte(definition), 0600))
	workflow := `---
on: workflow_dispatch
strict: false
permissions:
  contents: read
engine:
  id: testharness
  child-sessions: true
imports:
  - engine.md
---
# Run`
	source := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(source, []byte(workflow), 0600))
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(source)
	require.NoError(t, err)
	generated, err := compiler.CompileToYAML(data, source)
	require.NoError(t, err)
	require.Equal(t, "1", agentStepEnvValue(t, generated, "GH_AW_CHILD_SESSIONS"))
}

func TestBehaviorDefinedEngineProtectedSessionCaptureValidation(t *testing.T) {
	def := newHarnessEngineDefinition()
	def.Behaviors.Execution.ProtectedSessionCapture = true

	_, err := NewBehaviorDefinedEngine(def)
	require.ErrorContains(t, err, "protected-session-capture without a log-parser")

	def.Behaviors.LogParser = `function parseLog() { return { markdown: "", logEntries: [] }; }`
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	require.NoError(t, validateProtectedSessionCaptureSandbox(engine, SandboxConfig{}, network.Config{}))
	require.ErrorContains(
		t,
		validateProtectedSessionCaptureSandbox(engine, SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}}, network.Config{}),
		"protected-session-capture requires sandbox.agent to be enabled",
	)

	def.Behaviors.LogParser = "function parseLog() {}\n" + logParserHeredocDelimiter + "\n"
	_, err = NewBehaviorDefinedEngine(def)
	require.ErrorContains(t, err, "protected-session-capture without a usable log-parser")
}

func TestProtectedSessionCaptureRequiresNativeAWF(t *testing.T) {
	require.NoError(t, validateNativeSessionCapture(nil))
	for _, test := range []struct {
		name    string
		version string
		runtime AgentRuntime
		args    []string
		wantErr string
	}{
		{name: "default"},
		{name: "first_supported", version: "v0.28.67"},
		{name: "old", version: "v0.28.66", wantErr: "requires AWF v0.28.67"},
		{name: "cloud_hypervisor", runtime: AgentRuntimeCloudHypervisor, wantErr: "does not support microVM"},
		{name: "nvx", runtime: AgentRuntimeNVX, wantErr: "does not support microVM"},
		{name: "legacy_docker", runtime: AgentRuntimeDockerSudoIptables},
		{name: "tty_argument", args: []string{"--tty"}, wantErr: "does not support sandbox.agent.args flag --tty"},
		{name: "tty_equals_argument", args: []string{"--tty=true"}, wantErr: "does not support sandbox.agent.args flag --tty"},
		{name: "dind_argument", args: []string{"--enable-dind"}, wantErr: "does not support sandbox.agent.args flag --enable-dind"},
		{name: "runtime_argument", args: []string{"--container-runtime", "nvx"}, wantErr: "does not support sandbox.agent.args flag --container-runtime"},
		{name: "runtime_equals_argument", args: []string{"--container-runtime=nvx"}, wantErr: "does not support sandbox.agent.args flag --container-runtime"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := &WorkflowData{
				Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Version: test.version, Runtime: test.runtime, Args: test.args}},
			}
			err := validateNativeSessionCapture(workflowEngineSettings(data))
			if test.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.wantErr)
				command := BuildAWFCommand(AWFCommandConfig{ProtectLogCapture: true, Run: NewMainEngineRun(data)})
				assert.NotContains(t, command, "tee ")
				assert.Contains(t, command, "exit 1")
			}
		})
	}
}

func TestBehaviorDefinedEngineConfigFileDisablesSC2016(t *testing.T) {
	def := &EngineDefinition{
		ID:          "config",
		DisplayName: "Config",
		Behaviors: &EngineBehaviorDefinition{
			ConfigFile: &EngineConfigFileDefinition{
				Path:          ".config.json",
				StepName:      "Write Config",
				Content:       `{"$schema":"https://example.com/schema.json"}`,
				MergeStrategy: behaviorConfigMergeJSON,
			},
		},
	}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	step := renderedSharedStep(engine.buildConfigFileStep())
	assert.Contains(t, step, "# shellcheck disable=SC2016\n          BASE_CONFIG=")

	def.Behaviors.ConfigFile.Content = `{"option":true}`
	step = renderedSharedStep(engine.buildConfigFileStep())
	assert.NotContains(t, step, "# shellcheck disable=SC2016")
}

// TestBehaviorDefinedEngineRenderMCPConfig verifies that the MCP gateway startup command
// is always emitted, even for engines that declare no behaviors.mcp.config-path (e.g.
// engines with `mcp: false`). Skipping it would leave the gateway container unstarted
// while AWF still attempts to attach it to the internal network.
func TestBehaviorDefinedEngineRenderMCPConfig(t *testing.T) {
	workflowData := &WorkflowData{
		DisplayName: "test",
		Tools:       NewTools(map[string]any{"safe-outputs": map[string]any{}}),
	}

	t.Run("uses default config path when mcp behavior is absent", func(t *testing.T) {
		engine, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
		require.NoError(t, err)

		var sb strings.Builder
		require.NoError(t, engine.RenderMCPConfig(&sb, workflowData.Tools.ToMap(), []string{"safe-outputs"}, workflowData))
		assert.Contains(t, sb.String(), "start_mcp_gateway.cjs", "gateway startup command must be emitted")
	})

	t.Run("uses engine config path when declared", func(t *testing.T) {
		def := newHarnessEngineDefinition()
		def.Behaviors.MCP = &EngineMCPDefinition{ConfigPath: ".custom/mcp.json"}
		engine, err := NewBehaviorDefinedEngine(def)
		require.NoError(t, err)

		var sb strings.Builder
		require.NoError(t, engine.RenderMCPConfig(&sb, workflowData.Tools.ToMap(), []string{"safe-outputs"}, workflowData))
		assert.Contains(t, sb.String(), "start_mcp_gateway.cjs", "gateway startup command must be emitted")
	})
}

// TestBehaviorDefinedEngineVersionEnvInjection verifies that when engine.version is set,
// GH_AW_ENGINE_VERSION is injected into the execution step environment.
func TestBehaviorDefinedEngineVersionEnvInjection(t *testing.T) {
	def := &EngineDefinition{
		ID:          "goose",
		DisplayName: "Goose",
		Behaviors: &EngineBehaviorDefinition{
			Execution: &EngineExecutionDefinition{
				CommandName: "goose",
				Args:        []string{"run"},
				StepName:    "Execute Goose",
			},
		},
	}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)

	t.Run("version injected when set", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "test",
			Engine:      &EngineConfig{ID: "goose", Version: "1.2.3"},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.NotEmpty(t, steps, "execution steps must not be empty")
		execStepContent := strings.Join(steps[len(steps)-1], "\n")
		assert.Contains(t, execStepContent, "GH_AW_ENGINE_VERSION: 1.2.3", "execution env should include engine version")
	})

	t.Run("version expression injected when set", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "test",
			Engine:      &EngineConfig{ID: "goose", Version: "${{ inputs.engine-version }}"},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.NotEmpty(t, steps, "execution steps must not be empty")
		execStepContent := strings.Join(steps[len(steps)-1], "\n")
		assert.Contains(t, execStepContent, "GH_AW_ENGINE_VERSION: ${{ inputs.engine-version }}", "execution env should include expression version")
	})

	t.Run("version not set when absent", func(t *testing.T) {
		workflowData := &WorkflowData{
			DisplayName: "test",
			Engine:      &EngineConfig{ID: "goose"},
		}
		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		require.NotEmpty(t, steps, "execution steps must not be empty")
		execStepContent := strings.Join(steps[len(steps)-1], "\n")
		assert.NotContains(t, execStepContent, "GH_AW_ENGINE_VERSION", "execution env should not include version when not configured")
	})
}
