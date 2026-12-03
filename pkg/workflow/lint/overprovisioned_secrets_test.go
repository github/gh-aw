//go:build !integration

package lint

import (
	"context"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runOverprovisionedSecrets(t *testing.T, input Input) []Diagnostic {
	t.Helper()
	runner, err := Default().Select("overprovisioned-secrets")
	require.NoError(t, err)
	diagnostics, err := runner.Run(context.Background(), input)
	require.NoError(t, err)
	return diagnostics
}

func TestOverprovisionedSecretsActions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		source string
		want   map[string]Severity
	}{
		{
			name:   "remote reusable workflow inherits secrets",
			source: "jobs:\n  call:\n    uses: octo/shared/.github/workflows/deploy.yml@0123456789abcdef0123456789abcdef01234567\n    secrets: inherit\n",
			want:   map[string]Severity{"jobs.call.secrets": Error},
		},
		{
			name:   "local reusable workflow inherits secrets",
			source: "jobs:\n  call:\n    uses: ./.github/workflows/deploy.yml\n    secrets: inherit\n",
			want:   map[string]Severity{"jobs.call.secrets": Warning},
		},
		{
			name:   "explicit named secrets are safe",
			source: "jobs:\n  call:\n    uses: octo/shared/.github/workflows/deploy.yml@0123456789abcdef0123456789abcdef01234567\n    secrets:\n      token: ${{ secrets.DEPLOY_TOKEN }}\n",
		},
		{
			name:   "toJSON of secrets passed to reusable workflow",
			source: "jobs:\n  call:\n    uses: ./.github/workflows/deploy.yml\n    secrets:\n      all: ${{ toJSON(secrets) }}\n",
			want:   map[string]Severity{"jobs.call.secrets.all": Error},
		},
		{
			name:   "dynamic index in action input and whole context in run are blocked",
			source: contractJob + "    steps:\n      - with: {value: '${{ " + "secrets" + "[inputs.name] }}'}\n        uses: actions/github-script@v8\n      - run: |\n          echo start\n          echo '${{ toJson(" + "secrets" + ") }}' | jq length\n",
			want:   map[string]Severity{"jobs.check.steps[0].with.value": Error, "jobs.check.steps[1].run": Error},
		},
		{
			name:   "literal index and dereference are safe",
			source: contractJob + "    env:\n      A: ${{ secrets['DEPLOY_TOKEN'] }}\n      B: ${{ secrets.DEPLOY_TOKEN || github.token }}\n      C: ${{ format('{0}', secrets.OTHER) }}\n" + contractSafeSteps,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			workflow, err := actions.Parse([]byte(tt.source))
			require.NoError(t, err)
			document, err := aw.Parse("---\non: issues\n---\nPrompt.\n")
			require.NoError(t, err)
			diagnostics := runOverprovisionedSecrets(t, Input{Workflow: workflow, Document: document})
			got := make(map[string]Severity, len(diagnostics))
			for _, diagnostic := range diagnostics {
				got[diagnostic.Path] = diagnostic.Severity
				assert.NotContains(t, diagnostic.Message, "DEPLOY_TOKEN")
				if diagnostic.Path == "jobs.check.steps[1].run" {
					assert.Equal(t, 2, diagnostic.Line)
				}
			}
			if tt.want == nil {
				tt.want = map[string]Severity{}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestOverprovisionedSecretsIgnoresCompilerGeneratedInherit(t *testing.T) {
	t.Parallel()
	source := "jobs:\n  authored:\n    uses: octo/shared/.github/workflows/a.yml@0123456789abcdef0123456789abcdef01234567\n    secrets: inherit\n" +
		"  safe_outputs:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo ok\n" +
		"  call-worker:\n    needs: safe_outputs\n    if: \"${{ (needs.safe_outputs.outputs.call_workflow_name == 'worker') }}\"\n" +
		"    uses: ./.github/workflows/worker.lock.yml\n    secrets: inherit\n" +
		"  call-local:\n    uses: ./.github/workflows/local.yml\n    secrets: inherit\n"
	workflow, err := actions.Parse([]byte(source))
	require.NoError(t, err)
	document, err := aw.Parse("---\non: issues\n---\nPrompt.\n")
	require.NoError(t, err)

	for name, input := range map[string]Input{
		"resolved provenance":  {Workflow: workflow, Document: document, AuthoredJobs: map[string]any{"authored": map[string]any{}}},
		"companion Markdown":   {Workflow: workflow, Document: document},
		"no provenance at all": {Workflow: workflow},
	} {
		got := make(map[string]Severity)
		for _, diagnostic := range runOverprovisionedSecrets(t, input) {
			got[diagnostic.Path] = diagnostic.Severity
		}
		remote := Error
		if input.Document == nil {
			remote = Warning
		}
		assert.Equal(t, map[string]Severity{"jobs.authored.secrets": remote, "jobs.call-local.secrets": Warning}, got,
			"%s: only the call-workflow fallback shape is compiler-generated; imported jobs absent from Markdown are still reported", name)
	}
}

func TestOverprovisionedSecretsNonStrictDowngrade(t *testing.T) {
	t.Parallel()
	workflow, err := actions.Parse([]byte("jobs:\n  call:\n    uses: octo/shared/.github/workflows/a.yml@0123456789abcdef0123456789abcdef01234567\n    secrets: inherit\n"))
	require.NoError(t, err)
	diagnostics := runOverprovisionedSecrets(t, Input{Workflow: workflow})
	require.Len(t, diagnostics, 1)
	assert.Equal(t, Warning, diagnostics[0].Severity, "Actions-only input has no strict policy")
	for strict, want := range map[string]Severity{"false": Warning, "true": Error} {
		document, err := aw.Parse("---\non: issues\nstrict: " + strict + "\nsteps:\n  - env: {ALL: '${{ toJSON(" + "secrets" + ") }}'}\n    run: ./setup.sh\n---\nPrompt.\n")
		require.NoError(t, err)
		for _, input := range []Input{{Document: document}, {Workflow: workflow, Document: document}} {
			diagnostics := runOverprovisionedSecrets(t, input)
			require.Len(t, diagnostics, 1)
			assert.Equal(t, want, diagnostics[0].Severity, "strict: %s", strict)
		}
	}

	dynamic := "    env:\n      TOKEN: ${{ secrets[vars.SECRET_NAME] }}\n"
	workflow, err = actions.Parse([]byte(contractJob + dynamic + contractSafeSteps))
	require.NoError(t, err)
	document, err := aw.Parse("---\non: issues\nstrict: false\njobs:\n  check:\n    runs-on: ubuntu-latest\n" + dynamic + contractSafeSteps + "---\nPrompt.\n")
	require.NoError(t, err)
	for _, input := range []Input{{Workflow: workflow}, {Document: document}, {Workflow: workflow, Document: document}} {
		diagnostics := runOverprovisionedSecrets(t, input)
		require.Len(t, diagnostics, 1)
		assert.Equal(t, Error, diagnostics[0].Severity)
		assert.Contains(t, diagnostics[0].Message, "Dynamic secret names are not allowed")
		assert.NotContains(t, diagnostics[0].Message, "SECRET_NAME")
	}
}

func TestOverprovisionedSecretsAuthored(t *testing.T) {
	t.Parallel()
	// The uppercase toJSON(SECRETS) expression is intentional: it checks that the
	// linter rejects whole-context serialization regardless of case. The workflow
	// is only parsed, never run, so no secret values are read.
	document, err := aw.Parse("---\non: issues\njobs:\n  remote:\n    uses: octo/shared/.github/workflows/a.yml@main\n    secrets: inherit\n" +
		"  local:\n    uses: ./.github/workflows/b.yml\n    secrets: inherit\n" +
		"  named:\n    uses: octo/shared/.github/workflows/c.yml@main\n    secrets: {token: '${{ secrets.TOKEN }}'}\n" +
		"checkout:\n  github-token: ${{ secrets[vars.CHECKOUT_TOKEN] }}\n" +
		"engine:\n  id: copilot\n  env: {ALL: '${{ toJSON(SECRETS) }}'}\n" +
		"sandbox:\n  agent:\n    env: {PICK: '${{ " + "Secrets" + "[inputs.name] }}', OK: '${{ secrets.TOKEN }}', ALL: '${{ toJSON(secrets) }}'}\n" +
		"steps:\n  - env: {ALL: '${{ toJSON(secrets) }}'}\n    run: ./setup.sh\n---\n" +
		"Document a secret selector without interpolating it: `secrets[vars.NAME]`.\n")
	require.NoError(t, err)
	diagnostics := runOverprovisionedSecrets(t, Input{Document: document})
	got := make(map[string]Severity, len(diagnostics))
	for _, diagnostic := range diagnostics {
		got[diagnostic.Path] = diagnostic.Severity
	}
	assert.Equal(t, map[string]Severity{
		"jobs.remote.secrets":    Error,
		"jobs.local.secrets":     Warning,
		"checkout.github-token":  Error,
		"steps[0].env.ALL":       Error,
		"engine.env.ALL":         Error,
		"sandbox.agent.env.ALL":  Error,
		"sandbox.agent.env.PICK": Error,
	}, got)
}

func TestOverprovisionedSecretsRuntimeCredentials(t *testing.T) {
	t.Parallel()
	for _, strict := range []string{"false", "true"} {
		t.Run("strict="+strict, func(t *testing.T) {
			t.Parallel()
			document, err := aw.Parse("---\non: {workflow_dispatch: {}, github-token: '${{ secrets[vars.ON_TOKEN] }}'}\n" +
				"strict: " + strict + "\n" +
				"tools:\n  github:\n    github-token: ${{ secrets[vars.GITHUB_TOKEN] }}\n" +
				"safe-outputs:\n" +
				"  github-token: ${{ secrets[vars.SAFE_OUTPUTS_TOKEN] }}\n" +
				"  add-comment:\n    github-token: ${{ secrets[vars.OUTPUT_TOKEN] }}\n" +
				"  env: {TOKEN: '${{ secrets[vars.SAFE_OUTPUTS_ENV] }}'}\n" +
				"  jobs:\n    notify:\n      env: {TOKEN: '${{ secrets[vars.SAFE_JOB_ENV] }}'}\n" +
				"  steps:\n    - env: {TOKEN: '${{ secrets[vars.SAFE_STEP_ENV] }}'}\n" +
				"mcp-servers:\n  fixture:\n" +
				"    env: {TOKEN: '${{ secrets[vars.MCP_ENV] }}'}\n" +
				"    headers: {Authorization: '${{ secrets[vars.MCP_HEADER] }}'}\n" +
				"graders:\n  ignored:\n    script: \"${{ secrets[vars.GRADER] }}\"\n" +
				"---\nPrompt: ${{ secrets[vars.PROMPT] }}\n")
			require.NoError(t, err)

			diagnostics := runOverprovisionedSecrets(t, Input{Document: document})
			got := make(map[string]Severity, len(diagnostics))
			for _, diagnostic := range diagnostics {
				got[diagnostic.Path] = diagnostic.Severity
			}
			assert.Len(t, diagnostics, 9)
			assert.Equal(t, map[string]Severity{
				"on.github-token":                           Error,
				"tools.github.github-token":                 Error,
				"safe-outputs.github-token":                 Error,
				"safe-outputs.add-comment.github-token":     Error,
				"safe-outputs.env.TOKEN":                    Error,
				"safe-outputs.jobs.notify.env.TOKEN":        Error,
				"safe-outputs.steps[0].env.TOKEN":           Error,
				"mcp-servers.fixture.env.TOKEN":             Error,
				"mcp-servers.fixture.headers.Authorization": Error,
			}, got)
		})
	}
}

func TestOverprovisionedSecretsSelectors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		expression string
		dynamic    bool
		whole      bool
	}{
		{
			name:       "repository mapping cannot statically name its secret",
			expression: "vars.GH_AW_GITHUB_AUTH_MODE == 'pat' && secrets[fromJSON(vars.GH_AW_GITHUB_READ_PAT_REPOSITORIES || '{}')[github.repository]] || ''",
			dynamic:    true,
		},
		{
			name:       "computed key inside a function argument",
			expression: "toJSON((Secrets)[format('TOKEN_{0}', inputs.name)])",
			dynamic:    true,
		},
		{
			name:       "named alternatives and unrelated indexes",
			expression: "(inputs.flags[vars.MODE] && SECRETS[('PRIMARY_TOKEN')]) || secrets.FALLBACK_TOKEN",
		},
		{
			name:       "computed value access after explicit secret selection",
			expression: "secrets.NAMED_TOKEN[inputs.character]",
		},
		{
			name:       "quoted reference-like text and a property named secrets",
			expression: "'secrets[inputs.name]' || fromJSON(vars.MAP).secrets[inputs.name]",
		},
		{
			name:       "literal wildcard name selects one secret",
			expression: "secrets['*']",
		},
		{
			name:       "whole context inside selector",
			expression: "secrets[fromJSON(toJSON(secrets))[github.repository]]",
			dynamic:    true,
			whole:      true,
		},
		{
			name:       "computed selector through a JSON round trip",
			expression: "fromJSON(toJSON(secrets))[inputs.name]",
			dynamic:    true,
			whole:      true,
		},
		{
			name:       "whole context used as selector",
			expression: "secrets[secrets]",
			dynamic:    true,
			whole:      true,
		},
		{
			name:       "wildcard projection",
			expression: "toJSON(secrets.*)",
			whole:      true,
		},
		{
			name:       "whole context alongside selection",
			expression: "secrets[inputs.name] }} ${{ toJSON(secrets) }} ${{ secrets[vars.NAME]",
			dynamic:    true,
			whole:      true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			field := "    env:\n      TOKEN: ${{ " + tt.expression + " }}\n"
			workflow, err := actions.Parse([]byte(contractJob + field + contractSafeSteps))
			require.NoError(t, err)
			document, err := aw.Parse("---\non: issues\njobs:\n  check:\n    runs-on: ubuntu-latest\n" + field + contractSafeSteps + "---\nPrompt.\n")
			require.NoError(t, err)
			var want []string
			if tt.dynamic {
				want = append(want, "Dynamic secret names are not allowed")
			}
			if tt.whole {
				want = append(want, "Expression exposes the entire secrets context")
			}
			for _, input := range []Input{{Workflow: workflow, Document: document}, {Document: document}} {
				diagnostics := runOverprovisionedSecrets(t, input)
				var got []string
				for _, diagnostic := range diagnostics {
					message, _, _ := strings.Cut(diagnostic.Message, ";")
					got = append(got, message)
					assert.Equal(t, Error, diagnostic.Severity)
					assert.Equal(t, "jobs.check.env.TOKEN", diagnostic.Path)
				}
				assert.ElementsMatch(t, want, got)
			}
		})
	}
}

func TestOverprovisionedSecretsRoundTripSelectorAlwaysErrors(t *testing.T) {
	t.Parallel()
	field := "    env:\n      TOKEN: ${{ fromJSON(toJSON(secrets))[inputs.name] }}\n"
	workflow, err := actions.Parse([]byte(contractJob + field + contractSafeSteps))
	require.NoError(t, err)
	document, err := aw.Parse("---\non: issues\nstrict: false\njobs:\n  check:\n    runs-on: ubuntu-latest\n" +
		field + contractSafeSteps + "---\nPrompt.\n")
	require.NoError(t, err)
	for _, input := range []Input{{Workflow: workflow}, {Document: document}} {
		diagnostics := runOverprovisionedSecrets(t, input)
		foundDynamic := false
		for _, diagnostic := range diagnostics {
			if diagnostic.Message == dynamicSecretMessage {
				foundDynamic = true
				assert.Equal(t, Error, diagnostic.Severity)
				assert.Equal(t, "jobs.check.env.TOKEN", diagnostic.Path)
			}
		}
		assert.True(t, foundDynamic, "computed secret selector must remain an error")
	}
}

func TestOverprovisionedSecretsCancellation(t *testing.T) {
	t.Parallel()
	workflow, err := actions.Parse([]byte(contractJob + contractSafeSteps))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = checkOverprovisionedSecrets(ctx, Input{Workflow: workflow})
	require.ErrorIs(t, err, context.Canceled)
}
