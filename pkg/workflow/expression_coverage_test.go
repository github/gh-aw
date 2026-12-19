//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBuildFromAllowedForksEmptyList tests BuildFromAllowedForks with empty list
func TestBuildFromAllowedForksEmptyList(t *testing.T) {
	result := BuildFromAllowedForks([]string{})
	expected := "github.event.pull_request.head.repo.id == github.repository_id"
	assert.Equal(t, expected, result.Render(), "BuildFromAllowedForks([]) rendered output mismatch")
}

// TestBuildFromAllowedForksSingleCondition tests BuildFromAllowedForks with single pattern
func TestBuildFromAllowedForksSingleCondition(t *testing.T) {
	// When only the default condition exists, it should return just that condition
	// This tests the len(conditions) == 1 path
	result := BuildFromAllowedForks([]string{})
	rendered := result.Render()
	// Should not have DisjunctionNode wrapping for single condition
	assert.Equal(t, "github.event.pull_request.head.repo.id == github.repository_id", rendered,
		"BuildFromAllowedForks with empty list should return single condition without OR")
}

// TestBuildFromAllowedForksGlobPattern tests BuildFromAllowedForks with glob pattern
func TestBuildFromAllowedForksGlobPattern(t *testing.T) {
	result := BuildFromAllowedForks([]string{"myorg/*"})
	rendered := result.Render()
	// Should include both the default condition AND the glob pattern with OR
	assert.Contains(t, rendered, "github.event.pull_request.head.repo.id == github.repository_id",
		"BuildFromAllowedForks should include default condition")
	assert.Contains(t, rendered, "startsWith(github.event.pull_request.head.repo.full_name, 'myorg/')",
		"BuildFromAllowedForks should include glob pattern condition")
	assert.Contains(t, rendered, "||",
		"BuildFromAllowedForks with multiple conditions should use OR")
}

// TestBuildFromAllowedForksExactMatch tests BuildFromAllowedForks with exact match
func TestBuildFromAllowedForksExactMatch(t *testing.T) {
	result := BuildFromAllowedForks([]string{"myorg/myrepo"})
	rendered := result.Render()
	// Should include both the default condition AND the exact match with OR
	assert.Contains(t, rendered, "github.event.pull_request.head.repo.id == github.repository_id",
		"BuildFromAllowedForks should include default condition")
	assert.Contains(t, rendered, "github.event.pull_request.head.repo.full_name == 'myorg/myrepo'",
		"BuildFromAllowedForks should include exact match condition")
	assert.Contains(t, rendered, "||",
		"BuildFromAllowedForks with multiple conditions should use OR")
}

// TestBuildFromAllowedForksMixedPatterns tests BuildFromAllowedForks with mixed patterns
func TestBuildFromAllowedForksMixedPatterns(t *testing.T) {
	result := BuildFromAllowedForks([]string{"org1/*", "org2/repo1", "org3/*", "org4/repo2"})
	rendered := result.Render()

	// Should include default condition
	assert.Contains(t, rendered, "github.event.pull_request.head.repo.id == github.repository_id",
		"BuildFromAllowedForks should include default condition")

	// Should include all patterns
	expectedPatterns := []string{
		"startsWith(github.event.pull_request.head.repo.full_name, 'org1/')",
		"github.event.pull_request.head.repo.full_name == 'org2/repo1'",
		"startsWith(github.event.pull_request.head.repo.full_name, 'org3/')",
		"github.event.pull_request.head.repo.full_name == 'org4/repo2'",
	}

	for _, pattern := range expectedPatterns {
		assert.Contains(t, rendered, pattern, "BuildFromAllowedForks should include pattern")
	}

	// Should use DisjunctionNode with OR operators
	assert.Contains(t, rendered, "||", "BuildFromAllowedForks with multiple conditions should use OR")
}
