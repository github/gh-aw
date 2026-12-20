//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

func TestParseUpdateEntityBoolField(t *testing.T) {
	tests := []struct {
		name      string
		configMap map[string]any
		fieldName string
		mode      FieldParsingMode
		wantNil   bool
		wantValue bool // Only checked if wantNil is false
	}{
		// FieldParsingKeyExistence mode tests
		{
			name:      "key existence mode: key present with nil value",
			configMap: map[string]any{"title": nil},
			fieldName: "title",
			mode:      FieldParsingKeyExistence,
			wantNil:   false, // Should return non-nil pointer
			wantValue: false, // Default bool value
		},
		{
			name:      "key existence mode: key present with empty value",
			configMap: map[string]any{"title": ""},
			fieldName: "title",
			mode:      FieldParsingKeyExistence,
			wantNil:   false,
			wantValue: false,
		},
		{
			name:      "key existence mode: key not present",
			configMap: map[string]any{"other": true},
			fieldName: "title",
			mode:      FieldParsingKeyExistence,
			wantNil:   true,
		},
		{
			name:      "key existence mode: nil config map",
			configMap: nil,
			fieldName: "title",
			mode:      FieldParsingKeyExistence,
			wantNil:   true,
		},
		{
			name:      "key existence mode: empty config map",
			configMap: map[string]any{},
			fieldName: "title",
			mode:      FieldParsingKeyExistence,
			wantNil:   true,
		},

		// FieldParsingBoolValue mode tests
		{
			name:      "bool value mode: true value",
			configMap: map[string]any{"title": true},
			fieldName: "title",
			mode:      FieldParsingBoolValue,
			wantNil:   false,
			wantValue: true,
		},
		{
			name:      "bool value mode: false value",
			configMap: map[string]any{"title": false},
			fieldName: "title",
			mode:      FieldParsingBoolValue,
			wantNil:   false,
			wantValue: false,
		},
		{
			name:      "bool value mode: nil value (not a bool)",
			configMap: map[string]any{"title": nil},
			fieldName: "title",
			mode:      FieldParsingBoolValue,
			wantNil:   false, // Nil values are treated as true (explicit enablement)
			wantValue: true,  // Defaults to true for backward compatibility
		},
		{
			name:      "bool value mode: string value (not a bool)",
			configMap: map[string]any{"title": "true"},
			fieldName: "title",
			mode:      FieldParsingBoolValue,
			wantNil:   true,
		},
		{
			name:      "bool value mode: key not present",
			configMap: map[string]any{"other": true},
			fieldName: "title",
			mode:      FieldParsingBoolValue,
			wantNil:   true,
		},
		{
			name:      "bool value mode: nil config map",
			configMap: nil,
			fieldName: "title",
			mode:      FieldParsingBoolValue,
			wantNil:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseUpdateEntityBoolField(tt.configMap, tt.fieldName, tt.mode)

			if tt.wantNil {
				if result != nil {
					t.Errorf("Expected nil result, got %v", result)
				}
			} else {
				if result == nil {
					t.Errorf("Expected non-nil result, got nil")
				} else if *result != tt.wantValue {
					t.Errorf("Expected value %v, got %v", tt.wantValue, *result)
				}
			}
		})
	}
}

func TestParseUpdateEntityBoolFieldFieldNames(t *testing.T) {
	// Test that different field names work correctly
	configMap := map[string]any{
		"title":  nil,
		"body":   nil,
		"status": nil,
		"labels": nil,
	}

	fieldNames := []string{"title", "body", "status", "labels"}
	for _, fieldName := range fieldNames {
		t.Run(fieldName, func(t *testing.T) {
			result := parseUpdateEntityBoolField(configMap, fieldName, FieldParsingKeyExistence)
			if result == nil {
				t.Errorf("Expected non-nil result for field %s", fieldName)
			}
		})
	}
}

func TestParseUpdateEntityConfigWithFields(t *testing.T) {
	tests := []struct {
		name         string
		outputMap    map[string]any
		opts         UpdateEntityParseOptions
		wantNil      bool
		validateFunc func(*testing.T, *model.UpdateEntityConfig)
	}{
		{
			name: "basic config with no fields",
			outputMap: map[string]any{
				"update-test": map[string]any{
					"max": 2,
				},
			},
			opts: UpdateEntityParseOptions{
				EntityType: UpdateEntityIssue,
				ConfigKey:  "update-test",
				Logger:     logger.New("test"),
				Fields:     nil,
			},
			wantNil: false,
			validateFunc: func(t *testing.T, cfg *model.UpdateEntityConfig) {
				if TemplatableIntValue(cfg.Max) != 2 {
					t.Errorf("Expected max=2, got %v", cfg.Max)
				}
			},
		},
		{
			name: "config with bool fields using key existence mode",
			outputMap: map[string]any{
				"update-test": map[string]any{
					"max":   3,
					"title": nil,
					"body":  nil,
				},
			},
			opts: func() UpdateEntityParseOptions {
				var title, body *bool
				return UpdateEntityParseOptions{
					EntityType: UpdateEntityIssue,
					ConfigKey:  "update-test",
					Logger:     logger.New("test"),
					Fields: []UpdateEntityFieldSpec{
						{Name: "title", Mode: FieldParsingKeyExistence, Dest: &title},
						{Name: "body", Mode: FieldParsingKeyExistence, Dest: &body},
					},
				}
			}(),
			wantNil: false,
			validateFunc: func(t *testing.T, cfg *model.UpdateEntityConfig) {
				if TemplatableIntValue(cfg.Max) != 3 {
					t.Errorf("Expected max=3, got %v", cfg.Max)
				}
			},
		},
		{
			name: "config with custom parser",
			outputMap: map[string]any{
				"update-test": map[string]any{
					"max":    1,
					"custom": "value",
				},
			},
			opts: UpdateEntityParseOptions{
				EntityType: UpdateEntityIssue,
				ConfigKey:  "update-test",
				Logger:     logger.New("test"),
				Fields:     nil,
				CustomParser: func(cm map[string]any) {
					// Custom parser just demonstrates it runs
					_ = cm
				},
			},
			wantNil: false,
			validateFunc: func(t *testing.T, cfg *model.UpdateEntityConfig) {
				if TemplatableIntValue(cfg.Max) != 1 {
					t.Errorf("Expected max=1, got %v", cfg.Max)
				}
			},
		},
		{
			name: "missing config key returns nil",
			outputMap: map[string]any{
				"other-key": map[string]any{},
			},
			opts: UpdateEntityParseOptions{
				EntityType: UpdateEntityIssue,
				ConfigKey:  "update-test",
				Logger:     logger.New("test"),
				Fields:     nil,
			},
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			result, _ := new(safeOutputDecoder).parseUpdateEntityConfigWithFields(tt.outputMap, tt.opts)

			if tt.wantNil {
				if result != nil {
					t.Errorf("Expected nil result, got %v", result)
				}
			} else {
				if result == nil {
					t.Errorf("Expected non-nil result, got nil")
				} else if tt.validateFunc != nil {
					tt.validateFunc(t, result)
				}
			}
		})
	}
}

// TestParseUpdateEntityConfigTyped tests the generic wrapper function
func TestParseUpdateEntityConfigTyped(t *testing.T) {
	tests := []struct {
		name         string
		outputMap    map[string]any
		entityType   UpdateEntityType
		configKey    string
		wantNil      bool
		validateFunc func(*testing.T, *model.UpdateIssuesConfig) // Using UpdateIssuesConfig for simplicity
	}{
		{
			name: "basic config with fields",
			outputMap: map[string]any{
				"update-issue": map[string]any{
					"max":    2,
					"title":  nil,
					"body":   nil,
					"status": nil,
				},
			},
			entityType: UpdateEntityIssue,
			configKey:  "update-issue",
			wantNil:    false,
			validateFunc: func(t *testing.T, cfg *model.UpdateIssuesConfig) {
				if TemplatableIntValue(cfg.Max) != 2 {
					t.Errorf("Expected max=2, got %v", cfg.Max)
				}
				if cfg.Title == nil {
					t.Error("Expected title to be non-nil")
				}
				if cfg.Body == nil {
					t.Error("Expected body to be non-nil")
				}
				if cfg.Status == nil {
					t.Error("Expected status to be non-nil")
				}
			},
		},
		{
			name: "config with target",
			outputMap: map[string]any{
				"update-issue": map[string]any{
					"target": "123",
					"title":  nil,
				},
			},
			entityType: UpdateEntityIssue,
			configKey:  "update-issue",
			wantNil:    false,
			validateFunc: func(t *testing.T, cfg *model.UpdateIssuesConfig) {
				if cfg.Target != "123" {
					t.Errorf("Expected target='123', got '%s'", cfg.Target)
				}
				if cfg.Title == nil {
					t.Error("Expected title to be non-nil")
				}
			},
		},
		{
			name: "missing config key returns nil",
			outputMap: map[string]any{
				"other-key": map[string]any{},
			},
			entityType: UpdateEntityIssue,
			configKey:  "update-issue",
			wantNil:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			result := parseUpdateEntityConfigTyped(new(safeOutputDecoder), tt.outputMap,
				tt.entityType, tt.configKey, logger.New("test"),
				func(cfg *model.UpdateIssuesConfig) []UpdateEntityFieldSpec {
					return []UpdateEntityFieldSpec{
						{Name: "status", Mode: FieldParsingKeyExistence, Dest: &cfg.Status},
						{Name: "title", Mode: FieldParsingKeyExistence, Dest: &cfg.Title},
						{Name: "body", Mode: FieldParsingKeyExistence, Dest: &cfg.Body},
					}
				}, nil)

			if tt.wantNil {
				if result != nil {
					t.Errorf("Expected nil result, got %v", result)
				}
			} else {
				if result == nil {
					t.Errorf("Expected non-nil result, got nil")
				} else if tt.validateFunc != nil {
					tt.validateFunc(t, result)
				}
			}
		})
	}
}

// TestParseUpdateEntityConfigTypedWithCustomParser tests custom parser support
func TestParseUpdateEntityConfigTypedWithCustomParser(t *testing.T) {
	outputMap := map[string]any{
		"update-discussion": map[string]any{
			"title":          nil,
			"labels":         nil,
			"allowed-labels": []any{"bug", "enhancement"},
		},
	}

	result := parseUpdateEntityConfigTyped(new(safeOutputDecoder), outputMap,
		UpdateEntityDiscussion, "update-discussion", logger.New("test"),
		func(cfg *model.UpdateDiscussionsConfig) []UpdateEntityFieldSpec {
			return []UpdateEntityFieldSpec{
				{Name: "title", Mode: FieldParsingKeyExistence, Dest: &cfg.Title},
				{Name: "labels", Mode: FieldParsingKeyExistence, Dest: &cfg.Labels},
			}
		},
		func(cm map[string]any, cfg *model.UpdateDiscussionsConfig) {
			cfg.AllowedLabels = ParseStringArrayFromConfig(cm, "allowed-labels", nil)
		})

	if result == nil {
		t.Fatal("Expected non-nil result")
	}

	if result.Title == nil {
		t.Error("Expected title to be non-nil")
	}

	if result.Labels == nil {
		t.Error("Expected labels to be non-nil")
	}

	expectedLabels := []string{"bug", "enhancement"}
	if len(result.AllowedLabels) != len(expectedLabels) {
		t.Fatalf("Expected %d allowed labels, got %d", len(expectedLabels), len(result.AllowedLabels))
	}

	for i, expected := range expectedLabels {
		if result.AllowedLabels[i] != expected {
			t.Errorf("Expected allowed label[%d]='%s', got '%s'", i, expected, result.AllowedLabels[i])
		}
	}
}

// TestParseUpdateEntityConfigTypedBaseConfigAssignment verifies that the embedded
// UpdateEntityConfig (max, target, target-repo) is populated for every entity type.
func TestParseUpdateEntityConfigTypedBaseConfigAssignment(t *testing.T) {
	// A fresh map is built per entity because footer pre-processing rewrites the value in place.
	entityConfig := func() map[string]any {
		return map[string]any{
			"max":         3,
			"target":      "*",
			"target-repo": "owner/repo",
			"footer":      false,
		}
	}

	tests := []struct {
		name string
		base func() (*model.UpdateEntityConfig, *string)
	}{
		{
			name: "update-issue",
			base: func() (*model.UpdateEntityConfig, *string) {
				cfg := new(safeOutputDecoder).parseUpdateIssuesConfig(map[string]any{"update-issue": entityConfig()})
				if cfg == nil {
					return nil, nil
				}
				return &cfg.UpdateEntityConfig, cfg.Footer
			},
		},
		{
			name: "update-discussion",
			base: func() (*model.UpdateEntityConfig, *string) {
				cfg := new(safeOutputDecoder).parseUpdateDiscussionsConfig(map[string]any{"update-discussion": entityConfig()})
				if cfg == nil {
					return nil, nil
				}
				return &cfg.UpdateEntityConfig, cfg.Footer
			},
		},
		{
			name: "update-pull-request",
			base: func() (*model.UpdateEntityConfig, *string) {
				cfg := new(safeOutputDecoder).parseUpdatePullRequestsConfig(map[string]any{"update-pull-request": entityConfig()})
				if cfg == nil {
					return nil, nil
				}
				return &cfg.UpdateEntityConfig, cfg.Footer
			},
		},
		{
			name: "update-release",
			base: func() (*model.UpdateEntityConfig, *string) {
				cfg := new(safeOutputDecoder).parseUpdateReleaseConfig(map[string]any{"update-release": entityConfig()})
				if cfg == nil {
					return nil, nil
				}
				return &cfg.UpdateEntityConfig, cfg.Footer
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, footer := tt.base()
			if base == nil {
				t.Fatal("Expected non-nil config")
			}
			if TemplatableIntValue(base.Max) != 3 {
				t.Errorf("Expected max=3, got %v", base.Max)
			}
			if base.Target != "*" {
				t.Errorf("Expected target='*', got '%s'", base.Target)
			}
			if base.TargetRepoSlug != "owner/repo" {
				t.Errorf("Expected target-repo='owner/repo', got '%s'", base.TargetRepoSlug)
			}
			if footer == nil {
				t.Fatal("Expected footer to be non-nil")
			}
			if *footer != "false" {
				t.Errorf("Expected footer='false', got '%s'", *footer)
			}
		})
	}
}
