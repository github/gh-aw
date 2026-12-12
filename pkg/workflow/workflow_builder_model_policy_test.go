//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMergeModelPolicyOverlays_UnionizesAllowedAndBlocked(t *testing.T) {
	imported := []map[string][]string{
		{
			"allowed": {"gpt-5", "claude-sonnet"},
			"blocked": {"gpt-5-pro"},
		},
		{
			"allowed": {"gpt-5-mini"},
			"blocked": {"claude-opus"},
		},
	}
	main := map[string][]string{
		"allowed": {"gpt-5"},
		"blocked": {"gemini-pro"},
	}

	allowed, disallowed := mergeModelPolicyOverlays(imported, main)
	assert.Equal(t, []string{"claude-sonnet", "gpt-5", "gpt-5-mini"}, allowed)
	assert.Equal(t, []string{"claude-opus", "gemini-pro", "gpt-5-pro"}, disallowed)
}

func TestMergeModelPolicyOverlays_BlockedWinsOnConflict(t *testing.T) {
	imported := []map[string][]string{
		{
			"allowed": {"gpt-5"},
			"blocked": {"gpt-5"},
		},
	}
	allowed, disallowed := mergeModelPolicyOverlays(imported, nil)
	assert.Empty(t, allowed)
	assert.Equal(t, []string{"gpt-5"}, disallowed)
}

func TestMergeModelPolicyOverlays_BlockedWildcardWinsOnConflict(t *testing.T) {
	imported := []map[string][]string{
		{
			"allowed": {"claude-opus", "claude-sonnet"},
			"blocked": {"*opus*"},
		},
	}
	allowed, disallowed := mergeModelPolicyOverlays(imported, nil)
	assert.Equal(t, []string{"claude-sonnet"}, allowed)
	assert.Equal(t, []string{"*opus*"}, disallowed)
}

func TestMergeModelPolicyOverlays_AllowedWildcardConflictsWithBlockedExact(t *testing.T) {
	imported := []map[string][]string{
		{
			"allowed": {"*opus*"},
			"blocked": {"claude-opus"},
		},
	}
	allowed, disallowed := mergeModelPolicyOverlays(imported, nil)
	assert.Empty(t, allowed)
	assert.Equal(t, []string{"claude-opus"}, disallowed)
}

func TestExtractMainModelPolicyOverlay_UsesParsedFrontmatter(t *testing.T) {
	toolsResult := &toolsProcessingResult{
		parsedFrontmatter: &FrontmatterConfig{
			ModelPolicyAllowed: []string{"gpt-5"},
			ModelPolicyBlocked: []string{"gpt-5-pro"},
		},
	}

	policy := extractMainModelPolicyOverlay(toolsResult)
	require.NotNil(t, policy)
	assert.Equal(t, []string{"gpt-5"}, policy["allowed"])
	assert.Equal(t, []string{"gpt-5-pro"}, policy["blocked"])
}

func TestExtractMainModelPolicyOverlay_EmptyReturnsNil(t *testing.T) {
	toolsResult := &toolsProcessingResult{
		parsedFrontmatter: &FrontmatterConfig{},
	}

	assert.Nil(t, extractMainModelPolicyOverlay(toolsResult))
}

func TestExtractMainModelCostsOverlay_ExtractsNilWhenModelCostsHasOnlyPolicyKeys(t *testing.T) {
	toolsResult := &toolsProcessingResult{
		parsedFrontmatter: &FrontmatterConfig{
			ModelCosts: map[string]any{
				"allowed": []any{"gpt-5"},
			},
		},
	}

	costs := extractMainModelCostsOverlay(toolsResult)
	assert.Nil(t, costs)
}

func TestExtractMainModelCostsOverlay_ExtractsOnlyProvidersAndExcludesPolicyKeys(t *testing.T) {
	toolsResult := &toolsProcessingResult{
		parsedFrontmatter: &FrontmatterConfig{
			ModelCosts: map[string]any{
				"allowed": []any{"gpt-5"},
				"providers": map[string]any{
					"openai": map[string]any{
						"models": map[string]any{
							"gpt-5": map[string]any{
								"cost": map[string]any{"input": "1e-6"},
							},
						},
					},
				},
			},
		},
	}

	costs := extractMainModelCostsOverlay(toolsResult)
	require.NotNil(t, costs)
	assert.Contains(t, costs, "providers")
	assert.NotContains(t, costs, "allowed")
}
