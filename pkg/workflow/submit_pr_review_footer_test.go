//go:build !integration

package workflow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/triggers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequireFreshReviewSnapshotInHandlerConfig(t *testing.T) {
	compiler := NewCompiler()
	for _, enabled := range []bool{false, true} {
		for _, useInline := range []bool{false, true} {
			config := map[string]any{"require-fresh-snapshot": enabled}
			safeOutputs := &SafeOutputsConfig{}
			var handler string
			if useInline {
				safeOutputs.CreatePullRequestReviewComments = decodedConfig(map[string]any{"create-pull-request-review-comment": config}).CreatePullRequestReviewComments
				handler = "create_pull_request_review_comment"
			} else {
				safeOutputs.SubmitPullRequestReview = decodedConfig(map[string]any{"submit-pull-request-review": config}).SubmitPullRequestReview
				handler = "submit_pull_request_review"
			}
			runtimeConfig := runtimeSafeOutputBuilder(handler)(safeOutputs)
			env := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(&WorkflowData{SafeOutputs: safeOutputs}, "review")
			if enabled {
				require.Equal(t, true, runtimeConfig["require_fresh_snapshot"])
				require.Equal(t, "${{ needs.agent.result }}", env["GH_AW_REVIEW_AGENT_RESULT"])
			} else {
				require.NotContains(t, runtimeConfig, "require_fresh_snapshot")
				require.NotContains(t, env, "GH_AW_REVIEW_AGENT_RESULT")
			}
		}
	}
}

func TestSubmitPRReviewFooterInHandlerConfig(t *testing.T) {
	t.Run("footer included in submit_pull_request_review handler config", func(t *testing.T) {
		compiler := NewCompiler()
		footerValue := "if-body"
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						Max:    strPtr("1"),
						Footer: &footerValue,
					},
				},
				CreatePullRequestReviewComments: &CreatePullRequestReviewCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("10")},
					Side:                 "RIGHT",
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					assert.Equal(t, "if-body", submitConfig["footer"], "Footer should be in submit handler config")

					// create_pull_request_review_comment should NOT have footer
					reviewCommentConfig, ok := handlerConfig["create_pull_request_review_comment"].(map[string]any)
					require.True(t, ok, "create_pull_request_review_comment config should exist")
					_, hasFooter := reviewCommentConfig["footer"]
					assert.False(t, hasFooter, "Footer should not be in review comment handler config")
				}
			}
		}
	})

	t.Run("footer not in handler config when not set", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					_, hasFooter := submitConfig["footer"]
					assert.False(t, hasFooter, "Footer should not be in handler config when not set")
				}
			}
		}
	})

	t.Run("target included in submit_pull_request_review handler config when set", func(t *testing.T) {
		compiler := NewCompiler()
		targetValue := "123"
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig:   BaseSafeOutputConfig{Max: strPtr("1")},
					SafeOutputTargetConfig: SafeOutputTargetConfig{Target: targetValue},
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					assert.Equal(t, "123", submitConfig["target"], "Target should be in submit handler config")
				}
			}
		}
	})

	t.Run("target-repo included in submit_pull_request_review handler config when set", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig:   BaseSafeOutputConfig{Max: strPtr("1")},
					SafeOutputTargetConfig: SafeOutputTargetConfig{TargetRepoSlug: "consumer-org/consumer-repo"},
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					assert.Equal(t, "consumer-org/consumer-repo", submitConfig["target-repo"], "Target-repo should be in submit handler config")
				}
			}
		}
	})

	t.Run("allowed_events included in submit_pull_request_review handler config when set", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
					AllowedEvents:        []string{"COMMENT", "REQUEST_CHANGES"},
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					allowedEvents, ok := submitConfig["allowed_events"].([]any)
					require.True(t, ok, "allowed_events should be present in handler config")
					require.Len(t, allowedEvents, 2, "allowed_events should have 2 entries")
					assert.Equal(t, "COMMENT", allowedEvents[0], "First allowed event should be COMMENT")
					assert.Equal(t, "REQUEST_CHANGES", allowedEvents[1], "Second allowed event should be REQUEST_CHANGES")
				}
			}
		}
	})

	t.Run("allowed_events not in handler config when not set", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					_, hasAllowedEvents := submitConfig["allowed_events"]
					assert.False(t, hasAllowedEvents, "allowed_events should not be in handler config when not set")
				}
			}
		}
	})

	t.Run("supersede_older_reviews included in submit_pull_request_review handler config when true", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			SafeOutputs: &SafeOutputsConfig{
				SubmitPullRequestReview: &SubmitPullRequestReviewConfig{
					BaseSafeOutputConfig:  BaseSafeOutputConfig{Max: strPtr("1")},
					SupersedeOlderReviews: true,
				},
			},
		}

		var steps []string
		compiler.standaloneSteps().addHandlerManagerConfigEnvVar(&steps, workflowData)
		require.NotEmpty(t, steps, "Steps should not be empty")

		stepsContent := strings.Join(steps, "")
		require.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG")

		for _, step := range steps {
			if strings.Contains(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") {
				parts := strings.Split(step, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: ")
				if len(parts) == 2 {
					jsonStr := strings.TrimSpace(parts[1])
					jsonStr = strings.Trim(jsonStr, "\"")
					jsonStr = strings.ReplaceAll(jsonStr, "\\\"", "\"")
					var handlerConfig map[string]any
					err := json.Unmarshal([]byte(jsonStr), &handlerConfig)
					require.NoError(t, err, "Should unmarshal handler config")

					submitConfig, ok := handlerConfig["submit_pull_request_review"].(map[string]any)
					require.True(t, ok, "submit_pull_request_review config should exist")
					supersedeOlderReviews, hasSupersedeOlderReviews := submitConfig["supersede_older_reviews"].(bool)
					require.True(t, hasSupersedeOlderReviews, "supersede_older_reviews should be in handler config when true")
					assert.True(t, supersedeOlderReviews, "supersede_older_reviews should be true")
				}
			}
		}
	})
}

func TestHeadSHAExpressionForTrigger(t *testing.T) {
	headSHAExpressionForTrigger := func(on any) string {
		return triggers.Summarize(map[string]any{"on": on}).HeadSHAExpression
	}
	t.Run("workflow_run takes precedence and list triggers do not supply a head SHA", func(t *testing.T) {
		assert.Equal(t, "${{ github.event.workflow_run.head_sha }}", headSHAExpressionForTrigger(map[string]any{"workflow_run": nil, "pull_request": nil}))
		assert.Empty(t, headSHAExpressionForTrigger([]any{"pull_request"}))
	})
	t.Run("workflow_run map trigger returns workflow_run head_sha expression", func(t *testing.T) {
		onField := map[string]any{
			"workflow_run": map[string]any{"workflows": []any{"CI"}},
		}
		result := headSHAExpressionForTrigger(onField)
		assert.Equal(t, "${{ github.event.workflow_run.head_sha }}", result)
	})

	t.Run("pull_request map trigger returns pull_request head sha expression", func(t *testing.T) {
		onField := map[string]any{
			"pull_request": map[string]any{"types": []any{"opened"}},
		}
		result := headSHAExpressionForTrigger(onField)
		assert.Equal(t, "${{ github.event.pull_request.head.sha }}", result)
	})

	t.Run("pull_request_target map trigger returns pull_request head sha expression", func(t *testing.T) {
		onField := map[string]any{
			"pull_request_target": nil,
		}
		result := headSHAExpressionForTrigger(onField)
		assert.Equal(t, "${{ github.event.pull_request.head.sha }}", result)
	})

	t.Run("workflow_run string trigger returns workflow_run head_sha expression", func(t *testing.T) {
		result := headSHAExpressionForTrigger("workflow_run")
		assert.Equal(t, "${{ github.event.workflow_run.head_sha }}", result)
	})

	t.Run("pull_request string trigger returns pull_request head sha expression", func(t *testing.T) {
		result := headSHAExpressionForTrigger("pull_request")
		assert.Equal(t, "${{ github.event.pull_request.head.sha }}", result)
	})

	t.Run("issues trigger returns empty string", func(t *testing.T) {
		onField := map[string]any{
			"issues": map[string]any{"types": []any{"opened"}},
		}
		result := headSHAExpressionForTrigger(onField)
		assert.Empty(t, result)
	})

	t.Run("push trigger returns empty string", func(t *testing.T) {
		onField := map[string]any{"push": nil}
		result := headSHAExpressionForTrigger(onField)
		assert.Empty(t, result)
	})

	t.Run("nil trigger returns empty string", func(t *testing.T) {
		result := headSHAExpressionForTrigger(nil)
		assert.Empty(t, result)
	})
}

func TestBuildJobLevelSafeOutputEnvVarsHeadSHA(t *testing.T) {
	t.Run("GH_AW_HEAD_SHA set for workflow_run trigger", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			Triggers: triggers.Summarize(map[string]any{
				"on": map[string]any{
					"workflow_run": map[string]any{"workflows": []any{"CI"}},
				},
			}),
		}
		envVars := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(workflowData, "test-workflow")
		assert.Equal(t, "${{ github.event.workflow_run.head_sha }}", envVars["GH_AW_HEAD_SHA"])
	})

	t.Run("GH_AW_HEAD_SHA set for pull_request trigger", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			Triggers: triggers.Summarize(map[string]any{
				"on": map[string]any{
					"pull_request": map[string]any{"types": []any{"opened"}},
				},
			}),
		}
		envVars := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(workflowData, "test-workflow")
		assert.Equal(t, "${{ github.event.pull_request.head.sha }}", envVars["GH_AW_HEAD_SHA"])
	})

	t.Run("GH_AW_HEAD_SHA not set for issues trigger", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{
			DisplayName: "Test",
			Triggers: triggers.Summarize(map[string]any{
				"on": map[string]any{
					"issues": map[string]any{"types": []any{"opened"}},
				},
			}),
		}
		envVars := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(workflowData, "test-workflow")
		_, hasHeadSHA := envVars["GH_AW_HEAD_SHA"]
		assert.False(t, hasHeadSHA, "GH_AW_HEAD_SHA should not be set for issues trigger")
	})

	t.Run("GH_AW_HEAD_SHA not set when no frontmatter on field", func(t *testing.T) {
		compiler := NewCompiler()
		workflowData := &WorkflowData{DisplayName: "Test"}
		envVars := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(workflowData, "test-workflow")
		_, hasHeadSHA := envVars["GH_AW_HEAD_SHA"]
		assert.False(t, hasHeadSHA, "GH_AW_HEAD_SHA should not be set when no on: field")
	})
}
