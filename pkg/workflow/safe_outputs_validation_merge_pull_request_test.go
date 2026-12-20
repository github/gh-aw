//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSafeOutputsMergePullRequestLabelValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  *SafeOutputsConfig
		wantErr string
	}{
		{
			name: "empty required-labels entry fails",
			config: &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{
					AllowedBaseBranches: []string{"agent-work/*"},
					RequiredLabels:      []string{"safe-to-merge", "   "},
				},
			},
			wantErr: "safe-outputs.merge-pull-request.required-labels[1] cannot be empty",
		},
		{
			name: "non-empty labels pass",
			config: &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{
					AllowedBaseBranches: []string{"agent-work/*"},
					RequiredLabels:      []string{"safe-to-merge", "automerge"},
				},
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSafeOutputsMergePullRequest(tt.config)
			if tt.wantErr == "" {
				assert.NoError(t, err, "expected merge-pull-request label validation to pass")
				return
			}
			require.Error(t, err, "expected merge-pull-request label validation to fail")
			require.ErrorContains(t, err, tt.wantErr, "expected validation error to include field-specific message")
			require.ErrorContains(t, err, "Example:", "expected validation error to include an example")
		})
	}
}

func TestValidateSafeOutputsMergePullRequestAllowedBranchesValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  *SafeOutputsConfig
		wantErr string
	}{
		{
			name: "invalid pattern at index 0 fails",
			config: &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{
					AllowedBaseBranches: []string{"agent-work/*"},
					AllowedBranches:     []string{"feature branch"},
				},
			},
			wantErr: `invalid glob pattern "feature branch" in safe-outputs.merge-pull-request.allowed-branches[0]`,
		},
		{
			name: "invalid pattern at index 1 reports index 1",
			config: &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{
					AllowedBaseBranches: []string{"agent-work/*"},
					AllowedBranches:     []string{"main", "feature branch"},
				},
			},
			wantErr: `invalid glob pattern "feature branch" in safe-outputs.merge-pull-request.allowed-branches[1]`,
		},
		{
			name: "valid patterns pass",
			config: &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{
					AllowedBaseBranches: []string{"agent-work/*"},
					AllowedBranches:     []string{"main", "feature/*"},
				},
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSafeOutputsMergePullRequest(tt.config)
			if tt.wantErr == "" {
				assert.NoError(t, err, "expected merge-pull-request allowed-branches validation to pass")
				return
			}

			require.Error(t, err, "expected merge-pull-request allowed-branches validation to fail")
			require.ErrorContains(t, err, tt.wantErr, "expected field-specific allowed-branches error")
			require.ErrorContains(t, err, "Example:", "expected validation error to include an example")
		})
	}
}

func TestMergePullRequestCheckProducers(t *testing.T) {
	for _, tt := range []struct {
		name    string
		apps    map[string]int64
		wantErr string
	}{
		{"expected producer", map[string]int64{"ci": 123}, ""},
		{"large app ID", map[string]int64{"ci": 9007199254740991}, ""},
		{"unknown check", map[string]int64{"other": 123}, "not listed in required-checks"},
		{"invalid app", map[string]int64{"ci": 0}, "positive GitHub App ID"},
		{"unsafe app ID", map[string]int64{"ci": 9007199254740992}, "positive GitHub App ID"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := &SafeOutputsConfig{MergePullRequest: &MergePullRequestConfig{AllowedBaseBranches: []string{"agent-work/*"}, RequiredChecks: []string{"ci"}, RequiredCheckApps: tt.apps}}
			err := validateMergePullRequestPolicies(config, "Test Workflow")
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestMergePullRequestRejectsAgentControlledChecks(t *testing.T) {
	tests := []struct {
		name         string
		workflowName string
		checkName    string
		requiredName string
		wantErr      bool
	}{
		{"explicit overlap", "Workflow", "ci/test", "ci/test", true},
		{"default workflow name overlap", "Workflow", "", "Workflow (Result)", true},
		{"explicit workflow name deduplicated", "Workflow", "Workflow", "Workflow (Result)", true},
		{"fallback name overlap", "", "", "Agent Check", true},
		{"independent check", "Workflow", "agent-result", "ci/test", false},
		{"exact names only", "Workflow", "ci/test", "CI/Test", false},
		{"workflow check distinct from result", "Workflow", "", "Workflow", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &SafeOutputsConfig{
				MergePullRequest: &MergePullRequestConfig{AllowedBaseBranches: []string{"agent-work/*"}, RequiredChecks: []string{tt.requiredName}},
				CreateCheckRun:   &CreateCheckRunConfig{Name: tt.checkName},
			}

			err := validateMergePullRequestPolicies(config, tt.workflowName)
			if tt.wantErr {
				require.ErrorContains(t, err, "agent-controlled create-check-run name")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestMergePullRequestAllowedBaseBranchesCompilation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		patterns any
		valid    bool
	}{
		{"scoped", []string{"integration", "agent-work/*", "agent-work/**"}, true},
		{"expression string", "${{inputs.base}}", false},
		{"expression entry", []string{"${{inputs.base}}"}, false},
		{"embedded expression", []string{"agent-work/${{inputs.base}}"}, false},
		{"negation", []string{"agent-work/**", "!agent-work/prod"}, false},
		{"character class", []string{"agent-work/[ab]"}, false},
		{"unrestricted", []string{"**/**"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patterns, err := json.Marshal(tc.patterns)
			require.NoError(t, err)
			path := filepath.Join(t.TempDir(), "merge-policy.md")
			content := fmt.Sprintf(`---
on: workflow_dispatch
engine: copilot
safe-outputs:
  merge-pull-request:
    allowed-base-branches: %s
---
# Merge policy
Evaluate the pull request.
`, patterns)
			require.NoError(t, os.WriteFile(path, []byte(content), 0600))
			compiler := NewFileCompiler(CompilerOptions{StrictMode: false})
			err = compiler.CompileWorkflow(path)
			if !tc.valid {
				require.ErrorContains(t, err, "allowed-base-branches")
				_, err = os.Stat(filepath.Join(filepath.Dir(path), "merge-policy.lock.yml"))
				require.True(t, os.IsNotExist(err), "invalid policy must not produce an executable workflow")
				return
			}
			require.NoError(t, err)
			compiled, err := os.ReadFile(filepath.Join(filepath.Dir(path), "merge-policy.lock.yml"))
			require.NoError(t, err)
			assert.Contains(t, string(compiled), `\"allowed_base_branches\":[\"integration\",\"agent-work/*\",\"agent-work/**\"]`)
		})
	}
}
