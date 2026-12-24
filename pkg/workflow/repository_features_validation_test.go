//go:build integration

package workflow

import (
	"strings"
	"testing"
)

func TestValidateRepositoryFeatures(t *testing.T) {
	tests := []struct {
		name         string
		workflowData *WorkflowData
		expectError  bool
		description  string
	}{
		{
			name: "no safe-outputs configured",
			workflowData: &WorkflowData{
				SafeOutputs: nil,
			},
			expectError: false,
			description: "should pass when no safe-outputs are configured",
		},
		{
			name: "safe-outputs without discussions or issues",
			workflowData: &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{
					AddComments: &AddCommentsConfig{},
				},
			},
			expectError: false,
			description: "should pass when safe-outputs don't require discussions or issues",
		},
		{
			name: "create-discussion configured",
			workflowData: &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{
					CreateDiscussions: &CreateDiscussionsConfig{},
				},
			},
			expectError: false, // Will not error if getCurrentRepository fails or API call fails
			description: "validation will check discussions but won't fail on API errors",
		},
		{
			name: "create-issue configured",
			workflowData: &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{},
				},
			},
			expectError: false, // Will not error if getCurrentRepository fails or API call fails
			description: "validation will check issues but won't fail on API errors",
		},
		{
			name: "both discussions and issues configured",
			workflowData: &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{
					CreateDiscussions: &CreateDiscussionsConfig{},
					CreateIssues:      &CreateIssuesConfig{},
				},
			},
			expectError: false, // Will not error if getCurrentRepository fails or API call fails
			description: "validation will check both features but won't fail on API errors",
		},
		{
			// add-comment.discussions (plural) only controls permissions, not repository feature checks
			// Repository feature validation for discussions is only triggered by create-discussion
			name: "add-comment with discussions: true does not trigger repository feature check",
			workflowData: &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{
					AddComments: &AddCommentsConfig{
						Discussions: boolPtr(true),
					},
				},
			},
			expectError: false,
			description: "add-comment.discussions only controls permissions; no discussions feature check is performed",
		},
		{
			name: "add-comment with discussions: false does not trigger repository feature check",
			workflowData: &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{
					AddComments: &AddCommentsConfig{
						Discussions: boolPtr(false),
					},
				},
			},
			expectError: false,
			description: "add-comment.discussions only controls permissions; no discussions feature check is performed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			err := validateRepositoryFeatures(compiler.requestContext(compiler.ctx), diagnosticSink(compiler.report.Sink), compiler.buildSettings, tt.workflowData.SafeOutputs)

			if tt.expectError && err == nil {
				t.Errorf("%s: expected error but got none", tt.description)
			}
			if !tt.expectError && err != nil {
				t.Errorf("%s: unexpected error: %v", tt.description, err)
			}
		})
	}
}

func TestGetCurrentRepository(t *testing.T) {
	// This test will only pass when running in a git repository with GitHub remote
	// It's expected to fail in non-git environments
	repo, err := getCurrentRepositoryDetails()

	if err != nil {
		t.Logf("getCurrentRepository failed (expected in non-git environment): %v", err)
		// Don't fail the test - this is expected when not in a git repo
		return
	}

	if repo.name == "" {
		t.Error("expected non-empty repository name")
	}

	// Verify format is owner/repo
	if len(repo.name) < 3 || !strings.Contains(repo.name, "/") {
		t.Errorf("repository name %q doesn't match expected format owner/repo", repo.name)
	}

	t.Logf("Current repository: %s", repo.name)
}

func TestCheckRepositoryHasDiscussions(t *testing.T) {
	// Test with the current repository (github/gh-aw)
	// This test will only pass when GitHub CLI is authenticated
	repo := "github/gh-aw"

	hasDiscussions, err := checkRepositoryHasDiscussionsOnHost(diagnosticSink{}, repo, "github.com", false)
	if err != nil {
		t.Logf("checkRepositoryHasDiscussions failed (may be auth issue): %v", err)
		// Don't fail - this could be due to auth or network issues
		return
	}

	t.Logf("Repository %s has discussions enabled: %v", repo, hasDiscussions)
}

func TestCheckRepositoryHasIssues(t *testing.T) {
	// Test with the current repository (github/gh-aw)
	// This test will only pass when GitHub CLI is authenticated
	repo := "github/gh-aw"

	hasIssues, err := checkRepositoryHasIssuesOnHost(diagnosticSink{}, repo, "github.com", false)
	if err != nil {
		t.Logf("checkRepositoryHasIssues failed (may be auth issue): %v", err)
		// Don't fail - this could be due to auth or network issues
		return
	}

	t.Logf("Repository %s has issues enabled: %v", repo, hasIssues)

	// Issues should definitely be enabled for github/gh-aw
	if !hasIssues {
		t.Error("Expected github/gh-aw to have issues enabled")
	}
}

func TestCheckRepositoryInvalidFormat(t *testing.T) {
	// Test with invalid repository format
	_, err := checkRepositoryHasDiscussionsOnHost(diagnosticSink{}, "invalid-format", "github.com", false)
	if err == nil {
		t.Error("expected error for invalid repository format")
	}

	_, err = checkRepositoryHasIssuesOnHost(diagnosticSink{}, "invalid/format/too/many/slashes", "github.com", false)
	if err != nil {
		// This might actually succeed if the API is lenient
		t.Logf("Got error for invalid format (expected): %v", err)
	}
}

func TestCheckRepositoryHasIssuesUncached(t *testing.T) {
	// Test the REST client code path directly
	// This test exercises the api.NewRESTClient() (with disk cache enabled) and client.DoWithContext() path
	repo := "github/gh-aw"

	hasIssues, err := checkRepositoryHasIssuesUncachedOnHost(repo, "github.com")
	if err != nil {
		t.Logf("checkRepositoryHasIssuesUncached failed (may be auth issue): %v", err)
		// Don't fail - this could be due to auth or network issues
		return
	}

	t.Logf("Repository %s has issues enabled: %v", repo, hasIssues)

	// Issues should definitely be enabled for github/gh-aw
	if !hasIssues {
		t.Error("Expected github/gh-aw to have issues enabled")
	}
}

func TestCheckRepositoryHasIssuesUncachedWithInvalidRepo(t *testing.T) {
	// Test REST client error handling with non-existent repository
	repo := "githubnext/this-repo-definitely-does-not-exist-12345"

	_, err := checkRepositoryHasIssuesUncachedOnHost(repo, "github.com")
	if err == nil {
		t.Error("expected error for non-existent repository")
	}

	// The error should mention either "failed to query repository" or "failed to create REST client"
	// (depending on whether authentication is available)
	if err != nil {
		errMsg := err.Error()
		if !strings.Contains(errMsg, "failed to query repository") && !strings.Contains(errMsg, "failed to create REST client") {
			t.Errorf("expected error to contain 'failed to query repository' or 'failed to create REST client', got: %v", err)
		}
	}
}

func TestCheckRepositoryHasIssuesWithCaching(t *testing.T) {
	// Test that caching works correctly with the REST client
	repo := "github/gh-aw"

	// First call - should fetch from API
	hasIssues1, err1 := checkRepositoryHasIssuesOnHost(diagnosticSink{}, repo, "github.com", false)
	if err1 != nil {
		t.Logf("First call failed (may be auth issue): %v", err1)
		// Don't fail - this could be due to auth or network issues
		return
	}

	// Second call - should return cached result
	hasIssues2, err2 := checkRepositoryHasIssuesOnHost(diagnosticSink{}, repo, "github.com", false)
	if err2 != nil {
		t.Fatalf("Second call failed unexpectedly: %v", err2)
	}

	// Both calls should return the same result
	if hasIssues1 != hasIssues2 {
		t.Errorf("cached result differs from first result: first=%v, second=%v", hasIssues1, hasIssues2)
	}

	// Issues should definitely be enabled for github/gh-aw
	if !hasIssues1 {
		t.Error("Expected github/gh-aw to have issues enabled")
	}
}
