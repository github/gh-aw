//go:build !integration

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/maintenance"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func TestAppTokenPermissionsAtCompileTime(t *testing.T) {
	for _, tc := range []struct {
		name         string
		strict       string
		repositories string
		inputs       string
		uses         string
		wantError    bool
		wantWarn     bool
	}{
		{"strict unscoped", "", "          repositories: ${{ github.repository }}\n", "", "", true, false},
		{"case variant strict unscoped", "", "          repositories: ${{ github.repository }}\n", "", "Actions/create-github-app-token@v3.2.0", true, false},
		{"non-strict unscoped", "strict: false\n", "          repositories: ${{ github.repository }}\n", "", "", false, true},
		{"strict empty permission", "", "          repositories: ${{ github.repository }}\n", "          permission-contents: ''\n", "", true, false},
		{"strict invalid permission", "", "          repositories: ${{ github.repository }}\n", "          permission-contents: invalid\n", "", true, false},
		{"strict none permission", "", "          repositories: ${{ github.repository }}\n", "          Permission-contents: none\n", "", false, false},
		{"strict scoped", "", "          repositories: ${{ github.repository }}\n", "          permission-contents: read\n", "", false, false},
		{"non-strict scoped", "strict: false\n", "          repositories: ${{ github.repository }}\n", "          permission-issues: write\n", "", false, false},
		{"strict missing repositories", "", "", "          permission-contents: read\n", "", true, false},
		{"non-strict missing repositories", "strict: false\n", "", "          permission-contents: read\n", "", false, true},
		{"strict empty repositories", "", "          repositories: ''\n", "          permission-contents: read\n", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "app-token.md")
			uses := tc.uses
			if uses == "" {
				uses = "actions/create-github-app-token@v3.2.0"
			}
			content := "---\nname: App token test\non: workflow_dispatch\n" + tc.strict +
				"network:\n  allowed: [defaults]\njobs:\n  activation:\n    steps:\n" +
				"      - name: Mint app token\n        uses: " + uses + "\n" +
				"        with:\n          app-id: ${{ vars.APP_ID }}\n          private-key: ${{ secrets.APP_KEY }}\n" +
				tc.repositories + tc.inputs + "---\n\n# Test\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			compiler := NewCompiler()
			err := compiler.CompileWorkflow(path)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "strict mode: actions/create-github-app-token") {
					t.Fatalf("expected strict app token scope error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected compile error: %v", err)
			}
			if tc.wantWarn && compiler.BatchReport().WarningCount == 0 {
				t.Fatal("expected a warning for unscoped app token")
			}
			if !tc.wantError {
				if _, err := os.Stat(filepath.Join(dir, "app-token.lock.yml")); err != nil {
					t.Fatalf("expected compiled lock file: %v", err)
				}
			}
			if tc.name == "non-strict unscoped" {
				data, err := compiler.ParseWorkflowFile(path)
				if err != nil {
					t.Fatalf("parse non-strict workflow: %v", err)
				}
				compiler.strictMode = true
				_, err = compiler.CompileToYAML(data, path)
				if err == nil || !strings.Contains(err.Error(), "strict mode: actions/create-github-app-token") {
					t.Fatalf("expected compile-time override to reject the unscoped token, got %v", err)
				}
			}
		})
	}
}

func TestAppTokenPermissionsCheckAllCompiledJobs(t *testing.T) {
	compiler := newJobBuilderCompiler()
	workflow := map[string]any{"jobs": map[string]any{
		"custom": map[string]any{"steps": []any{
			map[string]any{"uses": "actions/create-github-app-token@sha", "with": map[string]any{"private-key": "secret"}},
		}},
	}}
	err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, nil)
	if err == nil || !strings.Contains(err.Error(), `job "custom"`) {
		t.Fatalf("expected custom job permission error, got %v", err)
	}
	if !strings.Contains(err.Error(), "repositories: ${{ github.repository }}") {
		t.Fatalf("expected missing-repositories error to recommend the trusted repository context, got %v", err)
	}
}

func TestGatewayAppTokenRevocation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		inputs  map[string]any
		allowed bool
	}{
		{"default", nil, true},
		{"explicit false", map[string]any{"skip-token-revoke": false}, true},
		{"string false", map[string]any{"skip-token-revoke": "false"}, true},
		{"case variant false", map[string]any{"Skip-Token-Revoke": "FALSE"}, true},
		{"true", map[string]any{"skip-token-revoke": true}, false},
		{"string true", map[string]any{"skip-token-revoke": "true"}, false},
		{"case variant true", map[string]any{"Skip-Token-Revoke": "TRUE"}, false},
		{"expression", map[string]any{"skip-token-revoke": "${{ inputs.skip_revoke }}"}, false},
		{"constant expression", map[string]any{"skip-token-revoke": "${{ false }}"}, false},
		{"empty", map[string]any{"skip-token-revoke": ""}, false},
		{"null", map[string]any{"skip-token-revoke": nil}, false},
		{"number", map[string]any{"skip-token-revoke": 0}, false},
		{"conflicting aliases", map[string]any{"skip-token-revoke": false, "Skip-Token-Revoke": true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			with := map[string]any{"repositories": "${{ github.repository }}", "permission-contents": "read"}
			maps.Copy(with, tc.inputs)
			workflow := map[string]any{"jobs": map[string]any{"custom": map[string]any{"steps": []any{
				map[string]any{"uses": "Actions/create-github-app-token@sha", "with": with},
			}}}}
			for _, strict := range []bool{false, true} {
				compiler := newJobBuilderCompiler()
				err := validateAppTokenPermissions(&compiler.settings.report, workflow, strict, true, nil)
				if tc.allowed && err != nil {
					t.Fatalf("revocation-enabled step must compile: %v", err)
				}
				if !tc.allowed && (err == nil || !strings.Contains(err.Error(), "revoke its token")) {
					t.Fatalf("gateway token cleanup must be mandatory even outside strict mode: %v", err)
				}
				if err := validateAppTokenPermissions(&compiler.settings.report, workflow, strict, false, nil); err != nil {
					t.Fatalf("gateway cleanup enforcement must not change native workflow policy: %v", err)
				}
			}
		})
	}
}

func TestAppTokenPermissionsGeneratedWildcardRepositories(t *testing.T) {
	for _, tc := range []struct {
		name     string
		config   string
		stepID   string
		warnings int
	}{
		{
			name:   "github tool",
			config: "tools:\n  github:\n    toolsets: [repos]\n    github-app:\n      app-id: ${{ vars.APP_ID }}\n      private-key: ${{ secrets.APP_KEY }}\n      repositories: [\"*\"]\n",
			stepID: "github-mcp-app-token",
		},
		{
			name: "plugin checkout",
			config: "plugins:\n  - plugin: octo-org/private-plugin@" + testPluginSHA + "\n" +
				"    github-app:\n      app-id: \"123456\"\n      private-key: ${{ secrets.APP_KEY }}\n      repositories: [\"*\"]\n",
			stepID:   "plugin-app-token-0",
			warnings: 1, // Plugins are experimental.
		},
		{
			name:   "safe outputs",
			config: "safe-outputs:\n  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n    repositories: [\"*\"]\n  create-issue:\n",
			stepID: "safe-outputs-app-token",
		},
		{
			name: "dispatch repository safe output",
			config: "safe-outputs:\n  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n    repositories: [\"*\"]\n" +
				"  dispatch-repository:\n    trigger-ci:\n      workflow: ci.yml\n      event_type: ci_trigger\n      repository: github/gh-aw\n",
			stepID:   "safe-outputs-app-token",
			warnings: 0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "wildcard.md")
			content := "---\non: workflow_dispatch\nstrict: true\nengine: copilot\npermissions:\n  contents: read\nnetwork:\n  allowed: [defaults]\n" +
				tc.config + "---\n\nTest wildcard token.\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			compiler := NewCompiler()
			compiler.approve = true
			if err := compiler.CompileWorkflow(path); err != nil {
				t.Fatalf("explicit wildcard should compile in strict mode: %v", err)
			}
			if compiler.BatchReport().WarningCount != tc.warnings {
				t.Fatalf("unexpected warning count: got %d, want %d", compiler.BatchReport().WarningCount, tc.warnings)
			}
			lock, err := os.ReadFile(filepath.Join(dir, "wildcard.lock.yml"))
			if err != nil {
				t.Fatal(err)
			}
			step := strings.SplitN(string(lock), "id: "+tc.stepID, 2)
			if len(step) != 2 {
				t.Fatalf("missing generated token step %s", tc.stepID)
			}
			tokenInputs := strings.SplitN(step[1], "\n      - name:", 2)[0]
			if strings.Contains(tokenInputs, "repositories:") || !strings.Contains(tokenInputs, "permission-") {
				t.Fatalf("wildcard token must omit repositories and retain explicit permissions:\n%s", tokenInputs)
			}
		})
	}
}

func TestAppTokenOriginsFollowRetainedJobs(t *testing.T) {
	compiler := newJobBuilderCompiler()
	app := &GitHubAppConfig{AppID: "123", PrivateKey: "${{ secrets.KEY }}", Repositories: []string{"*"}}
	data := &WorkflowData{
		SafeOutputs:   &SafeOutputsConfig{GitHubApp: app, CreateIssues: &CreateIssuesConfig{}},
		Observability: observability.Resolved{State: observability.StateConfigured, GitHubApp: app},
	}
	job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, "agent", "test.md")
	if err != nil {
		t.Fatal(err)
	}
	jobs := NewJobManager()
	var steps []any
	for _, id := range []string{otlpOIDCMintStepID, "safe-outputs-app-token"} {
		steps = append(steps, map[string]any{
			"id": id, "uses": "actions/create-github-app-token@sha",
			"with": map[string]any{"client-id": app.AppID, "private-key": app.PrivateKey, "permission-contents": "read"},
		})
	}
	workflow := map[string]any{"jobs": map[string]any{"safe_outputs": map[string]any{"steps": steps}}}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, jobs.appTokenOrigins()); err == nil || !strings.Contains(err.Error(), "repositories input") {
		t.Fatalf("omitted job must not grant a wildcard exemption, got %v", err)
	}
	if err := jobs.AddJob(job); err != nil {
		t.Fatal(err)
	}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, jobs.appTokenOrigins()); err != nil {
		t.Fatalf("retained job must account for both setup and safe output tokens: %v", err)
	}
}

func TestAppTokenPermissionsWildcardStillChecksPermissionsAndOtherSteps(t *testing.T) {
	host := NewCompiler()
	compiler := host.standaloneSteps()
	var appTokens appTokenOrigins
	compiler.jobRefs().buildGitHubAppTokenMintStepForJob(&appTokens,
		"agent",
		&GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key", Repositories: []string{"*"}},
		nil, "", "", "Mint token", "generated-token",
	)
	generated := map[string]any{
		"id": "generated-token", "uses": "actions/create-github-app-token@sha",
		"with": map[string]any{"client-id": "app-id", "private-key": "private-key"},
	}
	workflow := map[string]any{"jobs": map[string]any{"agent": map[string]any{"steps": []any{generated}}}}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, appTokens); err == nil || !strings.Contains(err.Error(), "permission-*") {
		t.Fatalf("wildcard must not bypass permission checks, got %v", err)
	}
	generated["with"].(map[string]any)["permission-contents"] = "read"
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, appTokens); err != nil {
		t.Fatalf("generated wildcard should pass with explicit permissions: %v", err)
	}
	workflow["jobs"].(map[string]any)["agent"].(map[string]any)["steps"] = append(
		workflow["jobs"].(map[string]any)["agent"].(map[string]any)["steps"].([]any),
		map[string]any{
			"id": "generated-token", "uses": "actions/create-github-app-token@sha",
			"with": map[string]any{
				"client-id": "app-id", "private-key": "private-key", "permission-contents": "read",
			},
		},
	)
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, appTokens); err == nil || !strings.Contains(err.Error(), "repositories input") {
		t.Fatalf("duplicate matching step in the generated job must still require repository scoping, got %v", err)
	}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, false, false, appTokens); err != nil || compiler.settings.report.BatchReport().WarningCount != 1 {
		t.Fatalf("expected one warning for the extra matching step, got %d warnings and %v", compiler.settings.report.BatchReport().WarningCount, err)
	}
	workflow["jobs"].(map[string]any)["custom"] = map[string]any{"steps": []any{
		map[string]any{
			"id": "generated-token", "uses": "actions/create-github-app-token@sha",
			"with": map[string]any{
				"client-id": "app-id", "private-key": "private-key", "permission-contents": "read",
			},
		},
	}}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, appTokens); err == nil || !strings.Contains(err.Error(), "repositories input") {
		t.Fatalf("matching steps in another job must still require repository scoping, got %v", err)
	}
	compiler = host.standaloneSteps()
	workflow = map[string]any{"jobs": map[string]any{"agent": map[string]any{"steps": []any{generated}}}}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, NewJobManager().appTokenOrigins()); err == nil || !strings.Contains(err.Error(), "repositories input") {
		t.Fatalf("a lookalike in a later build must not inherit a wildcard exemption, got %v", err)
	}
}

func TestAppTokenPermissionsCoverageWildcardDoesNotExemptSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()
	buildUploadCodeCoverageToken(compiler.jobRefs(), &WorkflowData{SafeOutputs: &SafeOutputsConfig{
		UploadCodeCoverage: &UploadCodeCoverageConfig{},
		GitHubApp:          &GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key", Repositories: []string{"*"}},
	}}, nil)
	workflow := map[string]any{"jobs": map[string]any{"upload_code_coverage": map[string]any{"steps": []any{
		map[string]any{
			"id": "upload-code-coverage-app-token", "uses": "actions/create-github-app-token@sha",
			"with": map[string]any{
				"client-id": "app-id", "private-key": "private-key", "permission-contents": "read",
			},
		},
	}}}}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, true, false, nil); err == nil || !strings.Contains(err.Error(), "repositories input") {
		t.Fatalf("building an untracked YAML fragment must not exempt a step, got %v", err)
	}
	if err := validateAppTokenPermissions(&compiler.settings.report, workflow, false, false, nil); err != nil || compiler.settings.report.BatchReport().WarningCount != 1 {
		t.Fatalf("expected one coverage scoping warning, got %d warnings and %v", compiler.settings.report.BatchReport().WarningCount, err)
	}
}

func TestAppTokenPermissionsGeneratedPreActivationStep(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app-token.md")
	content := `---
name: App token skip-if test
on:
  workflow_dispatch:
  skip-if-match: "is:issue is:open label:test"
  github-app:
    client-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_KEY }}
network:
  allowed: [defaults]
---

# Test
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(path); err != nil {
		t.Fatalf("expected generated pre-activation token to compile: %v", err)
	}
	lockContent, err := os.ReadFile(filepath.Join(dir, "app-token.lock.yml"))
	if err != nil {
		t.Fatalf("expected compiled lock file: %v", err)
	}
	for _, permission := range []string{"permission-issues: read", "permission-pull-requests: read"} {
		if !strings.Contains(string(lockContent), permission) {
			t.Errorf("expected generated token permissions to contain %q", permission)
		}
		if !strings.Contains(string(lockContent), "repositories: ${{ github.event.repository.name }}") {
			t.Fatal("expected generated token to explicitly scope repositories to the current repository")
		}
	}
}

func TestAppTokenPermissionsGeneratedTokenDefaults(t *testing.T) {
	compiler := NewCompiler()
	app := &GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"}

	steps := workflowyaml.SharedSteps(compiler.standaloneSteps().jobRefs().buildGitHubAppTokenMintStepWithMeta(
		app, nil, "", "", "Mint token", "mint-token",
	)...)
	if !strings.Contains(steps, "permission-contents: read") {
		t.Fatalf("expected nil permission config to default to contents: read, got:\n%s", steps)
	}

	app.Permissions = map[string]string{"contents": "none"}
	steps = workflowyaml.SharedSteps(compiler.standaloneSteps().jobRefs().buildGitHubAppTokenMintStepWithMeta(
		app, nil, "", "", "Mint token", "mint-token",
	)...)
	if !strings.Contains(steps, "permission-contents: none") {
		t.Fatalf("expected app permission override to be emitted with nil permissions, got:\n%s", steps)
	}

	steps = workflowyaml.SharedSteps(compiler.standaloneSteps().jobRefs().buildGitHubAppTokenMintStepWithMeta(
		app, permissions.New(), "", "", "Mint token", "mint-token",
	)...)
	if !strings.Contains(steps, "permission-contents: none") {
		t.Fatalf("expected empty permissions to emit an explicit none scope, got:\n%s", steps)
	}
}

func TestAppTokenPermissionsPushToPullRequestBranch(t *testing.T) {
	for _, check := range []string{"", "    check-branch-protection: true\n", "    check-branch-protection: false\n"} {
		t.Run(strings.TrimSpace(check), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "push.md")
			content := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
network:
  allowed: [defaults]
safe-outputs:
  github-app:
    app-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_KEY }}
  push-to-pull-request-branch:
` + check + `---

Test push permissions.
`
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			compiler := NewCompiler()
			if err := compiler.CompileWorkflow(path); err != nil {
				t.Fatalf("expected push handler with GitHub App to compile: %v", err)
			}
			lock, err := os.ReadFile(filepath.Join(dir, "push.lock.yml"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(lock), "permission-administration:") {
				t.Fatal("push handler must not request Administration permission")
			}
			for _, permission := range []string{"permission-contents: write", "permission-pull-requests: write"} {
				if !strings.Contains(string(lock), permission) {
					t.Errorf("push handler must retain %s", permission)
				}
			}
		})
	}
}

func TestAppTokenPermissionsGeneratedOTLPAndSideRepoSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		Observability: observability.Resolved{
			State: observability.StateConfigured,
			GitHubApp: &GitHubAppConfig{
				AppID:      "app-id",
				PrivateKey: "private-key",
			},
		},
	}
	otlpSteps := strings.Join(compiler.generateOTLPOIDCMintStep(data), "")
	if !strings.Contains(otlpSteps, "permission-contents: read") {
		t.Fatalf("expected OTLP token to explicitly scope repository content access, got:\n%s", otlpSteps)
	}

	sideRepoSteps := workflowyaml.SharedSteps(maintenance.SideRepoAppTokenMintSteps(
		&GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"},
		"owner/repo",
		nil,
	)...)
	for _, permission := range []string{
		"permission-actions: read",
		"permission-contents: write",
		"permission-discussions: write",
		"permission-issues: write",
		"permission-pull-requests: write",
	} {
		if !strings.Contains(sideRepoSteps, permission) {
			t.Errorf("expected side-repository token permission %q", permission)
		}
	}
}
