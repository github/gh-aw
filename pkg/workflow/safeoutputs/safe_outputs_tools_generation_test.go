//go:build !integration

package safeoutputs

import (
	"reflect"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepoTargetAccessorsMatchHandlerMetadata(t *testing.T) {
	for _, handler := range safeOutputHandlers {
		if handler.NewConfig == nil {
			continue
		}
		configType := reflect.TypeOf(handler.NewConfig()).Elem()
		if _, ok := configType.FieldByName("AllowedRepos"); !ok {
			continue
		}
		if _, ok := configType.FieldByName("TargetRepoSlug"); !ok {
			continue
		}

		t.Run(handler.ToolName, func(t *testing.T) {
			require.NotNil(t, handler.typed.repoTarget, "repo target handler must have an accessor")
			config := &model.SafeOutputsConfig{}
			output := reflect.ValueOf(config).Elem().FieldByName(handler.StructField)
			require.True(t, output.IsValid(), "handler struct field must exist")

			output.Set(reflect.New(output.Type().Elem()))
			output = output.Elem()
			output.FieldByName("AllowedRepos").Set(reflect.ValueOf([]string{handler.ToolName + "/allowed"}))
			output.FieldByName("TargetRepoSlug").SetString(handler.ToolName + "/target")

			targetConfig := handler.typed.repoTarget(config)
			require.NotNil(t, targetConfig)
			assert.Equal(t, []string{handler.ToolName + "/allowed"}, targetConfig.AllowedRepos)
			assert.Equal(t, handler.ToolName+"/target", targetConfig.TargetRepoSlug)
		})
	}
}

func TestParseUpdateIssuesConfigWithWildcardTargetRepo(t *testing.T) {
	outputMap := map[string]any{
		"update-issue": map[string]any{
			"target-repo": "*",
		},
	}

	result := new(safeOutputDecoder).parseUpdateIssuesConfig(outputMap)
	require.NotNil(t, result, "parseUpdateIssuesConfig should return non-nil for wildcard target-repo")
	assert.Equal(t, "*", result.TargetRepoSlug, "TargetRepoSlug should be '*'")
}

// TestPreprocessStateReasonListSlice verifies that a []any slice is converted to allowed-state-reason.
func TestPreprocessStateReasonListSlice(t *testing.T) {
	configData := map[string]any{
		"state-reason": []any{"not_planned", "duplicate"},
	}
	result := preprocessStateReasonList(configData, configData["state-reason"], nil)
	assert.True(t, result)
	assert.NotContains(t, configData, "state-reason", "state-reason key should be removed")
	assert.Equal(t, []string{"not_planned", "duplicate"}, configData["allowed-state-reason"])
}

// TestPreprocessStateReasonListStringSlice verifies that a []string slice is converted to allowed-state-reason.
func TestPreprocessStateReasonListStringSlice(t *testing.T) {
	configData := map[string]any{
		"state-reason": []string{"completed", "not_planned"},
	}
	result := preprocessStateReasonList(configData, configData["state-reason"], nil)
	assert.True(t, result)
	assert.NotContains(t, configData, "state-reason")
	assert.Equal(t, []string{"completed", "not_planned"}, configData["allowed-state-reason"])
}

// TestPreprocessStateReasonListScalarNotConverted verifies that a scalar string is not touched.
func TestPreprocessStateReasonListScalarNotConverted(t *testing.T) {
	configData := map[string]any{
		"state-reason": "not_planned",
	}
	result := preprocessStateReasonList(configData, configData["state-reason"], nil)
	assert.False(t, result)
	assert.Equal(t, "not_planned", configData["state-reason"], "scalar should remain unchanged")
	assert.NotContains(t, configData, "state-reasons")
}

// TestPreprocessStateReasonListEmptyAnySlice verifies that an empty []any leaves configData unchanged.
// An empty list must not silently escalate to unrestricted (omitted) mode.
func TestPreprocessStateReasonListEmptyAnySlice(t *testing.T) {
	configData := map[string]any{
		"state-reason": []any{},
	}
	result := preprocessStateReasonList(configData, configData["state-reason"], nil)
	assert.False(t, result, "empty []any slice should return false")
	assert.Contains(t, configData, "state-reason", "state-reason key must be preserved")
	assert.NotContains(t, configData, "allowed-state-reason")
}

// TestPreprocessStateReasonListEmptyStringSlice verifies that an empty []string leaves configData unchanged.
func TestPreprocessStateReasonListEmptyStringSlice(t *testing.T) {
	configData := map[string]any{
		"state-reason": []string{},
	}
	result := preprocessStateReasonList(configData, configData["state-reason"], nil)
	assert.False(t, result, "empty []string slice should return false")
	assert.Contains(t, configData, "state-reason", "state-reason key must be preserved")
	assert.NotContains(t, configData, "allowed-state-reason")
}

// TestPreprocessStateReasonListAllNonStringElements verifies that a []any with no string elements
// leaves configData unchanged, preventing a silent escalation to unrestricted mode.
func TestPreprocessStateReasonListAllNonStringElements(t *testing.T) {
	configData := map[string]any{
		"state-reason": []any{42, true, nil},
	}
	result := preprocessStateReasonList(configData, configData["state-reason"], nil)
	assert.False(t, result, "all-non-string []any should return false")
	assert.Contains(t, configData, "state-reason", "state-reason key must be preserved")
	assert.NotContains(t, configData, "allowed-state-reason")
}
