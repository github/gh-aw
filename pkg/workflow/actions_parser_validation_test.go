//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileCustomParallelSteps(t *testing.T) {
	const env = `${{ fromJSON('{"A":"1"}') }}`
	const steps = `steps:
  - id: setup_task
    run: sleep 5
    background: true
  - wait: setup_task
  - id: cancel_task
    run: sleep 10
    background: true
  - cancel: cancel_task
  - wait-all:
  - parallel:
      - run: echo "$A"
        env: ` + env + `
        timeout-minutes: ${{ github.run_attempt }}
      - run: echo build
  - parallel:
      - uses: actions/checkout@v4
        with:
          persist-credentials: false
`
	for _, skip := range []bool{false, true} {
		t.Run(map[bool]string{false: "validated", true: "default"}[skip], func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(skip), WithLint(true))
			path := t.TempDir() + "/test.md"
			data, err := compiler.ParseWorkflowString(customStepTestWorkflow(steps), path)
			require.NoError(t, err)
			lock, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)

			var generated struct {
				Jobs map[string]struct {
					Steps []map[string]any `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(lock), &generated))
			var custom []map[string]any
			for _, step := range generated.Jobs["agent"].Steps {
				if _, ok := step["background"]; ok {
					custom = append(custom, step)
				}
				for _, key := range []string{"wait", "cancel", "wait-all", "parallel"} {
					if _, ok := step[key]; ok {
						custom = append(custom, step)
					}
				}
			}
			require.Len(t, custom, 7)
			assert.Equal(t, map[string]any{"id": "setup_task", "run": "sleep 5", "background": true}, custom[0])
			assert.Equal(t, map[string]any{"wait": "setup_task"}, custom[1])
			assert.Equal(t, map[string]any{"id": "cancel_task", "run": "sleep 10", "background": true}, custom[2])
			assert.Equal(t, map[string]any{"cancel": "cancel_task"}, custom[3])
			assert.Equal(t, map[string]any{"wait-all": nil}, custom[4])
			assert.Equal(t, []any{
				map[string]any{"run": `echo "$A"`, "env": env, "timeout-minutes": "${{ github.run_attempt }}"},
				map[string]any{"run": "echo build"},
			}, custom[5]["parallel"])
			require.IsType(t, []any{}, custom[6]["parallel"])
			nested := custom[6]["parallel"].([]any)
			require.Len(t, nested, 1)
			assert.Regexp(t, `^actions/checkout@[0-9a-f]{40}$`, nested[0].(map[string]any)["uses"])
			assert.Equal(t, map[string]any{"persist-credentials": false}, nested[0].(map[string]any)["with"])
		})
	}
}

func TestCompileParallelAndSequentialActionsShareSelectedVersion(t *testing.T) {
	t.Chdir(t.TempDir())
	const sha = "0123456789abcdef0123456789abcdef01234567"
	compiler := NewCompiler(WithNoEmit(true), WithLint(true))
	compiler.GetSharedActionCache().Set("actions/checkout", "v999.0.0", sha)
	path := t.TempDir() + "/test.md"
	data, err := compiler.ParseWorkflowString(customStepTestWorkflow(`steps:
  - uses: actions/checkout
    with:
      persist-credentials: false
  - parallel:
      - parallel:
          - uses: actions/checkout
            with:
              persist-credentials: false
`), path)
	require.NoError(t, err)
	lock, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	count := 0
	for line := range strings.Lines(lock) {
		if strings.Contains(line, "uses: actions/checkout@") {
			require.Contains(t, line, "uses: actions/checkout@"+sha)
			count++
		}
	}
	require.GreaterOrEqual(t, count, 3, "nested, sequential and generated checkouts must use the selected pin")
}

func TestCompileStrictImportedParallelShellBindings(t *testing.T) {
	for _, tc := range []struct{ name, script, bindings, want string }{
		{"missing token", "gh issue list", "", "shell script validation"},
		{"inline tool cache", "echo ${{ runner.tool_cache }}", "", "runner.tool_cache"},
		{"explicit bindings", `gh issue list; echo "$TOOL_CACHE"`, `
        env:
          GH_TOKEN: ${{ github.token }}
          TOOL_CACHE: ${{ runner.tool_cache }}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeWorkflowFile(t, dir, "shared.md", "---\npre-steps:\n  - parallel:\n      - run: "+tc.script+tc.bindings+"\n---\n")
			writeWorkflowFile(t, dir, "test.md", customStepTestWorkflow("strict: true\nimports: [shared.md]\n"))
			path := dir + "/test.md"
			compiler := NewCompiler(WithNoEmit(true), WithLint(true))
			data, err := compiler.ParseWorkflowFile(path)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
				require.ErrorContains(t, err, "shared.md: pre-steps")
				return
			}
			require.NoError(t, err)
			lock, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			require.Contains(t, lock, "GH_TOKEN: ${{ github.token }}")
			require.Contains(t, lock, "TOOL_CACHE: ${{ runner.tool_cache }}")
		})
	}
}

func TestRejectInvalidCustomParallelStepsAtSource(t *testing.T) {
	for _, test := range []struct{ name, step, want string }{
		{"multiple kinds", "run: echo build\n    wait: setup_task", "exactly one"},
		{"invalid background", "run: echo build\n    background: 'true'", "background must be a boolean"},
		{"background on wait", "wait: setup_task\n    background: true", "wait step cannot declare background"},
		{"invalid wait", "wait: []", "wait must be"},
		{"invalid wait-all", "wait-all: setup_task", "wait-all must be"},
		{"invalid cancel", "cancel: [setup_task]", "cancel must be"},
		{"empty parallel", "parallel: []", "parallel must be"},
		{"unknown nested field", "parallel:\n      - run: echo build\n        unknown: true", `unsupported GitHub Actions step property "unknown"`},
		{"invalid env", "run: echo build\n    env: not-an-expression", "env must be"},
		{"mixed env expression", "run: echo build\n    env: 'prefix ${{ fromJSON(inputs.environment) }}'", "env must be"},
		{"multiple env expressions", "run: echo build\n    env: '${{ inputs.first }} and ${{ inputs.second }}'", "env must be"},
		{"opaque env shell interpolation", "run: echo ${{ env.VALUE }}\n    env: ${{ fromJSON(inputs.environment) }}", "run expressions cannot read env.*"},
		{"sandboxed background", "run: echo build\n    background: true\n    network: {}", "cannot run in the background"},
		{"sandboxed parallel", "parallel:\n      - run: echo build\n        network: {}", "inside a 'parallel' group"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := customStepTestWorkflow("steps:\n  - " + test.step + "\n")
			_, err := NewCompiler().ParseWorkflowString(source, t.TempDir()+"/test.md")
			require.ErrorContains(t, err, test.want)
			require.ErrorContains(t, err, "steps")
		})
	}
}

func TestCompileCustomJobParallelSteps(t *testing.T) {
	const jobs = `jobs:
  custom:
    runs-on: ubuntu-latest
    steps:
      - id: first
        run: sleep 1
        background: true
      - id: second
        run: sleep 2
        background: true
      - wait: [first, second]
      - wait-all: false
      - parallel:
          - uses: actions/checkout@v4
            if: false
          - run: echo "$A"
            env: ${{ fromJSON('{"A":"1"}') }}
          - run: echo ready
            env:
              TOKEN: ${{ secrets.TEST_TOKEN }}
`
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
	path := t.TempDir() + "/test.md"
	source := strings.Replace(customStepTestWorkflow(jobs), "permissions:\n", "strict: true\npermissions:\n", 1)
	data, err := compiler.ParseWorkflowString(source, path)
	require.NoError(t, err)
	lock, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	assert.Contains(t, lock, "persist-credentials: false")
	assert.Contains(t, lock, "wait-all: false")
	var generated struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &generated))
	var wait, nested map[string]any
	for _, step := range generated.Jobs["custom"].Steps {
		if _, ok := step["wait"]; ok {
			wait = step
		}
		if children, ok := step["parallel"].([]any); ok {
			require.Len(t, children, 3)
			nested = children[0].(map[string]any)
		}
	}
	assert.Equal(t, []any{"first", "second"}, wait["wait"])
	assert.Equal(t, "false", nested["if"])
	assert.Equal(t, map[string]any{"persist-credentials": false}, nested["with"])
	assert.Regexp(t, `^actions/checkout@[0-9a-f]{40}$`, nested["uses"])
}

func TestCompileWholeExpressionStepEnvWithLint(t *testing.T) {
	source := customStepTestWorkflow(`steps:
  - run: echo "$CI"
    env: ${{ fromJSON('{"CI":"true"}') }}
    timeout-minutes: ${{ inputs.timeout }}
`)
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
	path := t.TempDir() + "/test.md"
	data, err := compiler.ParseWorkflowString(source, path)
	require.NoError(t, err)
	lock, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	assert.Contains(t, lock, `env: ${{ fromJSON('{"CI":"true"}') }}`)
	assert.Contains(t, lock, "timeout-minutes: ${{ inputs.timeout }}")
}

func TestCompileParallelChildRunExpressionPreservesEnvMapping(t *testing.T) {
	source := customStepTestWorkflow(`steps:
  - parallel:
      - run: echo ${{ inputs.value }}
        env:
          EXISTING: preserved
`)
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
	path := t.TempDir() + "/test.md"
	data, err := compiler.ParseWorkflowString(source, path)
	require.NoError(t, err)
	lock, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	assert.Contains(t, lock, "EXISTING: preserved")
	assert.Contains(t, lock, "${{ inputs.value }}")
	assert.NotContains(t, lock, "echo ${{ inputs.value }}")
}

func TestRejectStrictAgentParallelCheckoutWithPersistedCredentials(t *testing.T) {
	source := customStepTestWorkflow(`steps:
  - parallel:
      - uses: actions/checkout@v4
        with:
          persist-credentials: true
`)
	source = strings.Replace(source, "permissions:\n", "strict: true\npermissions:\n", 1)
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
	path := t.TempDir() + "/test.md"
	_, err := compiler.ParseWorkflowString(source, path)
	require.ErrorContains(t, err, "strict mode: actions/checkout step(s) without 'persist-credentials: false'")
}

func TestRejectStrictAgentParallelCheckoutWithoutCredentialSetting(t *testing.T) {
	source := customStepTestWorkflow(`steps:
  - parallel:
      - uses: actions/checkout@v4
`)
	source = strings.Replace(source, "permissions:\n", "strict: true\npermissions:\n", 1)
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
	path := t.TempDir() + "/test.md"
	_, err := compiler.ParseWorkflowString(source, path)
	require.ErrorContains(t, err, "strict mode: actions/checkout step(s) without 'persist-credentials: false'")
}

func TestCompileOpaqueStepEnvironmentBindings(t *testing.T) {
	for _, test := range []struct {
		name, config, steps, want string
	}{
		{
			name:   "Windows POSIX requires explicit bindings",
			config: "runs-on: windows-latest\n",
			steps:  "steps:\n  - run: echo \"$CI\"\n    env: ${{ fromJSON('{\"CI\":\"true\"}') }}\n",
			want:   "env must be a mapping for Windows WSL environment forwarding",
		},
		{
			name:   "Windows nested POSIX requires explicit bindings",
			config: "runs-on: windows-latest\n",
			steps:  "steps:\n  - parallel:\n      - run: echo \"$CI\"\n        env: ${{ fromJSON('{\"CI\":\"true\"}') }}\n",
			want:   ".parallel[0].env must be a mapping for Windows WSL environment forwarding",
		},
		{
			name:   "Windows native shell preserves opaque environment",
			config: "runs-on: windows-latest\n",
			steps:  "steps:\n  - run: Write-Output $env:CI\n    shell: pwsh\n    env: ${{ fromJSON('{\"CI\":\"true\"}') }}\n",
		},
		{
			name:   "Windows action preserves opaque environment",
			config: "runs-on: windows-latest\n",
			steps:  "steps:\n  - uses: actions/checkout@v7\n    with:\n      persist-credentials: false\n    env: ${{ fromJSON('{\"CI\":\"true\"}') }}\n",
		},
		{
			name:   "integrity guards require explicit bindings without literal token",
			config: "tools:\n  github:\n    mode: local\n    min-integrity: approved\n",
			steps:  "steps:\n  - run: echo ready\n    env: ${{ fromJSON(inputs.environment) }}\n",
			want:   "whole-expression step env is not supported with integrity guards",
		},
		{
			name:  "inline opaque environment rejected without lint",
			steps: "steps:\n  - run: echo ${{ env.VALUE }}\n    env: ${{ fromJSON(inputs.environment) }}\n",
			want:  "run expressions cannot read env.*",
		},
		{
			name:   "strict nested secret binding retains safe authentication use",
			config: "strict: true\n",
			steps:  "steps:\n  - parallel:\n      - run: test -n \"$TOKEN\"\n        env:\n          TOKEN: ${{ secrets.TEST_TOKEN }}\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(false))
			path := t.TempDir() + "/test.md"
			data, err := compiler.ParseWorkflowString(customStepTestWorkflow(test.config+test.steps), path)
			var lock string
			if err == nil {
				lock, err = compiler.CompileToYAML(data, path)
			}
			if test.want != "" {
				require.ErrorContains(t, err, test.want)
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, lock)
			if strings.Contains(test.steps, "env: ${{") {
				require.Contains(t, lock, `env: ${{ fromJSON('{"CI":"true"}') }}`)
			} else {
				require.Contains(t, lock, "TOKEN: ${{ secrets.TEST_TOKEN }}")
			}
		})
	}
}

func TestCheckoutCredentialsInOtherStepSections(t *testing.T) {
	for _, section := range []string{"pre-steps", "pre-agent-steps", "post-steps"} {
		t.Run(section, func(t *testing.T) {
			source := customStepTestWorkflow("")
			sectionYAML := section + `:
  - uses: actions/checkout@v4
    with:
      persist-credentials: true
`
			source = strings.Replace(source, "---\nTest workflow.", sectionYAML+"---\nTest workflow.", 1)
			source = strings.Replace(source, "permissions:\n", "strict: true\npermissions:\n", 1)
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
			path := t.TempDir() + "/test.md"
			data, err := compiler.ParseWorkflowString(source, path)
			require.NoError(t, err)
			lock, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			require.Contains(t, lock, "persist-credentials: true")
		})
	}
}

func TestRejectNestedParallelTemplateInjectionWithLint(t *testing.T) {
	source := customStepTestWorkflow(`steps:
  - parallel:
      - uses: actions/github-script@v7
        with:
          script: console.log('${{ github.event.issue.body }}')
`)
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(false), WithLint(true))
	path := t.TempDir() + "/test.md"
	data, err := compiler.ParseWorkflowString(source, path)
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(data, path)
	require.ErrorContains(t, err, "Attacker-controlled Actions value is interpolated")
}

func TestRejectNestedParallelSecretLeakInStrictMode(t *testing.T) {
	source := customStepTestWorkflow(`steps:
  - parallel:
      - run: echo ${{ secrets.TEST_TOKEN }}
`)
	source = strings.Replace(source, "permissions:\n", "strict: true\npermissions:\n", 1)
	_, err := NewCompiler().ParseWorkflowString(source, t.TempDir()+"/test.md")
	require.ErrorContains(t, err, "strict mode: secrets expressions detected in 'steps' section")
}

func customStepTestWorkflow(steps string) string {
	return "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\n" + steps + "---\nTest workflow.\n"
}

func TestActionsParserSchemaIntegration(t *testing.T) {
	for _, test := range []struct {
		name, expression, want string
	}{
		{"valid", "github.ref == 'refs/heads/main'", ""},
		{"invalid comparison", "github.ref = 'main'", "unexpected symbol"},
		{"invalid function", "nonexistent(github.ref)", "unrecognized function"},
		{"invalid function arguments", "contains(github.ref)", "too few parameters"},
		{"unavailable context", "secrets.TOKEN", "unrecognized named-value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := "on: push\njobs:\n  test:\n    if: " + test.expression +
				"\n    runs-on: ubuntu-latest\n    steps: [{run: echo hello}]\n"
			err := NewCompiler().standaloneSteps().validateGitHubActionsSchema(source)
			if test.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.want)
			}
		})
	}
}

func TestActionsParserCompilationIntegration(t *testing.T) {
	for _, skip := range []bool{false, true} {
		t.Run(map[bool]string{false: "validation enabled", true: "validation skipped"}[skip], func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(skip))
			source := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\njobs:\n  custom:\n    runs-on: ubuntu-latest\n    if: github.ref = 'main'\n    steps: [{run: echo hello}]\n---\nTest workflow.\n"
			path := t.TempDir() + "/test.md"
			data, err := compiler.ParseWorkflowString(source, path)
			require.NoError(t, err)
			_, err = compiler.CompileToYAML(data, path)
			if skip {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "unexpected symbol")
				require.ErrorContains(t, err, "test.lock.yml (Line:")
			}
		})
	}
}

func TestActionsParserConcurrencyIntegration(t *testing.T) {
	for _, expression := range []string{
		"${{ format('}}-{0}', github.ref) }}",
		"${{ contains('(', '(') }}",
		"${{ 'a''}}b' }}",
	} {
		require.NoError(t, validateConcurrencyGroupExpression(expression))
	}
	for _, expression := range []string{
		"${{ github.ref = 'main' }}",
		"${{ contains(github.ref) }}",
		"${{ github.ref + 'main' }}",
	} {
		require.ErrorContains(t, validateConcurrencyGroupExpression(expression), "invalid expression syntax")
	}
}
