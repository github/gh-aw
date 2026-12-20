//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
)

func TestAddCommentsConfigTargetRepo(t *testing.T) {

	tests := []struct {
		name           string
		configMap      map[string]any
		expectedTarget string
		expectedRepo   string
		shouldBeNil    bool
	}{
		{
			name: "basic target-repo configuration",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":         5,
					"target":      "*",
					"target-repo": "github/customer-feedback",
				},
			},
			expectedTarget: "*",
			expectedRepo:   "github/customer-feedback",
			shouldBeNil:    false,
		},
		{
			name: "target-repo with wildcard is allowed",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":         1,
					"target":      "*",
					"target-repo": "*",
				},
			},
			expectedTarget: "*",
			expectedRepo:   "*",
			shouldBeNil:    false, // Wildcard "*" is a valid target-repo for add-comment
		},
		{
			name: "target-repo without target field",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":         1,
					"target-repo": "owner/repo",
				},
			},
			expectedTarget: "",
			expectedRepo:   "owner/repo",
			shouldBeNil:    false,
		},
		{
			name: "no target-repo field",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":    2,
					"target": "triggering",
				},
			},
			expectedTarget: "triggering",
			expectedRepo:   "",
			shouldBeNil:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := new(safeOutputDecoder).parseCommentsConfig(tt.configMap)

			if tt.shouldBeNil {
				if config != nil {
					t.Errorf("Expected config to be nil for invalid target-repo, but got %+v", config)
				}
				return
			}

			if config == nil {
				t.Fatal("Expected valid config, but got nil")
			}

			if config.Target != tt.expectedTarget {
				t.Errorf("Expected Target = %q, got %q", tt.expectedTarget, config.Target)
			}

			if config.TargetRepoSlug != tt.expectedRepo {
				t.Errorf("Expected TargetRepoSlug = %q, got %q", tt.expectedRepo, config.TargetRepoSlug)
			}
		})
	}
}

func TestAddCommentsConfigReplaceOlderComments(t *testing.T) {

	config := new(safeOutputDecoder).parseCommentsConfig(map[string]any{
		"add-comment": map[string]any{"replace-older-comments": true},
	})
	if config == nil || config.ReplaceOlderComments == nil || *config.ReplaceOlderComments != "true" {
		t.Fatalf("expected replacement to be enabled, got %+v", config)
	}
	handler := runtimeSafeOutputBuilder("add_comment")(&model.SafeOutputsConfig{AddComments: config})
	if handler["replace_older_comments"] != true {
		t.Fatalf("expected replacement in handler config, got %v", handler["replace_older_comments"])
	}
}

func TestAddCommentsConfigHideOlderComments(t *testing.T) {

	tests := []struct {
		name                      string
		configMap                 map[string]any
		expectedHideOlderComments *string
		expectedMatch             []string
	}{
		{
			name: "hide-older-comments enabled",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":                 1,
					"hide-older-comments": true,
				},
			},
			expectedHideOlderComments: new("true"),
			expectedMatch:             nil,
		},
		{
			name: "hide-older-comments disabled",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":                 1,
					"hide-older-comments": false,
				},
			},
			expectedHideOlderComments: new("false"),
			expectedMatch:             nil,
		},
		{
			name: "hide-older-comments not specified (default nil)",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max": 1,
				},
			},
			expectedHideOlderComments: nil,
			expectedMatch:             nil,
		},
		{
			name: "hide-older-comments with other fields",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max":                 3,
					"target":              "*",
					"target-repo":         "owner/repo",
					"hide-older-comments": true,
				},
			},
			expectedHideOlderComments: new("true"),
			expectedMatch:             nil,
		},
		{
			name: "hide-older-comments object form defaults enabled and parses match list",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max": 1,
					"hide-older-comments": map[string]any{
						"match": []any{"other_workflow", "yet-another"},
					},
				},
			},
			expectedHideOlderComments: new("true"),
			expectedMatch:             []string{"other_workflow", "yet-another"},
		},
		{
			name: "hide-older-comments object form supports explicit enabled false",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"max": 1,
					"hide-older-comments": map[string]any{
						"enabled": false,
						"match":   []any{"other_workflow"},
					},
				},
			},
			expectedHideOlderComments: new("false"),
			expectedMatch:             []string{"other_workflow"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := new(safeOutputDecoder).parseCommentsConfig(tt.configMap)

			if config == nil {
				t.Fatal("Expected valid config, but got nil")
			}

			if tt.expectedHideOlderComments == nil {
				if config.HideOlderComments != nil {
					t.Errorf("Expected HideOlderComments = nil, got %v", *config.HideOlderComments)
				}
			} else {
				if config.HideOlderComments == nil {
					t.Errorf("Expected HideOlderComments = %v, got nil", *tt.expectedHideOlderComments)
				} else if *config.HideOlderComments != *tt.expectedHideOlderComments {
					t.Errorf("Expected HideOlderComments = %v, got %v", *tt.expectedHideOlderComments, *config.HideOlderComments)
				}
			}

			if tt.expectedMatch == nil {
				if len(config.HideOlderCommentsMatch) != 0 {
					t.Errorf("Expected HideOlderCommentsMatch to be empty, got %v", config.HideOlderCommentsMatch)
				}
			} else {
				if len(config.HideOlderCommentsMatch) != len(tt.expectedMatch) {
					t.Fatalf("Expected %d hide-older match values, got %d", len(tt.expectedMatch), len(config.HideOlderCommentsMatch))
				}
				for i := range tt.expectedMatch {
					if config.HideOlderCommentsMatch[i] != tt.expectedMatch[i] {
						t.Errorf("Expected HideOlderCommentsMatch[%d] = %q, got %q", i, tt.expectedMatch[i], config.HideOlderCommentsMatch[i])
					}
				}
			}
		})
	}
}

func TestAddCommentsConfigAllowedReasons(t *testing.T) {

	tests := []struct {
		name             string
		configMap        map[string]any
		expectedReasons  []string
		shouldBeNonEmpty bool
	}{
		{
			name: "allowed-reasons with multiple values",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"hide-older-comments": true,
					"allowed-reasons":     []any{"OUTDATED", "RESOLVED"},
				},
			},
			expectedReasons:  []string{"OUTDATED", "RESOLVED"},
			shouldBeNonEmpty: true,
		},
		{
			name: "allowed-reasons with single value",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"hide-older-comments": true,
					"allowed-reasons":     []any{"SPAM"},
				},
			},
			expectedReasons:  []string{"SPAM"},
			shouldBeNonEmpty: true,
		},
		{
			name: "allowed-reasons not specified",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"hide-older-comments": true,
				},
			},
			expectedReasons:  nil,
			shouldBeNonEmpty: false,
		},
		{
			name: "allowed-reasons empty array",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"hide-older-comments": true,
					"allowed-reasons":     []any{},
				},
			},
			expectedReasons:  nil,
			shouldBeNonEmpty: false,
		},
		{
			name: "allowed-reasons with all valid values",
			configMap: map[string]any{
				"add-comment": map[string]any{
					"hide-older-comments": true,
					"allowed-reasons":     []any{"SPAM", "ABUSE", "OFF_TOPIC", "OUTDATED", "RESOLVED"},
				},
			},
			expectedReasons:  []string{"SPAM", "ABUSE", "OFF_TOPIC", "OUTDATED", "RESOLVED"},
			shouldBeNonEmpty: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := new(safeOutputDecoder).parseCommentsConfig(tt.configMap)

			if config == nil {
				t.Fatal("Expected valid config, but got nil")
			}

			if tt.shouldBeNonEmpty {
				if len(config.AllowedReasons) == 0 {
					t.Errorf("Expected non-empty AllowedReasons, got empty")
				}
				if len(config.AllowedReasons) != len(tt.expectedReasons) {
					t.Errorf("Expected %d reasons, got %d", len(tt.expectedReasons), len(config.AllowedReasons))
				}
				for i, reason := range tt.expectedReasons {
					if i >= len(config.AllowedReasons) || config.AllowedReasons[i] != reason {
						t.Errorf("Expected reason[%d] = %q, got %q", i, reason, config.AllowedReasons[i])
					}
				}
			} else {
				if len(config.AllowedReasons) != 0 {
					t.Errorf("Expected empty AllowedReasons, got %v", config.AllowedReasons)
				}
			}
		})
	}
}
