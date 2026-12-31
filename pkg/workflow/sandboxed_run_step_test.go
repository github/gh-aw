//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
)

func expandSingleSandboxedRunStep(t *testing.T, stepYAML string) (map[string]any, *sandboxedStepExpansion, error) {
	t.Helper()
	var steps []any
	require.NoError(t, yaml.Unmarshal([]byte(stepYAML), &steps))
	state := new(sandboxedStepExpansion)
	expanded, err := state.expandSandboxedRunSteps(steps, "steps", workflowEngineSettings(&WorkflowData{}), nil)
	if err != nil {
		return nil, state, err
	}
	require.Len(t, expanded, 1)
	step, ok := expanded[0].(map[string]any)
	require.True(t, ok)
	return step, state, nil
}

// decodeSandboxedRunStep returns the compiled AWF config and sandbox command of
// a sandboxed run step, checking the parts every step shares.
func decodeSandboxedRunStep(t *testing.T, step map[string]any) (AWFConfigFile, string) {
	t.Helper()
	assert.Contains(t, step["shell"], `/usr/bin/env -i`)
	env, ok := step["env"].(map[string]any)
	require.True(t, ok, "sandboxed run step must set env: %v", step)
	configJSON, ok := env[sandboxedRunStepConfigEnv].(string)
	require.True(t, ok)
	require.NoError(t, validateAWFConfigJSON(configJSON))
	var config AWFConfigFile
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	command, ok := env[sandboxedRunStepCommandEnv].(string)
	require.True(t, ok)
	_, ok = env[sandboxedRunStepMountsEnv].(string)
	require.True(t, ok, "the mounts variable must always be set so job env cannot add mounts")
	return config, command
}

func TestSandboxedRunStepBuildSettings(t *testing.T) {
	source := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}}
	c := NewCompiler()
	section, err := c.prepareAgentSteps(stepBuildContext(nil, nil), source, "steps", []any{
		map[string]any{"run": "echo hi", "network": map[string]any{}},
	})
	require.NoError(t, err)
	source.Engine.ModelRouting = &CopilotModelRoutingConfig{Goal: "cost", Mode: "balanced"}
	source.Network.Firewall = &FirewallConfig{Enabled: true, Version: "v0.29.25"}
	settings := actionPinServices{validateAWF: true}.settings(source)
	bound, err := bindSandboxedSteps(section, settings, nil)
	require.NoError(t, err)
	config, _ := decodeSandboxedRunStep(t, bound[0])
	require.Contains(t, config.Schema, "/v0.29.25/")
	require.Empty(t, config.Container.Images)
	require.NotEmpty(t, config.Container.ImageTag)

	// Simulate invalid compiler output, not an invalid author setting.
	section[0]["sandbox"].(pendingSandbox).config.LogLevel = "invalid"
	_, err = bindSandboxedSteps(section, settings, nil)
	require.ErrorContains(t, err, "invalid generated AWF config")
	_, err = bindSandboxedSteps(section, workflowEngineSettings(source), nil)
	require.NoError(t, err)
}

func TestSandboxedRunStepKeepsEnclaveDigestsWithDefaultRouting(t *testing.T) {
	data := enclaveWorkflowData(true, false, 30, 30)
	data.Engine = &EngineConfig{ID: "copilot"}
	c := NewCompiler()
	section, err := c.prepareAgentSteps(stepBuildContext(nil, nil), data, "steps", []any{
		map[string]any{"run": "echo hi", "network": map[string]any{}},
	})
	require.NoError(t, err)
	data.Engine.ModelRouting = &CopilotModelRoutingConfig{Goal: "cost", Mode: "balanced"}
	bound, err := bindSandboxedSteps(section, workflowEngineSettings(data), nil)
	require.NoError(t, err)
	config, _ := decodeSandboxedRunStep(t, bound[0])
	require.Contains(t, config.Container.ImageTag, "enclave-script=")
	require.Contains(t, config.Container.ImageTag, "enclave-mcp-server=")
}

func TestSandboxedRunStepShell(t *testing.T) {
	shell := sandboxedRunStepShell()
	withoutPlaceholder := strings.ReplaceAll(shell, "{0}", "")
	assert.NotContains(t, withoutPlaceholder, "{", "custom shell must not contain format braces besides {0}")
	assert.NotContains(t, withoutPlaceholder, "}", "custom shell must not contain format braces besides {0}")
	command, args, found := strings.Cut(shell, " ")
	require.True(t, found)
	assert.Equal(t, "/bin/bash", command)
	argv := parseDotNetUnixArguments(strings.ReplaceAll(args, "{0}", "/runner/temp/script"))
	require.Len(t, argv, 4)
	assert.Equal(t, "-pc", argv[0])
	assert.Contains(t, argv[1], "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin; export PATH;")
	assert.NotContains(t, argv[1], "unset ")
	assert.Contains(t, argv[1], `trap 'status=$?;`)
	assert.Contains(t, argv[1], `step-$GH_AW_AWF_STEP_INDEX.tsv`)
	assert.Contains(t, argv[1], `d=$(mktemp -d "$RUNNER_TEMP/gh-aw-sandboxed-run.XXXXXX")`)
	assert.Contains(t, argv[1], `"$RUNNER_TEMP/gh-aw-sandboxed-run-awf/bin/awf"`)
	assert.Equal(t, "awf", argv[2])
	assert.Equal(t, "/runner/temp/script", argv[3])
}

func TestSandboxedRunStepOTLPSignalHeadersExcludedFromAgent(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  string
		want bool
	}{
		{name: "configured", env: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://example.test\n", want: true},
		{name: "not configured", env: "env:\n  KEEP: yes\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{Env: WorkflowEnv{YAML: tt.env}, Engine: &EngineConfig{ID: "copilot"}}
			args := BuildAWFArgs(AWFCommandConfig{Run: NewMainEngineRun(data)})
			for _, name := range []string{"OTEL_EXPORTER_OTLP_TRACES_HEADERS", "OTEL_EXPORTER_OTLP_METRICS_HEADERS", "OTEL_EXPORTER_OTLP_LOGS_HEADERS"} {
				assert.Equal(t, tt.want, slices.Contains(args, name), name)
			}
		})
	}
}

func TestExpandSandboxedRunSteps(t *testing.T) {
	const defaultCommand = `cd "$GITHUB_WORKSPACE" && exec bash -e /tmp/gh-aw-sandboxed-run/step`
	tests := []struct {
		name     string
		stepYAML string
		command  string
		check    func(t *testing.T, config AWFConfigFile)
	}{
		{
			name:     "empty allowed list blocks all network access",
			stepYAML: "- run: echo hi\n  network:\n    allowed: []\n",
			command:  defaultCommand,
			check: func(t *testing.T, config AWFConfigFile) {
				assert.Equal(t, []string{}, config.Network.AllowDomains)
				assert.Empty(t, config.Network.BlockDomains)
				assert.Empty(t, config.Container.Mounts, "mounts are passed with --mount, which replaces config mounts")
				assert.False(t, config.Environment.EnvAll)
				assert.Empty(t, config.Environment.ExcludeEnv)
				assert.NotEmpty(t, config.Schema)
				assert.NotEmpty(t, config.Container.ImageTag)
				assert.Nil(t, config.Logging)
			},
		},
		{
			name:     "sandbox only uses the defaults ecosystem",
			stepYAML: "- run: echo hi\n  sandbox:\n    memory: 4g\n",
			command:  defaultCommand,
			check: func(t *testing.T, config AWFConfigFile) {
				assert.Contains(t, config.Network.AllowDomains, "json.schemastore.org")
				assert.Equal(t, "4g", config.Container.MemoryLimit)
			},
		},
		{
			name:     "ecosystems, blocked domains and log level",
			stepYAML: "- run: npm ci\n  network:\n    allowed: [node, \"*.example.org\"]\n    blocked: [bad.example.org]\n    firewall:\n      log-level: debug\n",
			command:  defaultCommand,
			check: func(t *testing.T, config AWFConfigFile) {
				assert.Contains(t, config.Network.AllowDomains, "registry.npmjs.org")
				assert.Contains(t, config.Network.AllowDomains, "*.example.org")
				assert.Equal(t, []string{"bad.example.org"}, config.Network.BlockDomains)
				require.NotNil(t, config.Logging)
				assert.Equal(t, "debug", config.Logging.LogLevel)
			},
		},
		{
			name:     "explicit bash keeps the runner bash flags",
			stepYAML: "- run: echo hi\n  shell: bash\n  network: {}\n",
			command:  `cd "$GITHUB_WORKSPACE" && exec bash --noprofile --norc -eo pipefail /tmp/gh-aw-sandboxed-run/step`,
		},
		{
			name:     "python shell",
			stepYAML: "- run: print(1)\n  shell: python\n  network: {}\n",
			command:  `cd "$GITHUB_WORKSPACE" && exec python /tmp/gh-aw-sandboxed-run/step`,
		},
		{
			name:     "custom shell template",
			stepYAML: "- run: print 1\n  shell: perl -w {0}\n  network: {}\n",
			command:  `cd "$GITHUB_WORKSPACE" && exec perl -w /tmp/gh-aw-sandboxed-run/step`,
		},
		{
			name:     "relative working directory",
			stepYAML: "- run: ls\n  working-directory: ./web\n  network: {}\n",
			command:  `cd "$GITHUB_WORKSPACE/web" && exec bash -e /tmp/gh-aw-sandboxed-run/step`,
		},
		{
			name:     "absolute working directory",
			stepYAML: "- run: ls\n  working-directory: /opt/app\n  network: {}\n",
			command:  `cd "/opt/app" && exec bash -e /tmp/gh-aw-sandboxed-run/step`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step, state, err := expandSingleSandboxedRunStep(t, tt.stepYAML)
			require.NoError(t, err)
			assert.NotContains(t, step, "network")
			assert.NotContains(t, step, "sandbox")
			assert.True(t, state.sections["steps"])
			config, command := decodeSandboxedRunStep(t, step)
			assert.Equal(t, `while IFS= read -r -d '' GH_AW_AWF_ENV_ENTRY; do export "$GH_AW_AWF_ENV_ENTRY" || exit; done < /tmp/gh-aw-sandboxed-run/env && `+tt.command, command)
			if tt.check != nil {
				tt.check(t, config)
			}
		})
	}
}

func TestExpandSandboxedRunStepsMergesUserEnv(t *testing.T) {
	step, _, err := expandSingleSandboxedRunStep(t, "- run: echo $NAME\n  env:\n    NAME: world\n  network: {}\n")
	require.NoError(t, err)
	env, ok := step["env"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "world", env["NAME"])
	assert.Contains(t, env, sandboxedRunStepConfigEnv)
	assert.Contains(t, env, sandboxedRunStepCommandEnv)
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		assert.Empty(t, env[name], name)
	}
	assert.Contains(t, step["shell"], `\"NAME=$NAME\"`)
	assert.Contains(t, env[sandboxedRunStepConfigEnv], `"envAll":false`)
}

func TestSandboxedRunStepOnlyIncludesExplicitStepEnv(t *testing.T) {
	workflowData := &WorkflowData{Env: WorkflowEnv{YAML: "env:\n  WORKFLOW_VALUE: plain\n  OVERRIDE: ${{ secrets.PRIVATE }}\n"}}
	configMap := map[string]any{
		"env": map[string]any{"JOB_VALUE": "plain", "NULL_BINDING": "${{ secrets.PRIVATE }}"},
		"steps": []any{
			map[string]any{
				"run":     "echo ok",
				"network": map[string]any{},
				"env": map[string]any{
					"OVERRIDE":     "step-scoped override",
					"STEP_SECRET":  "${{ secrets.STEP_TOKEN }}",
					"NULL_BINDING": nil,
				},
			},
		},
	}
	expanded, hasSandboxed, err := new(sandboxedStepExpansion).expandCustomJobSandboxedRunSteps("prepare", configMap, workflowEngineSettings(workflowData), nil)
	require.NoError(t, err)
	require.True(t, hasSandboxed)
	steps, ok := expanded["steps"].([]any)
	require.True(t, ok)
	require.Len(t, steps, 1)
	step, ok := steps[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, sandboxedRunStepShell("OVERRIDE", "STEP_SECRET"), step["shell"])
}

func TestSandboxedRunStepsRejectHostStartupEnv(t *testing.T) {
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		t.Run(name, func(t *testing.T) {
			_, _, err := expandSingleSandboxedRunStep(t, "- run: echo ok\n  env:\n    "+name+": malicious\n  network: {}\n")
			require.ErrorContains(t, err, "reserved for sandboxed run steps")
		})
	}
}

func TestExpandSandboxedRunStepsRemovesHostWorkingDirectoryAndKeepsOtherSteps(t *testing.T) {
	var steps []any
	require.NoError(t, yaml.Unmarshal([]byte("- run: echo plain\n- run: ls\n  working-directory: web\n  network: {}\n"), &steps))
	data := &WorkflowData{}
	var state sandboxedStepExpansion
	expanded, err := state.expandSandboxedRunSteps(steps, "post-steps", workflowEngineSettings(data), nil)
	require.NoError(t, err)
	require.Len(t, expanded, 2)
	assert.Equal(t, steps[0], expanded[0])
	assert.NotContains(t, expanded[1].(map[string]any), "working-directory")
	_, command := decodeSandboxedRunStep(t, expanded[1].(map[string]any))
	assert.Contains(t, command, `cd "$GITHUB_WORKSPACE/web"`)
	assert.Equal(t, map[string]bool{"post-steps": true}, state.sections)
}

func TestWriteSandboxedInstallDoesNotChangeMergedSteps(t *testing.T) {
	data := &WorkflowData{PreSteps: stepList{{"run": "echo hi"}}, SandboxedInstallSection: "pre-steps"}
	result := &agentResult{}
	result.addAgentSection(data, "pre-steps", data.PreSteps)
	install := sandboxedRunAWFInstallStep(data)
	require.True(t, strings.HasPrefix(renderAgentSteps(t, result), renderedSharedStep(install)))
	require.Contains(t, renderAgentSteps(t, result), "echo hi")
	require.Equal(t, stepList{{"run": "echo hi"}}, data.PreSteps)
}

func TestSandboxedInstallerLayoutWithCustomizedRuntime(t *testing.T) {
	data := &WorkflowData{SandboxedInstallSection: "steps", Steps: testSteps(t, `steps:
  - uses: actions/setup-node@v4
    with:
      node-version: '16'
  - run: node --version
`)}
	c := NewCompiler()
	layout, steps, checkout, err := c.standaloneSteps().prepareRuntimeSetupAndCheckoutInfo(c.engineBinding, data, data.Steps, agentCheckouts{})
	require.NoError(t, err)
	require.Equal(t, data.Steps, steps)
	var expected strings.Builder
	result := new(agentResult)
	require.NoError(t, emitCustomSteps(result, steps, checkout, layout, c.report.Warning))
	expected.WriteString(renderedSharedStep(sandboxedRunAWFInstallStep(data)))
	expected.WriteString(strings.Join(testRenderedList(setupSection(data.Steps)), ""))
	require.Equal(t, expected.String(), renderAgentSteps(t, result))
}

func TestSandboxedInstallerKeepsStartupEnvironmentWithProxy(t *testing.T) {
	data := &WorkflowData{Steps: stepList{{"run": "echo hi"}}, SandboxedInstallSection: "steps"}
	result := new(agentResult)
	install := sandboxedRunAWFInstallStep(data)
	require.NoError(t, writeCustomSteps(result, data.Steps, customStepLayout{sandboxedInstall: &install, proxy: true}, NewCompiler().report.Warning))
	var written stepList
	require.NoError(t, yaml.Unmarshal([]byte(renderAgentSteps(t, result)), &written))
	require.Len(t, written, 2)
	env := written[0]["env"].(map[string]any)
	for _, key := range sandboxedRunStepHostStartupEnvVarNames {
		require.Contains(t, env, key)
		require.Empty(t, env[key], key)
	}
	require.Contains(t, env, "GH_HOST")
	require.Equal(t, stepList{{"run": "echo hi"}}, data.Steps)
}

func TestExpandSandboxedRunStepsAllowsSequentialStepsBesideParallelGroups(t *testing.T) {
	var steps []any
	require.NoError(t, yaml.Unmarshal([]byte("- parallel:\n    - run: a\n    - run: b\n- run: c\n  background: false\n  network: {}\n"), &steps))
	expanded, err := new(sandboxedStepExpansion).expandSandboxedRunSteps(steps, "steps", workflowEngineSettings(&WorkflowData{}), nil)
	require.NoError(t, err)
	require.Len(t, expanded, 2)
	assert.Equal(t, steps[0], expanded[0])
	assert.Equal(t, sandboxedRunStepShell(), expanded[1].(map[string]any)["shell"])
}

func expandSandboxedRunStepWithFirewallVersion(t *testing.T, version string) (map[string]any, error) {
	t.Helper()
	var steps []any
	require.NoError(t, yaml.Unmarshal([]byte("- run: echo hi\n  network: {}\n"), &steps))
	data := &WorkflowData{Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: version}}}
	expanded, err := new(sandboxedStepExpansion).expandSandboxedRunSteps(steps, "steps", workflowEngineSettings(data), nil)
	if err != nil {
		return nil, err
	}
	require.Len(t, expanded, 1)
	return expanded[0].(map[string]any), nil
}

func TestExpandSandboxedRunStepsRejectsCustomMounts(t *testing.T) {
	_, _, err := expandSingleSandboxedRunStep(t, "- run: ls\n  sandbox:\n    mounts: [/z:/z:ro]\n")
	require.ErrorContains(t, err, "custom sandbox mounts are temporarily disabled")
}

func TestExpandSandboxedRunStepRequiresAWFHomeSupport(t *testing.T) {
	for _, version := range []string{"v0.25.0", "v0.29.14", "main"} {
		t.Run(version, func(t *testing.T) {
			_, err := expandSandboxedRunStepWithFirewallVersion(t, version)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "require AWF v0.29.15 or newer")
			assert.Contains(t, err.Error(), "The effective AWF version is "+version)
		})
	}
	for _, version := range []string{"v0.29.15", "latest"} {
		t.Run(version, func(t *testing.T) {
			step, err := expandSandboxedRunStepWithFirewallVersion(t, version)
			require.NoError(t, err)
			config, _ := decodeSandboxedRunStep(t, step)
			assert.False(t, config.Environment.EnvAll)
		})
	}
}

func TestExpandSandboxedRunStepRejectsArcDind(t *testing.T) {
	var steps []any
	require.NoError(t, yaml.Unmarshal([]byte("- run: echo hi\n  network: {}\n"), &steps))
	data := &WorkflowData{Runner: runner.Config{Topology: runner.TopologyArcDind}}
	_, err := new(sandboxedStepExpansion).expandSandboxedRunSteps(steps, "steps", workflowEngineSettings(data), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not supported on ARC/DinD runners")
}

func TestExpandSandboxedRunStepRejectsExpressionsInGeneratedEnv(t *testing.T) {
	var steps []any
	require.NoError(t, yaml.Unmarshal([]byte("- run: echo hi\n  network: {}\n"), &steps))
	data := &WorkflowData{
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Images: map[string]string{"agent": "${{ vars.AGENT_IMAGE }}"}}},
	}
	_, err := new(sandboxedStepExpansion).expandSandboxedRunSteps(steps, "steps", workflowEngineSettings(data), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must not contain GitHub Actions expressions")
}

func TestExpandSandboxedRunStepsRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name     string
		stepYAML string
		errText  string
	}{
		{"uses step", "- uses: actions/checkout@v4\n  network: {}\n", "only supported on 'run' steps"},
		{"missing run", "- name: x\n  sandbox: {}\n", "must define a 'run' script"},
		{"powershell", "- run: dir\n  shell: pwsh\n  network: {}\n", "only support Linux shells"},
		{"shell without placeholder", "- run: x\n  shell: perl\n  network: {}\n", "template containing {0}"},
		{"reserved env", "- run: x\n  env:\n    GH_AW_AWF_RUN: x\n  network: {}\n", "reserved for sandboxed run steps"},
		{"reserved mounts env", "- run: x\n  env:\n    GH_AW_AWF_MOUNTS: --mount /:/host\n  network: {}\n", "reserved for sandboxed run steps"},
		{"reserved bash startup hook", "- run: x\n  env:\n    BASH_ENV: /path/to/hook\n  network: {}\n", "reserved for sandboxed run steps"},
		{"reserved runtime token", "- run: x\n  env:\n    ACTIONS_RUNTIME_TOKEN: token\n  network: {}\n", "reserved for sandboxed run steps"},
		{"invalid env name", "- run: x\n  env:\n    'NAME; bad': value\n  network: {}\n", "must be shell identifiers"},
		{"root mount", "- run: x\n  sandbox:\n    mounts: [\"/:/host\"]\n", "canonical absolute literal paths"},
		{"dot root mount", "- run: x\n  sandbox:\n    mounts: [\"/./:/hostroot:rw\"]\n", "canonical absolute literal paths"},
		{"double slash root mount", "- run: x\n  sandbox:\n    mounts: [\"//:/hostroot\"]\n", "canonical absolute literal paths"},
		{"parent traversal mount", "- run: x\n  sandbox:\n    mounts: [\"/tmp/..:/hostroot\"]\n", "canonical absolute literal paths"},
		{"docker socket mount", "- run: x\n  sandbox:\n    mounts: [\"/var/run/docker.sock:/tmp/d.sock:rw\"]\n", "host Docker socket"},
		{"docker socket parent mount", "- run: x\n  sandbox:\n    mounts: [\"/run:/x:ro\"]\n", "host Docker socket"},
		{"mount over script directory", "- run: x\n  sandbox:\n    mounts: [\"/opt/x:/tmp/gh-aw-sandboxed-run:rw\"]\n", "is reserved"},
		{"mount over script parent", "- run: x\n  sandbox:\n    mounts: [\"/opt/x:/tmp:rw\"]\n", "is reserved"},
		{"valid mount is disabled", "- run: x\n  sandbox:\n    mounts: [\"/opt/cache:/cache:ro\"]\n", "custom sandbox mounts are temporarily disabled"},
		{"expression in custom shell", "- run: x\n  shell: perl ${{ inputs.flag }} {0}\n  network: {}\n", "must use a literal executable"},
		{"variable in custom shell", "- run: x\n  shell: $INTERP {0}\n  network: {}\n", "must use a literal executable"},
		{"extra braces in custom shell", "- run: x\n  shell: perl {1} {0}\n  network: {}\n", "must use a literal executable"},
		{"separator in custom shell", "- run: x\n  shell: 'perl {0};'\n  network: {}\n", "must use a literal executable"},
		{"redirection in custom shell", "- run: x\n  shell: 'perl {0} > report'\n  network: {}\n", "must use a literal executable"},
		{"expansion in custom shell", "- run: x\n  shell: 'perl *.pl {0}'\n  network: {}\n", "must use a literal executable"},
		{"multiline custom shell", "- run: x\n  shell: |\n    perl {0}\n  network: {}\n", "must be a single-line template"},
		{"expression working directory", "- run: x\n  working-directory: ${{ inputs.dir }}\n  network: {}\n", "literal working-directory"},
		{"control character working directory", "- run: x\n  working-directory: \"a\\u0007b\"\n  network: {}\n", "literal working-directory"},
		{"wildcard all", "- run: x\n  network:\n    allowed: [\"*\"]\n", "allow-all wildcard"},
		{"expression domain", "- run: x\n  network:\n    allowed: [\"${{ vars.HOST }}\"]\n", "characters that are not allowed"},
		{"unknown ecosystem", "- run: x\n  network:\n    allowed: [nodez]\n", "not a valid ecosystem identifier"},
		{"unknown network key", "- run: x\n  network:\n    allow: [node]\n", "unknown step-level network field"},
		{"unknown sandbox key", "- run: x\n  sandbox:\n    cpus: 2\n", "unknown step-level sandbox field"},
		{"relative mount", "- run: x\n  sandbox:\n    mounts: [cache:/cache]\n", "absolute literal paths"},
		{"mount with expansion", "- run: x\n  sandbox:\n    mounts: [\"$HOME:/home:ro\"]\n", "absolute literal paths"},
		{"invalid memory", "- run: x\n  sandbox:\n    memory: lots\n", "memory must be a size"},
		{"invalid log level", "- run: x\n  network:\n    firewall:\n      log-level: loud\n", "invalid log-level"},
		{"background", "- run: x\n  background: true\n  network: {}\n", "cannot run in the background"},
		{"background expression", "- run: x\n  background: ${{ inputs.bg }}\n  sandbox: {}\n", "cannot run in the background"},
		{"parallel group", "- parallel:\n    - run: a\n    - run: b\n      network: {}\n", "inside a 'parallel' group"},
		{"nested parallel group", "- parallel:\n    - parallel:\n        - run: b\n          sandbox: {}\n", "inside a 'parallel' group"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := expandSingleSandboxedRunStep(t, tt.stepYAML)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errText)
			assert.Contains(t, err.Error(), "steps[0]")
		})
	}
}

func TestSandboxedRunStepsCompile(t *testing.T) {
	tmpDir := testutil.TempDir(t, "sandboxed-run-steps")
	workflowContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: claude
pre-steps:
  - name: Probe without network
    run: curl -sS https://example.com || echo blocked
    network:
      allowed: []
steps:
  - name: Install dependencies
    run: npm ci
    network:
      allowed: [node]
post-steps:
  - name: Plain post-step
    run: echo done
---

# Sandboxed run steps
`
	workflowFile := filepath.Join(tmpDir, "sandboxed-run-steps.md")
	require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0644))

	compiler := NewFileCompiler(CompilerOptions{BatchMode: true})
	require.NoError(t, compiler.CompileWorkflow(workflowFile))
	assert.Equal(t, 1, compiler.BatchReport().FeatureUsage["Using experimental feature: sandboxed run steps"])
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "sandboxed-run-steps.lock.yml"))
	require.NoError(t, err)
	lockYAML := string(lockContent)

	var lock struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(lockContent, &lock))
	steps := lock.Jobs["agent"].Steps
	stepIndex := func(name string) int {
		for i, step := range steps {
			if step["name"] == name {
				return i
			}
		}
		return -1
	}

	installCount := 0
	for _, step := range steps {
		if step["name"] == "Install AWF binary for sandboxed run steps" {
			installCount++
			assert.Equal(t, "always()", step["if"], "post-steps may run after an earlier agent failure")
			assert.Contains(t, step["run"], "--sandboxed-run")
			assert.Contains(t, step["run"], "--rootless")
			assert.Contains(t, step["shell"], "/bin/bash")
		}
	}
	assert.Equal(t, 1, installCount, "sandboxed run steps need a dedicated private AWF install")
	install, probe, deps := stepIndex("Install AWF binary for sandboxed run steps"), stepIndex("Probe without network"), stepIndex("Install dependencies")
	require.NotEqual(t, -1, install)
	require.NotEqual(t, -1, probe)
	require.NotEqual(t, -1, deps)
	assert.Equal(t, install+1, probe, "AWF must be installed immediately before the first sandboxed pre-step")

	probeConfig, _ := decodeSandboxedRunStep(t, steps[probe])
	assert.Equal(t, []string{}, probeConfig.Network.AllowDomains)
	depsConfig, _ := decodeSandboxedRunStep(t, steps[deps])
	assert.Contains(t, depsConfig.Network.AllowDomains, "registry.npmjs.org")
	assert.NotContains(t, steps[deps], "network")
	assert.NotContains(t, lockYAML, "allowed: []")

	post := stepIndex("Plain post-step")
	require.NotEqual(t, -1, post)
	assert.NotContains(t, steps[post], "shell")
	collector, upload := stepIndex("Collect sandboxed run-step activity"), stepIndex("Upload agent artifacts")
	require.NotEqual(t, -1, collector)
	require.NotEqual(t, -1, upload)
	assert.Greater(t, collector, post)
	assert.Less(t, collector, upload)
	collectorRun, ok := steps[collector]["run"].(string)
	require.True(t, ok)
	assert.True(t, strings.HasPrefix(collectorRun, "export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n"))
	assert.Contains(t, steps[collector]["run"], "durationMs")
	assert.Contains(t, steps[collector]["run"], "sandboxed-run-steps.jsonl")
	artifactPaths := steps[upload]["with"].(map[string]any)["path"]
	assert.Contains(t, artifactPaths, sandboxedRunStepEventArtifact)
}

func TestSandboxedRunStepsCompileInCustomJob(t *testing.T) {
	tmpDir := testutil.TempDir(t, "sandboxed-run-steps-job")
	workflowContent := `---
on: workflow_dispatch
permissions:
  contents: read
engine: claude
jobs:
  prepare:
    runs-on: ubuntu-latest
    steps:
      - name: Plain step
        run: echo hi
      - name: Process data
        run: python3 process.py
        network:
          allowed: [python]
  plain:
    runs-on: ubuntu-latest
    steps:
      - run: echo plain
---

# Sandboxed run steps in custom jobs
`
	workflowFile := filepath.Join(tmpDir, "sandboxed-run-steps-job.md")
	require.NoError(t, os.WriteFile(workflowFile, []byte(workflowContent), 0644))

	compiler := NewFileCompiler(CompilerOptions{BatchMode: true})
	require.NoError(t, compiler.CompileWorkflow(workflowFile))
	assert.Equal(t, 1, compiler.BatchReport().FeatureUsage["Using experimental feature: sandboxed run steps"])
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "sandboxed-run-steps-job.lock.yml"))
	require.NoError(t, err)

	var lock struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(lockContent, &lock))

	stepIndex := func(steps []map[string]any, name string) int {
		for i, step := range steps {
			if step["name"] == name {
				return i
			}
		}
		return -1
	}

	steps := lock.Jobs["prepare"].Steps
	setup, install, plain, process := stepIndex(steps, "Setup Scripts"), stepIndex(steps, "Install AWF binary for sandboxed run steps"), stepIndex(steps, "Plain step"), stepIndex(steps, "Process data")
	require.NotEqual(t, -1, setup, "custom job with sandboxed steps needs the setup action for the AWF installer")
	require.NotEqual(t, -1, install)
	require.NotEqual(t, -1, process)
	assert.Less(t, setup, install)
	assert.Less(t, install, plain, "AWF must be installed before the job's own steps")
	assert.Equal(t, "always()", steps[install]["if"])
	assert.Contains(t, steps[install]["run"], "--rootless --sandboxed-run")
	assert.NotContains(t, steps[process], "network")
	processConfig, _ := decodeSandboxedRunStep(t, steps[process])
	assert.Contains(t, processConfig.Network.AllowDomains, "pypi.org")
	assert.NotContains(t, steps[plain], "shell")

	plainSteps := lock.Jobs["plain"].Steps
	assert.Equal(t, -1, stepIndex(plainSteps, "Install AWF binary for sandboxed run steps"), "jobs without sandboxed steps must not install AWF")
	assert.Equal(t, -1, stepIndex(plainSteps, "Setup Scripts"))

	agentSteps := lock.Jobs["agent"].Steps
	installs := 0
	for _, step := range agentSteps {
		if step["name"] == "Install AWF binary" {
			installs++
		}
	}
	assert.Equal(t, 1, installs, "custom job sandboxed steps must not affect the agent's AWF install")
}

func TestSandboxedRunStepsRejectedInCustomJobSetupSteps(t *testing.T) {
	_, _, err := new(sandboxedStepExpansion).expandCustomJobSandboxedRunSteps("prepare", map[string]any{
		"setup-steps": []any{map[string]any{"run": "echo hi", "network": map[string]any{}}},
	}, workflowEngineSettings(&WorkflowData{}), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "jobs.prepare.setup-steps[0]")
}
