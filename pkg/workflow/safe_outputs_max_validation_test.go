//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTypedSafeOutputOrder(t *testing.T) {
	cfg := &SafeOutputsConfig{
		LinkSubIssue:                    &LinkSubIssueConfig{},
		MarkPullRequestAsReadyForReview: &MarkPullRequestAsReadyForReviewConfig{},
		ApproveWorkflowRun:              &ApproveWorkflowRunConfig{},
		MergePullRequest:                &MergePullRequestConfig{},
	}
	cfg.LinkSubIssue.Max = strPtr("0")
	cfg.MarkPullRequestAsReadyForReview.Max = strPtr("0")
	cfg.ApproveWorkflowRun.Max = strPtr("0")
	cfg.MergePullRequest.Max = strPtr("0")
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.link-sub-issue:")
	cfg.LinkSubIssue = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.mark-pull-request-as-ready-for-review:")
	cfg.MarkPullRequestAsReadyForReview.Max = strPtr("2")
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.approve-workflow-run:")
	cfg.ApproveWorkflowRun.Max = strPtr("3")
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.merge-pull-request:")
	cfg.MergePullRequest = nil
	sections := buildSafeOutputsSections(diagnosticSink{}, cfg, nil, nil)
	require.NotEmpty(t, sections)
	require.Contains(t, sections[0].Content, "mark_pull_request_as_ready_for_review(max:2), approve_workflow_run(max:3)")
}

func TestTypedSafeOutputMaxAcrossFamilies(t *testing.T) {
	cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"create-issue":          map[string]any{"max": 0},
		"create-issue-artifact": map[string]any{"max-size": "bad-size", "max": 0},
		"create-discussion":     map[string]any{"max": 0},
		"create-check-run":      map[string]any{"max": 0},
		"add-reviewer":          map[string]any{"max": 0},
	}})
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.add-reviewer: max")
	cfg.AddReviewer = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.create-check-run: max")
	cfg.CreateCheckRun = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.create-discussion: max")
	cfg.CreateDiscussions = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.create-issue-artifact.max-size:")
	cfg.CreateIssueArtifact = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.create-issue: max")
}

func TestTypedSafeOutputDiagnosticAndDispatchOrder(t *testing.T) {
	cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"missing-data":         map[string]any{"max": 0},
		"request-continuation": map[string]any{"max": -1},
		"upload-code-coverage": map[string]any{"max": 0},
		"dispatch-repository": map[string]any{
			"z": map[string]any{"max": 0},
			"a": map[string]any{"max": -2},
		},
	}})
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.report-missing-data: max")
	cfg.MissingData = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.request-continuation: max must be a positive integer, got -1")
	cfg.RequestContinuation = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.upload-code-coverage: max")
	cfg.UploadCodeCoverage = nil
	require.ErrorContains(t, safeoutputs.ValidateSafeOutputsMax(cfg), "safe-outputs.dispatch_repository.a: max")
}

func TestValidateSafeOutputsMax(t *testing.T) {
	t.Run("nil config is valid", func(t *testing.T) {
		err := safeoutputs.ValidateSafeOutputsMax(nil)
		assert.NoError(t, err, "nil config should be valid")
	})

	t.Run("config with no max fields is valid", func(t *testing.T) {
		config := &SafeOutputsConfig{}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "config with no max fields should be valid")
	})

	t.Run("max of 1 is valid", func(t *testing.T) {
		config := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "max: 1 should be valid")
	})

	t.Run("max of 5 is valid", func(t *testing.T) {
		config := &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "max: 5 should be valid")
	})

	t.Run("max of -1 is valid (unlimited)", func(t *testing.T) {
		config := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("-1")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "max: -1 should be valid (means unlimited per spec)")
	})

	t.Run("max of 0 is invalid", func(t *testing.T) {
		config := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("0")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		require.Error(t, err, "max: 0 should be invalid")
		require.ErrorContains(t, err, "max must be a positive integer or -1", "error should explain valid values")
		require.ErrorContains(t, err, "add-comment", "error should mention the field name")
	})

	t.Run("max of -2 is invalid", func(t *testing.T) {
		config := &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("-2")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		require.Error(t, err, "max: -2 should be invalid")
		require.ErrorContains(t, err, "max must be a positive integer or -1", "error should explain valid values")
	})

	t.Run("max as GitHub Actions expression is skipped", func(t *testing.T) {
		config := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("${{ inputs.max }}")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "GitHub Actions expression should be skipped")
	})

	t.Run("nil max is valid", func(t *testing.T) {
		config := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: nil},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "nil max should be valid")
	})

	t.Run("dispatch_repository tool max of 0 is invalid", func(t *testing.T) {
		maxVal := "0"
		config := &SafeOutputsConfig{
			DispatchRepository: &DispatchRepositoryConfig{
				Tools: map[string]*DispatchRepositoryToolConfig{
					"my-tool": {Max: &maxVal},
				},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		require.Error(t, err, "dispatch_repository max: 0 should be invalid")
		require.ErrorContains(t, err, "max must be a positive integer or -1", "error should explain valid values")
		require.ErrorContains(t, err, "my-tool", "error should mention the tool name")
		require.ErrorContains(t, err, "dispatch_repository", "error should use underscore form")
	})

	t.Run("dispatch_repository tool max of -1 is valid (unlimited)", func(t *testing.T) {
		maxVal := "-1"
		config := &SafeOutputsConfig{
			DispatchRepository: &DispatchRepositoryConfig{
				Tools: map[string]*DispatchRepositoryToolConfig{
					"my-tool": {Max: &maxVal},
				},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "dispatch_repository max: -1 should be valid")
	})

	t.Run("dispatch_repository tool max of 1 is valid", func(t *testing.T) {
		maxVal := "1"
		config := &SafeOutputsConfig{
			DispatchRepository: &DispatchRepositoryConfig{
				Tools: map[string]*DispatchRepositoryToolConfig{
					"my-tool": {Max: &maxVal},
				},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "dispatch_repository max: 1 should be valid")
	})

	t.Run("dispatch_repository tool max as expression is skipped", func(t *testing.T) {
		maxVal := "${{ inputs.max }}"
		config := &SafeOutputsConfig{
			DispatchRepository: &DispatchRepositoryConfig{
				Tools: map[string]*DispatchRepositoryToolConfig{
					"my-tool": {Max: &maxVal},
				},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "GitHub Actions expression for dispatch_repository should be skipped")
	})

	t.Run("multiple configs with one invalid returns error", func(t *testing.T) {
		config := &SafeOutputsConfig{
			AddComments: &AddCommentsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("3")},
			},
			CreateIssues: &CreateIssuesConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("0")},
			},
		}
		err := safeoutputs.ValidateSafeOutputsMax(config)
		require.Error(t, err, "config with one invalid max should return error")
		require.ErrorContains(t, err, "max must be a positive integer or -1", "error should explain valid values")
	})
}

func TestValidateSafeOutputsMaxIntegration(t *testing.T) {
	compiler := &Compiler{}

	t.Run("max of 0 is rejected during config extraction via compiler", func(t *testing.T) {
		frontmatter := map[string]any{
			"safe-outputs": map[string]any{
				"add-comment": map[string]any{
					"max": 0,
				},
			},
		}

		config := compiler.extractSafeOutputsConfig(frontmatter)
		require.NotNil(t, config, "config should be extracted")

		err := safeoutputs.ValidateSafeOutputsMax(config)
		require.Error(t, err, "max: 0 should fail validation")
		require.ErrorContains(t, err, "max must be a positive integer or -1", "error message should explain valid values")
	})

	t.Run("max of -2 is rejected during config extraction via compiler", func(t *testing.T) {
		frontmatter := map[string]any{
			"safe-outputs": map[string]any{
				"create-issue": map[string]any{
					"max": -2,
				},
			},
		}

		config := compiler.extractSafeOutputsConfig(frontmatter)
		require.NotNil(t, config, "config should be extracted")

		err := safeoutputs.ValidateSafeOutputsMax(config)
		require.Error(t, err, "max: -2 should fail validation")
		require.ErrorContains(t, err, "max must be a positive integer or -1", "error message should explain valid values")
	})

	t.Run("max of -1 passes validation (unlimited)", func(t *testing.T) {
		frontmatter := map[string]any{
			"safe-outputs": map[string]any{
				"add-comment": map[string]any{
					"max": -1,
				},
			},
		}

		config := compiler.extractSafeOutputsConfig(frontmatter)
		require.NotNil(t, config, "config should be extracted")

		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "max: -1 should pass validation (unlimited per spec)")
	})

	t.Run("max of 1 passes validation", func(t *testing.T) {
		frontmatter := map[string]any{
			"safe-outputs": map[string]any{
				"add-comment": map[string]any{
					"max": 1,
				},
			},
		}

		config := compiler.extractSafeOutputsConfig(frontmatter)
		require.NotNil(t, config, "config should be extracted")

		err := safeoutputs.ValidateSafeOutputsMax(config)
		assert.NoError(t, err, "max: 1 should pass validation")
	})
}
