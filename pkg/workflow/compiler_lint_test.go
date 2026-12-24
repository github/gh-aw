package workflow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/triggers"
	"github.com/stretchr/testify/require"
)

func TestCompilerLintResolvedMCPShellScripts(t *testing.T) {
	document, err := aw.Parse("---\nmcp-scripts:\n  local:\n    run: QUERY_COMMAND=pr\n---\nPrompt.\n")
	require.NoError(t, err)
	data := &WorkflowData{
		Document: WorkflowDocument{Source: model.NewSourceDocument(document)},
		MCPScripts: MCPScriptsConfig{Tools: map[string]*MCPScriptToolConfig{
			"imported": {Run: "QUERY_COMMAND=pr"},
			"local":    {Run: `QUERY_COMMAND="pr"`},
		}},
	}
	input := NewCompiler().compilerLintInput(data, nil, "test.md")
	runner, err := workflowlint.Default().Select("unquoted-command-assignment")
	require.NoError(t, err)
	diagnostics, err := runner.Run(t.Context(), input)
	require.NoError(t, err)
	require.Len(t, diagnostics, 1)
	require.Equal(t, "mcp-scripts.imported.run", diagnostics[0].Path)
}

func TestCompilerLintResolvedAgentSandbox(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "workflow.md")
	shared := filepath.Join(dir, "shared.md")
	require.NoError(t, os.WriteFile(shared, []byte("---\n---\n"), 0o600))
	for _, tt := range []struct {
		name    string
		sandbox string
		want    bool
	}{
		{name: "default with imports", want: true},
		{name: "explicitly disabled", sandbox: "features: {dangerously-disable-sandbox-agent: true}\nsandbox: {agent: false}\n"},
		{name: "explicitly enabled", sandbox: "sandbox: awf\n", want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			content := "---\non: workflow_dispatch\nstrict: false\nimports: [shared.md]\ncheckout: false\ntools: {github: false}\n" + tt.sandbox + "---\nInstall into /usr/local/bin. Run docker build.\n"
			require.NoError(t, os.WriteFile(source, []byte(content), 0o600))
			compiler := NewCompiler(WithLint(true), WithNoEmit(true))
			compiler.gitRoot = dir
			compiler.skipValidation = true
			output := testutil.CaptureStderr(t, func() {
				require.NoError(t, compiler.CompileWorkflow(source))
			})
			for _, fragment := range []string{"mounts read-only", "hides the Docker socket"} {
				if tt.want {
					require.Contains(t, output, fragment)
				} else {
					require.NotContains(t, output, fragment)
				}
			}
		})
	}
}

func TestCompilerLintImportedMCPShellScripts(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "workflow.md")
	shared := filepath.Join(dir, "shared.md")
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nimports: [shared.md]\ncheckout: false\ntools: {github: false}\n---\nPrompt.\n"), 0o600))
	for _, assignment := range []string{"QUERY_COMMAND=pr", `QUERY_COMMAND="pr"`} {
		require.NoError(t, os.WriteFile(shared, []byte("---\nmcp-scripts:\n  query:\n    description: Query\n    run: '"+assignment+"'\n---\n"), 0o600))
		compiler := NewCompiler(WithLint(true), WithNoEmit(true))
		compiler.gitRoot = dir
		compiler.skipValidation = true
		output := testutil.CaptureStderr(t, func() {
			require.NoError(t, compiler.CompileWorkflow(source))
		})
		if assignment == "QUERY_COMMAND=pr" {
			require.Contains(t, output, "[unquoted-command-assignment]")
			require.Contains(t, output, "at mcp-scripts.query.run (script line 1)")
		} else {
			require.NotContains(t, output, "[unquoted-command-assignment]")
		}
	}
}

func TestCompilerLintEnabledAndOptOut(t *testing.T) {
	t.Parallel()
	content := `name: Haiku
on: workflow_dispatch
permissions:
  contents: read
jobs:
  print-message:
    runs-on: ubuntu-latest
    timeout-minutes: 1
    steps:
      - run: echo "${{ inputs.message }}"
`
	data := &WorkflowData{}
	compiler := newJobBuilderCompiler(WithLint(true))
	err := compiler.lintCompiledWorkflow(data, content, "haiku.md")
	require.ErrorContains(t, err, "[template-injection]")
	require.ErrorContains(t, err, "CTR-006")
	require.NoError(t, newJobBuilderCompiler(WithLint(false)).lintCompiledWorkflow(data, content, "haiku.md"))

	safe := `name: Haiku
on: workflow_dispatch
permissions:
  contents: read
jobs:
  print-message:
    runs-on: ubuntu-latest
    timeout-minutes: 1
    steps:
      - env:
          MESSAGE: ${{ inputs.message }}
        run: printf '%s\n' "$MESSAGE"
`
	require.NoError(t, compiler.lintCompiledWorkflow(data, safe, "haiku.md"))
}

func TestCompilerLintRejectsDynamicRepositorySecretSelection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "dynamic-secret.md")
	source := `---
on: workflow_dispatch
strict: true
engine: copilot
permissions:
  contents: read
checkout:
  repository: ${{ inputs.target_repo }}
  github-token: ${{ vars.AUTH_MODE == 'pat' && secrets[fromJSON(vars.READ_PAT_REPOSITORIES || '{}')[inputs.target_repo]] || secrets.GITHUB_TOKEN }}
  path: target
tools:
  github: false
steps:
  - env:
      CONTROL_TOKEN: ${{ vars.AUTH_MODE == 'pat' && secrets[fromJSON(vars.READ_PAT_REPOSITORIES || '{}')[github.repository]] || '' }}
      TARGET_TOKEN: ${{ vars.AUTH_MODE == 'pat' && secrets[fromJSON(vars.READ_PAT_REPOSITORIES || '{}')[inputs.target_repo || github.repository]] || '' }}
    run: echo "Preparing workflow"
---
Review the repository.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	compiler := NewCompiler(WithLint(true))
	compiler.gitRoot = dir
	compiler.readOnly = true
	compiler.skipValidation = true
	err := compiler.CompileWorkflow(path)
	require.ErrorContains(t, err, "[overprovisioned-secrets] Dynamic secret names are not allowed")
	_, err = os.Stat(filepath.Join(dir, "dynamic-secret.lock.yml"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestCompilerLintIgnoresDynamicSecretReferencesInFrontmatterComments(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "comment-secret.md")
	source := `---
on: workflow_dispatch
strict: true
# Avoid ${{ secrets[vars.NAME] }}
checkout: false
tools: {github: false}
---
Review the repository.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	compiler := NewCompiler(WithLint(true), WithNoEmit(true))
	compiler.gitRoot = dir
	compiler.readOnly = true
	compiler.skipValidation = true
	require.NoError(t, compiler.CompileWorkflow(path))
}

func TestCompilerLintDangerousTriggers(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, trigger, policy string
		resolved              map[string]any
		roles                 []string
		warnings              int
	}{
		{name: "comment unknown policy", trigger: "issue_comment", roles: []string{"all"}},
		{name: "comment none with trusted defaults", trigger: "issue_comment", resolved: map[string]any{"github": map[string]any{"min-integrity": "none"}}},
		{name: "comment none with trusted resolved roles", trigger: "issue_comment", resolved: map[string]any{"github": map[string]any{"min-integrity": "none"}}, roles: []string{"write"}},
		{name: "comment none with broadened roles", trigger: "issue_comment", resolved: map[string]any{"github": map[string]any{"min-integrity": "none"}}, roles: []string{"all"}, warnings: 1},
		{name: "comment approved import", trigger: "issue_comment", resolved: map[string]any{"github": map[string]any{"min-integrity": "approved"}}, roles: []string{"all"}},
		{name: "review comment unknown policy", trigger: "pull_request_review_comment", roles: []string{"all"}},
		{name: "review comment weak policy", trigger: "pull_request_review_comment", resolved: map[string]any{"github": map[string]any{"min-integrity": "unapproved"}}, roles: []string{"write", "triage"}, warnings: 1},
		{name: "review comment approved import", trigger: "pull_request_review_comment", resolved: map[string]any{"github": map[string]any{"min-integrity": "approved"}}, roles: []string{"read"}},
		{name: "comment disabled GitHub", trigger: "issue_comment"},
		{name: "safe event", trigger: "workflow_dispatch"},
		{name: "nonstrict target advisory", trigger: "pull_request_target", policy: "strict: false\n", warnings: 1},
		{name: "strict target without validation", trigger: "pull_request_target", warnings: 1},
		{name: "nonstrict target acknowledged", trigger: "pull_request_target", policy: "strict: false\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			authored := "on: " + tt.trigger + "\n"
			if tt.name == "nonstrict target acknowledged" {
				authored = "on: {pull_request_target: {acknowledge-risk: true}}\n"
			}
			document, err := aw.Parse("---\n" + tt.policy + authored + "checkout: false\n---\nReview.\n")
			require.NoError(t, err)
			data := &WorkflowData{
				Document: WorkflowDocument{Source: model.NewSourceDocument(document)},
				Tools:    NewTools(tt.resolved),
				Triggers: TriggerSummary{TriggerAccess: triggeraccess.Config{Roles: tt.roles}},
			}
			if tt.name == "comment disabled GitHub" {
				data.Tools.ExplicitlyDisabledTools = map[string]struct{}{"github": {}}
			}
			content := "on: " + tt.trigger + "\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo safe\n"
			compiler := NewCompiler(WithLint(true))
			require.NoError(t, compiler.standaloneSteps().lintCompiledWorkflow(data, content, "test.md"))
			require.Equal(t, tt.warnings, compiler.BatchReport().WarningCount)
			compiler = NewCompiler(WithLint(false))
			require.NoError(t, compiler.standaloneSteps().lintCompiledWorkflow(data, content, "test.md"))
			require.Zero(t, compiler.BatchReport().WarningCount)
		})
	}
}

func TestCompilerLintPullRequestTargetValidationDeduplication(t *testing.T) {
	t.Parallel()
	content := "on: pull_request_target\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo safe\n"
	for _, tt := range []struct {
		name, validatedOn string
		validate          bool
	}{
		{name: "validation bypassed"},
		{name: "equivalent warning emitted", validate: true, validatedOn: "pull_request_target"},
		{name: "validator returned without warning", validate: true, validatedOn: "workflow_dispatch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			document, err := aw.Parse("---\non: pull_request_target\ncheckout: false\n---\nReview.\n")
			require.NoError(t, err)
			data := &WorkflowData{
				Document: WorkflowDocument{Source: model.NewSourceDocument(document)},
				Triggers: triggers.Summarize(map[string]any{"on": tt.validatedOn}),
				Checkout: checkout.Resolved{ExplicitlyDisabled: true},
			}
			compiler := NewCompiler(WithLint(true))
			compiler.skipValidation = true
			build := compiler.standaloneSteps()
			if tt.validate {
				require.NoError(t, build.validatePullRequestTargetTrigger(data, "test.md"))
			}
			require.NoError(t, build.lintCompiledWorkflow(data, content, "test.md"))
			require.Equal(t, 1, compiler.BatchReport().WarningCount, "exactly one validator or lint warning")
		})
	}
}

func TestCompilerLintPullRequestTargetValidationReuse(t *testing.T) {
	t.Parallel()
	content := "on: pull_request_target\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo safe\n"
	document, err := aw.Parse("---\non: {pull_request_target: {}}\ncheckout: false\n---\nReview.\n")
	require.NoError(t, err)
	data := &WorkflowData{
		Document: WorkflowDocument{Source: model.NewSourceDocument(document)},
		Triggers: triggers.Summarize(document.Frontmatter),
		Checkout: checkout.Resolved{ExplicitlyDisabled: true},
	}
	compiler := NewCompiler(WithLint(true))
	build := compiler.standaloneSteps()
	require.NoError(t, build.validatePullRequestTargetTrigger(data, "test.md"))
	require.NoError(t, build.lintCompiledWorkflow(data, content, "test.md"))
	require.Equal(t, 1, compiler.BatchReport().WarningCount)

	// A prior workflow's validation must not suppress a new workflow's lint.
	nextDocument, err := aw.Parse("---\non: pull_request_target\ncheckout: false\n---\nReview.\n")
	require.NoError(t, err)
	require.NoError(t, compiler.standaloneSteps().lintCompiledWorkflow(&WorkflowData{
		Document: WorkflowDocument{Source: model.NewSourceDocument(nextDocument)},
	}, content, "next.md"))
	require.Equal(t, 2, compiler.BatchReport().WarningCount)

	compiler.ResetWarningCount()
	trigger := document.Frontmatter["on"].(map[string]any)["pull_request_target"].(map[string]any)
	trigger["acknowledge-risk"] = true
	data.Document.Source = model.NewSourceDocument(document)
	data.Triggers = triggers.Summarize(document.Frontmatter)
	build = compiler.standaloneSteps()
	require.NoError(t, build.validatePullRequestTargetTrigger(data, "test.md"))
	require.NoError(t, build.lintCompiledWorkflow(data, content, "test.md"))
	require.Zero(t, compiler.BatchReport().WarningCount)

	// Revalidate the same data in non-strict mode: only lint emits the advisory.
	delete(trigger, "acknowledge-risk")
	data.Document.Source = model.NewSourceDocument(document)
	data.Triggers = triggers.Summarize(document.Frontmatter)
	data.WorkflowPolicy.StrictDisabled = true
	build = compiler.standaloneSteps()
	require.NoError(t, build.validatePullRequestTargetTrigger(data, "test.md"))
	require.NoError(t, build.lintCompiledWorkflow(data, content, "test.md"))
	require.Equal(t, 1, compiler.BatchReport().WarningCount)

}

func TestCompilerLintPullRequestTargetCompilation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := filepath.Join(dir, "review.md")
	compiler := NewCompiler(WithLint(true))
	compiler.gitRoot = dir
	for _, skipSchemaValidation := range []bool{false, true} {
		for _, acknowledged := range []bool{false, true} {
			t.Run(fmt.Sprintf("skip-schema=%t/acknowledged=%t", skipSchemaValidation, acknowledged), func(t *testing.T) {
				require.NoError(t, os.WriteFile(source, []byte(fmt.Sprintf(`---
on:
  pull_request_target:
    acknowledge-risk: %t
checkout: false
tools:
  github: false
---
Review.
`, acknowledged)), 0o600))
				compiler.skipValidation = skipSchemaValidation
				compiler.ResetWarningCount()
				require.NoError(t, compiler.CompileWorkflow(source))
				warnings := 1
				if acknowledged {
					warnings = 0
				}
				require.Equal(t, warnings, compiler.BatchReport().WarningCount)
			})
		}
	}
}

func TestCompilerLintPullRequestTargetCompilationWithoutSourceDocument(t *testing.T) {
	t.Parallel()
	source := filepath.Join(t.TempDir(), "review.md")
	require.NoError(t, os.WriteFile(source, []byte("---\non: pull_request_target\ncheckout: false\ntools: {github: false}\n---\nReview.\n"), 0o600))
	compiler := NewCompiler(WithLint(true), WithNoEmit(true))
	compiler.skipValidation = true
	compiler.approve = true
	data, err := compiler.ParseWorkflowFile(source)
	require.NoError(t, err)
	data.Document.Source = nil
	require.NoError(t, compiler.CompileWorkflowData(data, source))
	require.Equal(t, 1, compiler.BatchReport().WarningCount, "source-less compilation must not duplicate the emitted CTR-008 warning")
}

func TestCompilerLintDangerousTriggersDryRun(t *testing.T) {
	t.Parallel()
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry-run=%t", dryRun), func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "review.md")
			counts := make(map[string]int)
			for _, threshold := range []string{"none", "approved"} {
				require.NoError(t, os.WriteFile(source, []byte(`---
on:
  issue_comment:
    types: [created]
  roles: all
checkout: false
permissions:
  contents: read
  issues: read
  pull-requests: read
tools:
  bash: [echo]
  github:
    min-integrity: `+threshold+`
safe-outputs:
  add-comment: {}
  threat-detection: true
---
Review.
`), 0o600))
				compiler := NewCompiler(WithLint(true))
				compiler.gitRoot = dir
				compiler.skipValidation = true
				compiler.dryRun = dryRun
				data, err := compiler.ParseWorkflowFile(source)
				require.NoError(t, err)
				require.NoError(t, compiler.CompileWorkflowData(data, source))
				counts[threshold] = compiler.BatchReport().WarningCount
				require.Equal(t, []string{"all"}, data.Triggers.TriggerAccess.Roles, "dry-run must preserve the authored policy")
				if dryRun {
					content, err := os.ReadFile(filepath.Join(dir, "review.lock.yml"))
					require.NoError(t, err)
					require.Contains(t, string(content), `GH_AW_REQUIRED_ROLES: "admin,maintainer"`, "generated admission is restricted to trusted actors")
				}
			}
			warnings := 1
			if dryRun {
				warnings = 0
			}
			require.Equal(t, counts["approved"]+warnings, counts["none"], "weak-filtering warnings must reflect effective actor admission")
		})
	}
}

func TestCompilerLintDangerousTriggersImportedFiltering(t *testing.T) {
	t.Parallel()
	for _, trigger := range []string{"issue_comment", "pull_request_review_comment", "slash_command"} {
		for _, roles := range []string{"", ", roles: all"} {
			t.Run(trigger+roles, func(t *testing.T) {
				dir := t.TempDir()
				source := filepath.Join(dir, "review.md")
				shared := filepath.Join(dir, "shared.md")
				on := "on: {" + trigger + ": {types: [created]}" + roles + "}\n"
				warnings := 1
				if trigger == "slash_command" {
					on = "on: {slash_command: review" + roles + "}\n"
					warnings = 2 // Commands expand to both issue_comment and pull_request_review_comment.
				}
				if roles == "" {
					warnings = 0
				}
				require.NoError(t, os.WriteFile(source, []byte("---\n"+on+"imports: [shared.md]\ncheckout: false\ntools: {bash: [echo]}\nsafe-outputs: {add-comment: {}, threat-detection: true}\n---\nReview.\n"), 0o600))
				counts := make(map[string]int)
				for _, threshold := range []string{"none", "approved"} {
					require.NoError(t, os.WriteFile(shared, []byte("---\ntools: {github: {min-integrity: "+threshold+"}}\n---\n"), 0o600))
					compiler := NewCompiler(WithLint(true))
					compiler.gitRoot = dir
					compiler.skipValidation = true
					require.NoError(t, compiler.CompileWorkflow(source))
					counts[threshold] = compiler.BatchReport().WarningCount
				}
				require.Equal(t, counts["approved"]+warnings, counts["none"], "only the weak-filtering trigger warnings differ")
			})
		}
	}
}

func TestCompilerLintDoesNotApplySafeOutputCredentialsRule(t *testing.T) {
	t.Parallel()
	document, err := aw.Parse("---\non: workflow_dispatch\nsafe-outputs:\n  steps:\n    - run: echo A=1 >> \"$GITHUB_ENV\"\n---\nTest.\n")
	require.NoError(t, err)
	content := `on: workflow_dispatch
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - run: echo safe
`
	require.NoError(t, newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(
		&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}, content, "test.md",
	))
}

func TestCompilerLintRejectsInvalidGeneratedAST(t *testing.T) {
	t.Parallel()
	require.ErrorContains(t, newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(&WorkflowData{}, "jobs: [", "test.md"), "cannot parse generated Actions AST")
}

func TestCompilerLintAuthenticatedWebhookPipeline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, payload string
		safeOutput    bool
		wantError     bool
	}{
		{"ordinary job", `"$GH_AW_AGENT_OUTPUT"`, false, true},
		{"safe-output endpoint", `"$GH_AW_AGENT_OUTPUT"`, true, false},
		{"secret payload consumed by integration", `<(printf '%s' "$WEBHOOK")`, true, false},
		{"integration still rejects logging", `"$GH_AW_AGENT_OUTPUT"; echo "$WEBHOOK"; jq -c . "$GH_AW_AGENT_OUTPUT"`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := `on: workflow_dispatch
jobs:
  report_security_finding:
    runs-on: ubuntu-latest
    steps:
      - env:
          WEBHOOK: ${{ secrets.PYDANTIC_AI_TRIAGE_SLACK_WEBHOOK_URL }}
        run: |
          jq -c '.items[] | select(.type == "report_security_finding") | {text: "\(.summary)\n\n\(.details)"}' \
            ` + tc.payload + ` | curl --fail -sS -H 'Content-Type: application/json' --data @- "$WEBHOOK"
`
			data := &WorkflowData{}
			if tc.safeOutput {
				data.SafeOutputs = &SafeOutputsConfig{Jobs: map[string]*SafeJobConfig{"report-security-finding": {}}}
			}
			err := newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(data, content, "webhook.md")
			if tc.wantError {
				require.ErrorContains(t, err, "[secret-leak]")
				require.ErrorContains(t, err, "CTR-017")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestCompilerLintImportedAuthenticatedWebhook(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	shared := filepath.Join(dir, "notification.md")
	source := filepath.Join(dir, "webhook.md")
	require.NoError(t, os.WriteFile(source, []byte(`---
on: workflow_dispatch
imports: [notification.md]
tools:
  github: false
---
Report findings privately.
`), 0o600))
	for _, disclose := range []bool{false, true} {
		payload := `"$GH_AW_AGENT_OUTPUT"`
		if disclose {
			payload = `"$GH_AW_AGENT_OUTPUT"; echo "$WEBHOOK"; jq -c . "$GH_AW_AGENT_OUTPUT"`
		}
		require.NoError(t, os.WriteFile(shared, []byte(`---
safe-outputs:
  jobs:
    report-security-finding:
      description: Privately report a security finding
      runs-on: ubuntu-latest
      max: 1
      permissions: {}
      steps:
        - env:
            WEBHOOK: ${{ secrets.PRIVATE_ENDPOINT }}
          run: |
            jq -c '.items[] | select(.type == "report_security_finding") | {text: "\(.summary)\n\n\(.details)"}' \
              `+payload+` | curl --fail -sS -H 'Content-Type: application/json' --data @- "$WEBHOOK"
---
Report findings privately.
`), 0o600))
		compiler := NewCompiler(WithLint(true))
		compiler.gitRoot = dir
		compiler.readOnly = true
		compiler.skipValidation = true
		err := compiler.CompileWorkflow(source)
		if !disclose {
			require.NoError(t, err)
			lock, err := os.ReadFile(filepath.Join(dir, "webhook.lock.yml"))
			require.NoError(t, err)
			require.NotContains(t, string(lock), "authenticated-endpoint")
		} else {
			require.ErrorContains(t, err, "[secret-leak]")
		}
	}
}

func TestCompilerLintImportedCredentialResolver(t *testing.T) {
	t.Parallel()
	for _, disclose := range []bool{false, true} {
		t.Run(fmt.Sprintf("disclose=%t", disclose), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := filepath.Join(dir, "credential.md")
			shared := filepath.Join(dir, "control.md")
			require.NoError(t, os.WriteFile(source, []byte(`---
on: workflow_dispatch
imports: [control.md]
tools:
  github: false
---
Read the target repository.
`), 0o600))
			consumer := `    - uses: actions/checkout@v6
      with:
        persist-credentials: false
        token: ${{ steps.cao_target_read_credential.outputs.token }}
`
			if disclose {
				consumer += `    - env:
        FORWARDED: ${{ steps.cao_target_read_credential.outputs.token }}
      run: echo "$FORWARDED"
`
			}
			require.NoError(t, os.WriteFile(shared, []byte(`---
steps:
    - id: cao_target_read_credential
      env:
        APP_TOKEN: ${{ secrets.APP_TOKEN }}
        PAT: ${{ secrets.READ_TOKEN }}
        WORKFLOW_TOKEN: ${{ github.token }}
      run: |
        set -euo pipefail
        token="$APP_TOKEN"
        if [ -z "$token" ]; then token="$PAT"; fi
        if [ -z "$token" ]; then token="$WORKFLOW_TOKEN"; fi
        echo "::add-mask::$token"
        echo "token=$token" >> "$GITHUB_OUTPUT"
`+consumer+`---
Shared credential resolver.
`), 0o600))
			compiler := NewCompiler(WithLint(true), WithNoEmit(true))
			compiler.gitRoot = dir
			compiler.readOnly = true
			compiler.skipValidation = true
			err := compiler.CompileWorkflow(source)
			if disclose {
				require.ErrorContains(t, err, "[secret-leak]")
				require.ErrorContains(t, err, "CTR-017")
			} else {
				require.NoError(t, err)
			}
			_, err = os.Stat(filepath.Join(dir, "credential.lock.yml"))
			require.True(t, os.IsNotExist(err), "no-emit compilation must not write a lock file")
		})
	}
}

func TestCompilerLintPreservesThreatSuppressions(t *testing.T) {
	t.Parallel()
	content := "jobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo '${{ inputs.message }}'\n"
	for _, active := range []bool{false, true} {
		expires := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
		if active {
			expires = time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
		}
		data := &WorkflowData{
			ThreatDetectionSuppressions: []ThreatDetectionSuppression{{
				Rule: "CTR-006", Reason: "Test suppression", Expires: expires,
			}},
		}
		err := newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(data, content, "test.md")
		if active {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "[template-injection]")
		}
	}

}

func TestCompilerLintCTR017SuppressionDoesNotHideOverprovisionedSecrets(t *testing.T) {
	t.Parallel()
	expires := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	document, err := aw.Parse("---\nstrict: true\non: workflow_dispatch\n---\nReview.\n")
	require.NoError(t, err)
	data := &WorkflowData{
		Document: WorkflowDocument{Source: model.NewSourceDocument(document)},
		ThreatDetectionSuppressions: []ThreatDetectionSuppression{{
			Rule: "CTR-017", Reason: "Reviewed secret leak", Expires: expires,
		}},
	}
	content := "jobs:\n  call:\n    uses: octo/shared/.github/workflows/deploy.yml@0123456789abcdef0123456789abcdef01234567\n    secrets: inherit\n"

	err = newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(data, content, "test.md")
	require.ErrorContains(t, err, "[overprovisioned-secrets]")
}

func TestCompilerLintWarningsRemainAdvisory(t *testing.T) {
	t.Parallel()
	content := "jobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: example/action@main\n"
	compiler := NewCompiler(WithLint(true))
	require.NoError(t, compiler.standaloneSteps().lintCompiledWorkflow(&WorkflowData{}, content, "test.md"))
	require.Positive(t, compiler.BatchReport().WarningCount)
}

func TestCompilerLintGeneratedPRCheckoutSteps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "pr-checkout.md")
	source := `---
on:
  workflow_dispatch:
  admission: true
engine: copilot
permissions:
  contents: read
checkout:
  fetch: ["*"]
  fetch-depth: 0
tools:
  github: false
safe-outputs:
  create-pull-request:
  push-to-pull-request-branch:
---
Maintain the repository.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	compiler := NewCompiler(WithLint(true))
	compiler.gitRoot = dir
	compiler.readOnly = true
	compiler.skipValidation = true
	require.NoError(t, compiler.CompileWorkflow(path))
	require.Zero(t, compiler.BatchReport().WarningCount)
	lock, err := os.ReadFile(filepath.Join(dir, "pr-checkout.lock.yml"))
	require.NoError(t, err)
	require.Contains(t, string(lock), "persist-credentials: true")
	require.Contains(t, string(lock), "Configure Git credentials")
	require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\ntools:\n  github: false\n---\nNo PR checkout.\n"), 0o600))
	require.NoError(t, compiler.CompileWorkflow(path))
	require.Zero(t, compiler.BatchReport().WarningCount)
}

func TestCompilerLintGeneratedPRCheckoutTransformations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, checkout, safeOutputsRunsOn, wantLockContent string
	}{
		{
			name: "cross-repository checkout",
			checkout: `checkout:
  - repository: octo-org/target-repository
    path: target
`,
			wantLockContent: "repository: octo-org/target-repository",
		},
		{
			name:              "Windows runner",
			safeOutputsRunsOn: "  runs-on: windows-latest\n",
			wantLockContent:   "wsl.exe --distribution Ubuntu --user root --exec bash",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "pr-checkout.md")
			source := `---
on:
  workflow_dispatch:
  admission: true
engine: copilot
permissions:
  contents: read
` + tc.checkout + `tools:
  github: false
safe-outputs:
` + tc.safeOutputsRunsOn + `  create-pull-request:
  push-to-pull-request-branch:
---
Maintain the repository.
`
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewCompiler(WithLint(true))
			compiler.gitRoot = dir
			compiler.readOnly = true
			compiler.skipValidation = true
			require.NoError(t, compiler.CompileWorkflow(path))
			require.Zero(t, compiler.BatchReport().WarningCount)
			lock, err := os.ReadFile(filepath.Join(dir, "pr-checkout.lock.yml"))
			require.NoError(t, err)
			require.Contains(t, string(lock), tc.wantLockContent)
		})
	}
}

func TestCompilerLintUsesEffectiveStrictness(t *testing.T) {
	t.Parallel()
	for _, policy := range []string{"authored", "cli", "repository"} {
		t.Run(policy, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			document, err := aw.Parse("---\nstrict: false\non:\n  workflow_run:\n    workflows: [Build]\n    branches: ['*']\n---\nTest.\n")
			require.NoError(t, err)
			original, err := aw.Emit(document)
			require.NoError(t, err)
			compiler := NewCompiler(WithLint(true))
			compiler.gitRoot = dir
			if policy == "cli" {
				compiler.strictMode = true
			}
			if policy == "repository" {
				configDir := filepath.Join(dir, ".github", "workflows")
				require.NoError(t, os.MkdirAll(configDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(configDir, "aw.json"), []byte(`{"strict":true}`), 0o600))
			}
			resolvedPolicy, err := resolveWorkflowPolicy(document.FrontmatterResult().Frontmatter, nil)
			require.NoError(t, err)
			data := &WorkflowData{
				Document:       WorkflowDocument{Source: model.NewSourceDocument(document)},
				WorkflowPolicy: resolvedPolicy,
			}

			run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, "test.md"))
			err = run.lintCompiledWorkflow(data, "on:\n  workflow_run:\n    workflows: [Build]\n    branches: ['*']\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo safe\n", "test.md")
			if policy == "authored" {
				require.NoError(t, err)
				require.Positive(t, compiler.BatchReport().WarningCount)
			} else {
				require.ErrorContains(t, err, "[workflow-run-scope]")
			}
			after, err := aw.Emit(document)
			require.NoError(t, err)
			require.Equal(t, original, after)
			require.Equal(t, false, document.Frontmatter["strict"])
		})
	}
}

func TestCompilerLintAllowsOnlyWellFormedMutableActionRefs(t *testing.T) {
	t.Parallel()
	for _, allow := range []bool{false, true} {
		t.Run(fmt.Sprintf("allow=%t", allow), func(t *testing.T) {
			t.Parallel()
			document, err := aw.Parse("---\non: workflow_dispatch\n---\nTest.\n")
			require.NoError(t, err)
			data := &WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}}
			compiler := NewCompiler(WithLint(true))
			compiler.allowActionRefs = allow
			err = compiler.standaloneSteps().lintCompiledWorkflow(data, "on: workflow_dispatch\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: example/action@v1\n", "test.md")
			if allow {
				require.NoError(t, err)
				require.Positive(t, compiler.BatchReport().WarningCount)
			} else {
				require.ErrorContains(t, err, "[action-pin]")
			}
			require.ErrorContains(t, compiler.standaloneSteps().lintCompiledWorkflow(data,
				"on: workflow_dispatch\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: example/action\n", "test.md"), "Malformed action")
		})
	}
}

func TestCompilerLintSelfRepositoryReferences(t *testing.T) {
	t.Parallel()
	for _, strict := range []bool{false, true} {
		t.Run(fmt.Sprintf("strict=%t", strict), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "self-repository.md")
			source := fmt.Sprintf(`---
on: workflow_call
strict: %t
permissions:
  contents: read
tools:
  github: false
steps:
  - uses: $/some/agent-action
jobs:
  custom:
    needs: activation
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - uses: $/some/custom-action
  call:
    needs: activation
    uses: $/.github/workflows/called.yml
safe-outputs:
  jobs:
    report:
      description: Report results
      runs-on: ubuntu-latest
      permissions: {}
      steps:
        - uses: $/some/report-action
---
Use self-repository actions and workflows.
`, strict)
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewCompiler(WithLint(true))
			compiler.gitRoot = dir
			compiler.readOnly = true
			require.NoError(t, compiler.CompileWorkflow(path))
			lock, err := os.ReadFile(filepath.Join(dir, "self-repository.lock.yml"))
			require.NoError(t, err)
			require.NotContains(t, string(lock), "#   - $/")
			for _, uses := range []string{
				"$/some/agent-action",
				"$/some/custom-action",
				"$/.github/workflows/called.yml",
				"$/some/report-action",
			} {
				require.Contains(t, string(lock), "uses: "+uses+"\n")
			}
		})
	}
}

func TestCompilerLintGeneratedActionFallback(t *testing.T) {
	t.Parallel()
	for _, mode := range []ActionMode{ActionModeAction, ActionModeRelease} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "triage.md")
			source := `---
on: issues
permissions:
  contents: read
  issues: read
tools:
  github:
    toolsets: [issues]
safe-outputs:
  add-labels:
    allowed: [bug]
---
Triage new issues.
`
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewCompiler(WithVersion("v0.93.5"), WithLint(true))
			compiler.gitRoot = dir
			compiler.actionMode = mode
			compiler.readOnly = true
			compiler.skipValidation = true
			_, resolver := compiler.ensureSharedActionCacheAndResolver()
			repo := GitHubActionsOrgRepo + "/setup"
			if mode == ActionModeRelease {
				repo = GitHubOrgRepo + "/actions/setup"
			}
			resolver.MarkFailedForTesting(repo+"@v0.93.5", errors.New("missing version"))
			baseRepo := GitHubActionsOrgRepo
			if mode == ActionModeRelease {
				baseRepo = GitHubOrgRepo
			}
			resolver.MarkFailedForTesting(baseRepo+"@v0.93.5", errors.New("missing version"))
			require.NoError(t, compiler.CompileWorkflow(path))
			require.Positive(t, compiler.BatchReport().WarningCount, "unresolved generated refs must remain visible")
			lock, err := os.ReadFile(filepath.Join(dir, "triage.lock.yml"))
			require.NoError(t, err)
			require.Contains(t, string(lock), "uses: "+repo+"@v0.93.5")

			artifactSource := strings.Replace(source, "safe-outputs:\n", "safe-outputs:\n  upload-artifact:\n", 1)
			require.NoError(t, os.WriteFile(path, []byte(artifactSource), 0o600))
			require.NoError(t, compiler.CompileWorkflow(path), "rendering copies must preserve generated references")

			lockPath := filepath.Join(dir, "triage.lock.yml")
			require.NoError(t, os.Remove(lockPath))
			compiler.noEmit = true
			for _, dryRun := range []bool{false, true} {
				compiler.dryRun = dryRun
				require.NoError(t, compiler.CompileWorkflow(path), "no-emit and dry-run compilation must preserve generated references")
				require.Positive(t, compiler.BatchReport().WarningCount, "generated fallbacks must still produce warnings")
				_, err := os.Stat(lockPath)
				require.True(t, os.IsNotExist(err), "no-emit compilation must not write a lock file")
			}
			compiler.dryRun = false
			compiler.noEmit = false

			if mode == ActionModeAction {
				runtimeSource := strings.Replace(source, "tools:\n", "tools:\n  agentic-workflows: true\n", 1)
				runtimeSource = strings.Replace(runtimeSource, "permissions:\n", "permissions:\n  actions: read\n", 1)
				resolver.MarkFailedForTesting(GitHubActionsOrgRepo+"/setup-cli@v0.93.5", errors.New("missing version"))
				require.NoError(t, os.WriteFile(path, []byte(runtimeSource), 0o600))
				require.NoError(t, compiler.CompileWorkflow(path), "compiler-owned setup-cli failures must remain advisory")
				lock, err := os.ReadFile(filepath.Join(dir, "triage.lock.yml"))
				require.NoError(t, err)
				require.Contains(t, string(lock), "uses: "+GitHubActionsOrgRepo+"/setup-cli@v0.93.5")
			}

			// The same reference authored by the user must still be pinned.
			authored := "pre-steps:\n  - uses: " + repo + "@v0.93.5\n"
			authoredSource := strings.Replace(source, "on: issues\n", "on: issues\n"+authored, 1)
			require.NoError(t, os.WriteFile(path, []byte(authoredSource), 0o600))
			require.ErrorContains(t, compiler.CompileWorkflow(path), "[action-pin]")

			authoredSource = strings.Replace(source, "  add-labels:\n    allowed: [bug]\n",
				"  actions:\n    setup:\n      uses: "+repo+"@v0.93.5\n      inputs: {}\n", 1)
			require.NoError(t, os.WriteFile(path, []byte(authoredSource), 0o600))
			require.ErrorContains(t, compiler.CompileWorkflow(path), "[action-pin] Remote action or reusable-workflow reference is mutable or abbreviated; pin it to a full 40-character commit SHA")
			compiler.lint = false
			require.NoError(t, compiler.CompileWorkflow(path))
			compiler.lint = true
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			require.NoError(t, compiler.CompileWorkflow(path), "a previous authored collision must not affect generated fallbacks")

			authoredSource = strings.Replace(authoredSource, "safe-outputs:\n", "safe-outputs:\n  upload-artifact:\n", 1)
			require.NoError(t, os.WriteFile(path, []byte(authoredSource), 0o600))
			require.ErrorContains(t, compiler.CompileWorkflow(path), "[action-pin]")

			authored = "jobs:\n  pre_activation:\n    steps:\n      - uses: " + repo + "@v0.93.5\n"
			authoredSource = strings.Replace(source, "on: issues\n", "on: issues\n"+authored, 1)
			require.NoError(t, os.WriteFile(path, []byte(authoredSource), 0o600))
			require.ErrorContains(t, compiler.CompileWorkflow(path), "[action-pin]")

			setupJob := "jobs:\n  custom:\n    runs-on: ubuntu-latest\n    setup-steps:\n      - uses: " + repo + "@v0.93.5\n    steps:\n      - run: echo ready\n"
			setupSource := strings.Replace(source, "on: issues\n", "on: issues\n"+setupJob, 1)
			require.NoError(t, os.WriteFile(path, []byte(setupSource), 0o600))
			require.ErrorContains(t, compiler.CompileWorkflow(path), "[action-pin]")

			for _, hook := range []string{
				"secret-masking:\n  steps:\n    - uses: " + repo + "@v0.93.5\n",
				"safe-outputs:\n  threat-detection:\n    steps:\n      - uses: " + repo + "@v0.93.5\n",
				"safe-outputs:\n  threat-detection:\n    post-steps:\n      - uses: " + repo + "@v0.93.5\n",
			} {
				for _, imported := range []bool{false, true} {
					hookSource := strings.Replace(source, "safe-outputs:\n  add-labels:\n    allowed: [bug]\n", "", 1)
					if imported {
						require.NoError(t, os.WriteFile(filepath.Join(dir, "hook.md"), []byte("---\n"+hook+"---\nShared hook.\n"), 0o600))
						hookSource = strings.Replace(hookSource, "on: issues\n", "on: issues\nimports: [hook.md]\n", 1)
					} else {
						hookSource = strings.Replace(hookSource, "on: issues\n", "on: issues\n"+hook, 1)
					}
					require.NoError(t, os.WriteFile(path, []byte(hookSource), 0o600))
					require.ErrorContains(t, compiler.CompileWorkflow(path), "[action-pin]")
				}
			}
		})
	}
}

func TestCompilerLintResolvedSafeOutputFallback(t *testing.T) {
	t.Parallel()
	const setup = GitHubActionsOrgRepo + "/setup@v0.93.5"
	const sha = "0123456789012345678901234567890123456789"
	dir := t.TempDir()
	path := filepath.Join(dir, "resolved.md")
	source := "---\non: workflow_dispatch\nsafe-outputs:\n  actions:\n    custom:\n      uses: " + setup + "\n      inputs: {}\n---\nRun the action.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	compiler := NewCompiler(WithVersion("v0.93.5"), WithLint(true), WithSkipValidation(true))
	compiler.gitRoot = dir
	compiler.actionMode = ActionModeAction
	compiler.readOnly = true
	cache, resolver := compiler.ensureSharedActionCacheAndResolver()
	// The authored action resolves by repository, but generated setup uses its own cache key.
	require.True(t, cache.Set(GitHubActionsOrgRepo, "v0.93.5", sha))
	resolver.MarkFailedForTesting(setup, errors.New("missing version"))
	require.NoError(t, compiler.CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "resolved.lock.yml"))
	require.NoError(t, err)
	require.Contains(t, string(lock), "uses: "+setup)
	require.Contains(t, string(lock), "uses: "+GitHubActionsOrgRepo+"@"+sha)
}

func TestCompilerLintGhAwRuntimeFallback(t *testing.T) {
	originalRelease := IsRelease()
	SetIsRelease(true)
	t.Cleanup(func() { SetIsRelease(originalRelease) })
	dir := t.TempDir()
	path := filepath.Join(dir, "runtime.md")
	require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
tools:
  github: false
runtimes:
  gh-aw:
    version: v0.93.5
steps:
  - run: gh aw version
    env:
      GH_TOKEN: ${{ github.token }}
---
Inspect workflows.
`), 0o600))
	compiler := NewCompiler(WithVersion("v0.93.5"), WithLint(true))
	compiler.gitRoot = dir
	compiler.actionMode = ActionModeAction
	compiler.readOnly = true
	compiler.skipValidation = true
	_, resolver := compiler.ensureSharedActionCacheAndResolver()
	for _, repo := range []string{GitHubActionsOrgRepo, GitHubActionsOrgRepo + "/setup", GitHubActionsOrgRepo + "/setup-cli"} {
		resolver.MarkFailedForTesting(repo+"@v0.93.5", errors.New("missing version"))
	}
	require.NoError(t, compiler.CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "runtime.lock.yml"))
	require.NoError(t, err)
	require.Contains(t, string(lock), "uses: "+GitHubActionsOrgRepo+"/setup-cli@v0.93.5")
}

func TestCompilerGeneratedActionRefsOwnership(t *testing.T) {
	t.Parallel()
	const reference = "github/gh-aw-actions/setup@v0.93.5"
	for _, tc := range []struct {
		name      string
		failure   actionpins.ResolutionFailure
		generated bool
		jobs      map[string]any
		want      bool
	}{
		{name: "authored matching failure", failure: actionpins.ResolutionFailure{Repo: "github/gh-aw-actions/setup", Ref: "v0.93.5"}},
		{name: "sibling action failure", failure: actionpins.ResolutionFailure{Repo: "github/gh-aw-actions/create-issue", Ref: "v0.93.5"}, want: true},
		{name: "different version failure", failure: actionpins.ResolutionFailure{Repo: "github/gh-aw-actions/setup", Ref: "v1"}, want: true},
		{name: "generated matching failure", failure: actionpins.ResolutionFailure{Repo: "github/gh-aw-actions/setup", Ref: "v0.93.5"}, generated: true, want: true},
		{name: "job env is not an action", jobs: map[string]any{"custom": map[string]any{"env": map[string]any{"uses": reference}}}, want: true},
		{name: "step env and inputs are not actions", jobs: map[string]any{"custom": map[string]any{"steps": []any{map[string]any{
			"env": map[string]any{"uses": reference}, "with": map[string]any{"uses": reference},
		}}}}, want: true},
		{name: "authored step", jobs: map[string]any{"custom": map[string]any{"steps": []any{map[string]any{"uses": reference}}}}},
		{name: "authored reusable workflow", jobs: map[string]any{"custom": map[string]any{"uses": reference}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			compiler := newJobBuilderCompiler()
			pins := &pinEvidence{generatedActionRefs: map[string]struct{}{reference: {}}}
			compiler.compileState.pins = pins
			data := &WorkflowData{Jobs: tc.jobs}
			if tc.failure.Repo != "" {
				pins.recordActionResolutionFailure(pinFailure{ResolutionFailure: tc.failure, generated: tc.generated})
			}
			_, got := compiler.compilerGeneratedActionRefs(data, nil)[reference]
			require.Equal(t, tc.want, got)
			require.Contains(t, pins.generatedActionRefs, reference, "filtering must not mutate rendering state")
		})
	}
}

func TestCompilerLintPinFailureRetry(t *testing.T) {
	t.Parallel()
	c := NewCompiler()
	c.gitRoot = t.TempDir()
	data := &WorkflowData{}
	first := c.testBuild(t, data, c.inputsFor(c.split, "workflow.md"))
	discarded := first.pinServices()
	retry := c.testBuild(t, data, c.inputsFor(c.split, "workflow.md"))
	failure := actionpins.ResolutionFailure{Repo: "example/setup", Ref: "v1", ErrorType: actionpins.ResolutionErrorTypePinNotFound}
	const reference = "example/setup@v1"
	for _, pins := range []actionPinServices{discarded, retry.pinServices()} {
		pins.recordGeneratedRef(reference)
		pins.recordResolutionFailure(pinFailure{ResolutionFailure: failure, generated: true})
	}
	discarded.recordResolutionFailure(pinFailure{ResolutionFailure: failure})
	require.NotContains(t, first.compilerGeneratedActionRefs(data, nil), reference)
	require.Contains(t, retry.compilerGeneratedActionRefs(data, nil), reference)
	require.Len(t, first.buildCompileResult(data.Document.UnresolvedActions).ActionResolutionFailures, 2)
	require.Len(t, retry.buildCompileResult(data.Document.UnresolvedActions).ActionResolutionFailures, 1)

	data.Document.UnresolvedActions = []actionpins.ResolutionFailure{failure}
	require.NotContains(t, retry.compilerGeneratedActionRefs(data, nil), reference, "an authored source failure takes precedence over the fallback")
}

func TestCompilerLintSafeOutputActionOrigins(t *testing.T) {
	t.Parallel()
	const authored = "example/action@v1"
	const resolved = "internal/action@0123456789012345678901234567890123456789"
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{Actions: map[string]*SafeOutputActionConfig{
		"custom": {Uses: authored},
	}}}
	rendered := cloneRenderSafeOutputs(data.SafeOutputs, map[string]*SafeOutputActionConfig{
		"custom": {Uses: authored, ResolvedRef: resolved + " # v1"},
	}, false)
	compiler := newJobBuilderCompiler(WithLint(true))
	compiler.compileState.pins = &pinEvidence{}
	compiler.compileState.pins.recordGeneratedActionRef(authored)
	compiler.compileState.pins.recordGeneratedActionRef(resolved)

	require.Equal(t, map[string]struct{}{authored: {}}, compiler.compilerGeneratedActionRefs(data, rendered))
	require.Empty(t, data.SafeOutputs.Actions["custom"].ResolvedRef)
	require.Equal(t, map[string]struct{}{resolved: {}}, compiler.compilerGeneratedActionRefs(data, nil))
	require.Len(t, compiler.compilerGeneratedActionRefs(&WorkflowData{}, nil), 2)
	compiler.settings.actionTag = "v1"
	require.Empty(t, compiler.compilerGeneratedActionRefs(data, rendered))
}

func TestCompilerLintUnavailableJavaScriptDoesNotCountAsWarning(t *testing.T) {
	t.Parallel()
	document, err := aw.Parse("---\non: workflow_dispatch\ngraders:\n  quality:\n    script: 'return 1;'\n---\nTest.\n")
	require.NoError(t, err)
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry-run=%t", dryRun), func(t *testing.T) {
			t.Parallel()
			compiler := NewCompiler(WithLint(true))
			compiler.dryRun = dryRun
			require.NoError(t, compiler.standaloneSteps().lintCompiledWorkflow(&WorkflowData{Document: WorkflowDocument{Source: model.NewSourceDocument(document)}},
				"on: workflow_dispatch\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo safe\n", "test.md"))
			require.Zero(t, compiler.BatchReport().WarningCount)
		})
	}
}

func TestCompilerLintSupportedWorkflowShapes(t *testing.T) {
	t.Parallel()
	for _, shape := range []struct {
		name, frontmatter string
	}{
		{"custom-grader", "graders:\n  quality:\n    script: 'return 1;'\n"},
		{"sandbox-awf", "sandbox: awf\n"},
		{"sandbox-default", "sandbox: default\n"},
		{"object-imports", "imports: {aw: [shared.md]}\n"},
		{"empty-object-imports", "imports: {}\n"},
		{"empty-aw-imports", "imports: {aw: []}\n"},
	} {
		for _, mode := range []string{"normal", "no-emit", "dry-run"} {
			t.Run(shape.name+"/"+mode, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\ntools:\n  bash: [echo]\n---\nShared instructions.\n"), 0o600))
				path := filepath.Join(dir, "test.md")
				source := "---\non: workflow_dispatch\nengine: copilot\npermissions:\n  contents: read\ntools:\n  github: false\n" + shape.frontmatter + "---\nTest supported source shapes.\n"
				require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
				compiler := NewCompiler(WithLint(true), WithNoEmit(mode == "no-emit"))
				compiler.gitRoot = dir
				compiler.readOnly = true
				compiler.skipValidation = true
				compiler.dryRun = mode == "dry-run"
				require.NoError(t, compiler.CompileWorkflow(path))
				lock := filepath.Join(dir, "test.lock.yml")
				if mode == "no-emit" {
					require.NoFileExists(t, lock)
				} else {
					require.FileExists(t, lock)
				}
			})
		}
	}
}

func TestCompilerLintRunsBeforeEmission(t *testing.T) {
	t.Parallel()
	for _, noEmit := range []bool{false, true} {
		for _, skipLint := range []bool{false, true} {
			t.Run(fmt.Sprintf("noEmit=%t/skipLint=%t", noEmit, skipLint), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				path := filepath.Join(dir, "test.md")
				require.NoError(t, os.WriteFile(path, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
jobs:
  print-message:
    runs-on: ubuntu-latest
    timeout-minutes: 1
    steps:
      - run: echo "${{ secrets.TEST_SECRET }}"
---
Test.
`), 0o600))
				compiler := NewCompiler(WithNoEmit(noEmit), WithLint(!skipLint))
				compiler.readOnly = true
				compiler.skipValidation = true
				compiler.strictMode = false
				data, err := compiler.ParseWorkflowFile(path)
				require.NoError(t, err)
				err = compiler.CompileWorkflowData(data, path)
				if !skipLint {
					require.ErrorContains(t, err, "[secret-leak]")
					require.NoFileExists(t, filepath.Join(dir, "test.lock.yml"))
				} else {
					require.NoError(t, err)
					if noEmit {
						require.NoFileExists(t, filepath.Join(dir, "test.lock.yml"))
					} else {
						require.FileExists(t, filepath.Join(dir, "test.lock.yml"))
					}
				}
			})
		}
	}
}
