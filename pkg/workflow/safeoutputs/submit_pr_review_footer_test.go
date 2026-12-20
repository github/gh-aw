//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetEffectiveFooterString(t *testing.T) {
	t.Run("returns local footer when set", func(t *testing.T) {
		local := "if-body"
		result := getEffectiveFooterString(&local, nil)
		require.NotNil(t, result, "Should return local footer")
		assert.Equal(t, "if-body", *result, "Should return local footer value")
	})

	t.Run("local footer takes precedence over global", func(t *testing.T) {
		local := "none"
		globalTrue := true
		result := getEffectiveFooterString(&local, &globalTrue)
		require.NotNil(t, result, "Should return local footer")
		assert.Equal(t, "none", *result, "Local should override global")
	})

	t.Run("converts global true to always", func(t *testing.T) {
		globalTrue := true
		result := getEffectiveFooterString(nil, &globalTrue)
		require.NotNil(t, result, "Should convert global bool")
		assert.Equal(t, "always", *result, "Global true should map to always")
	})

	t.Run("converts global false to none", func(t *testing.T) {
		globalFalse := false
		result := getEffectiveFooterString(nil, &globalFalse)
		require.NotNil(t, result, "Should convert global bool")
		assert.Equal(t, "none", *result, "Global false should map to none")
	})

	t.Run("returns nil when both are nil", func(t *testing.T) {
		result := getEffectiveFooterString(nil, nil)
		assert.Nil(t, result, "Should return nil when neither is set")
	})
}

func TestSubmitPRReviewFooterConfig(t *testing.T) {
	t.Run("parses footer string values", func(t *testing.T) {
		testCases := []struct {
			name     string
			value    string
			expected string
		}{
			{name: "always", value: "always", expected: "always"},
			{name: "none", value: "none", expected: "none"},
			{name: "if-body", value: "if-body", expected: "if-body"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				outputMap := map[string]any{
					"submit-pull-request-review": map[string]any{
						"footer": tc.value,
					},
				}

				config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
				require.NotNil(t, config, "Config should be parsed")
				require.NotNil(t, config.Footer, "Footer should be set")
				assert.Equal(t, tc.expected, *config.Footer, "Footer value should match")
			})
		}
	})

	t.Run("parses footer boolean values", func(t *testing.T) {
		testCases := []struct {
			name     string
			value    bool
			expected string
		}{
			{name: "true maps to always", value: true, expected: "always"},
			{name: "false maps to none", value: false, expected: "none"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				outputMap := map[string]any{
					"submit-pull-request-review": map[string]any{
						"footer": tc.value,
					},
				}

				config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
				require.NotNil(t, config, "Config should be parsed")
				require.NotNil(t, config.Footer, "Footer value should be set")
				assert.Equal(t, tc.expected, *config.Footer, "Footer value should be mapped from boolean")
			})
		}
	})

	t.Run("ignores invalid footer values", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"footer": "invalid-value",
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Nil(t, config.Footer, "Invalid footer value should be ignored")
	})

	t.Run("footer not set when omitted", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max": 1,
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Nil(t, config.Footer, "Footer should be nil when not configured")
	})

	t.Run("parses target field", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":    1,
				"target": "42",
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Equal(t, "42", config.Target, "Target should be parsed")
	})

	t.Run("target empty when omitted", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max": 1,
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Empty(t, config.Target, "Target should be empty when not configured")
	})

	t.Run("parses target-repo field", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":         1,
				"target-repo": "consumer-org/consumer-repo",
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Equal(t, "consumer-org/consumer-repo", config.TargetRepoSlug, "TargetRepoSlug should be parsed")
	})

	t.Run("target-repo empty when omitted", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max": 1,
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Empty(t, config.TargetRepoSlug, "TargetRepoSlug should be empty when not configured")
	})

	t.Run("parses allowed-repos field", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":           1,
				"target-repo":   "consumer-org/consumer-repo",
				"allowed-repos": []any{"consumer-org/other-repo", "consumer-org/another-repo"},
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Equal(t, []string{"consumer-org/other-repo", "consumer-org/another-repo"}, config.AllowedRepos, "AllowedRepos should be parsed")
	})

	t.Run("parses allowed-events field", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":            1,
				"allowed-events": []any{"COMMENT", "REQUEST_CHANGES"},
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Equal(t, []string{"COMMENT", "REQUEST_CHANGES"}, config.AllowedEvents, "AllowedEvents should be parsed")
	})

	t.Run("parses allowed-events and normalizes to uppercase", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":            1,
				"allowed-events": []any{"comment", "approve"},
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Equal(t, []string{"COMMENT", "APPROVE"}, config.AllowedEvents, "AllowedEvents should be normalized to uppercase")
	})

	t.Run("ignores invalid values in allowed-events when mixed with valid values", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":            1,
				"allowed-events": []any{"COMMENT", "INVALID_EVENT", "APPROVE"},
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed when at least one valid event remains")
		assert.Equal(t, []string{"COMMENT", "APPROVE"}, config.AllowedEvents, "Invalid events should be ignored while valid ones remain")
	})

	t.Run("returns nil when allowed-events contains only invalid values (fail closed)", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":            1,
				"allowed-events": []any{"INVALID_EVENT", "ANOTHER_BAD_VALUE"},
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		assert.Nil(t, config, "Config should be nil when all allowed-events values are invalid (fail closed)")
	})

	t.Run("returns nil when allowed-events is not a list (fail closed)", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":            1,
				"allowed-events": "COMMENT",
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		assert.Nil(t, config, "Config should be nil when allowed-events is not a list (fail closed)")
	})

	t.Run("allowed-events empty when omitted", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max": 1,
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Empty(t, config.AllowedEvents, "AllowedEvents should be empty when not configured")
	})

	t.Run("parses supersede-older-reviews field", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":                     1,
				"supersede-older-reviews": true,
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.True(t, config.SupersedeOlderReviews, "SupersedeOlderReviews should be parsed")
	})

	t.Run("parses all three valid event types in allowed-events", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":            1,
				"allowed-events": []any{"APPROVE", "COMMENT", "REQUEST_CHANGES"},
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		assert.Equal(t, []string{"APPROVE", "COMMENT", "REQUEST_CHANGES"}, config.AllowedEvents, "All three event types should be parsed")
	})

	t.Run("returns nil for wildcard target-repo", func(t *testing.T) {
		outputMap := map[string]any{
			"submit-pull-request-review": map[string]any{
				"max":         1,
				"target-repo": "*",
			},
		}

		config := new(safeOutputDecoder).parseSubmitPullRequestReviewConfig(outputMap)
		assert.Nil(t, config, "Config should be nil for wildcard target-repo")
	})
}

func TestCreatePRReviewCommentNoFooter(t *testing.T) {
	t.Run("create-pull-request-review-comment does not have footer field", func(t *testing.T) {

		outputMap := map[string]any{
			"create-pull-request-review-comment": map[string]any{
				"side": "RIGHT",
			},
		}

		config := new(safeOutputDecoder).parsePullRequestReviewCommentsConfig(outputMap)
		require.NotNil(t, config, "Config should be parsed")
		// CreatePullRequestReviewCommentsConfig no longer has a Footer field;
		// footer control belongs on submit-pull-request-review
	})
}
