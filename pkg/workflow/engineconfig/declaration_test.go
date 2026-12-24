//go:build !integration

package engineconfig

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model/engine"
	"github.com/stretchr/testify/assert"
)

func TestEngineArgsFieldExtraction(t *testing.T) {
	t.Run("Engine args field extraction with []any", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":   "copilot",
				"args": []any{"--add-dir", "/"},
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.ID != "copilot" {
			t.Errorf("Expected ID 'copilot', got %s", config.ID)
		}
		if len(config.Args) != 2 {
			t.Errorf("Expected 2 args, got %d", len(config.Args))
		}
		if config.Args[0] != "--add-dir" || config.Args[1] != "/" {
			t.Errorf("Expected [--add-dir /], got %v", config.Args)
		}
	})

	t.Run("Engine args field extraction with []string", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":   "copilot",
				"args": []string{"--verbose", "--debug"},
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if len(config.Args) != 2 {
			t.Errorf("Expected 2 args, got %d", len(config.Args))
		}
		if config.Args[0] != "--verbose" || config.Args[1] != "--debug" {
			t.Errorf("Expected [--verbose --debug], got %v", config.Args)
		}
	})

	t.Run("Engine without args field", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id": "copilot",
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.Args != nil {
			t.Errorf("Expected Args to be nil, got %v", config.Args)
		}
	})

	t.Run("Engine args field with single argument", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":   "copilot",
				"args": []any{"--custom-flag"},
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if len(config.Args) != 1 {
			t.Errorf("Expected 1 arg, got %d", len(config.Args))
		}
		if config.Args[0] != "--custom-flag" {
			t.Errorf("Expected [--custom-flag], got %v", config.Args)
		}
	})

	t.Run("Engine args with complex arguments", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":   "copilot",
				"args": []any{"--add-dir", "/workspace", "--log-level", "debug"},
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if len(config.Args) != 4 {
			t.Errorf("Expected 4 args, got %d", len(config.Args))
		}
		expected := []string{"--add-dir", "/workspace", "--log-level", "debug"}
		for i, arg := range expected {
			if config.Args[i] != arg {
				t.Errorf("Expected Args[%d] to be %s, got %s", i, arg, config.Args[i])
			}
		}
	})
}

func TestEnginePermissionModeFieldExtraction(t *testing.T) {
	t.Run("extracts engine permission-mode", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":              "claude",
				"permission-mode": "auto",
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.PermissionMode != "auto" {
			t.Errorf("Expected permission mode auto, got %q", config.PermissionMode)
		}
	})

	t.Run("permission-mode omitted keeps empty default", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id": "claude",
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.PermissionMode != "" {
			t.Errorf("Expected empty permission mode, got %q", config.PermissionMode)
		}
	})
}

func TestEngineContextWindowFieldExtraction(t *testing.T) {
	t.Run("extracts engine context-window", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":             "pi",
				"context-window": 1000000,
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.ContextWindow != 1000000 {
			t.Errorf("Expected context window 1000000, got %d", config.ContextWindow)
		}
	})

	t.Run("extracts inline engine context-window", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"runtime":        map[string]any{"id": "pi"},
				"context-window": 1000000,
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if !config.IsInlineDefinition {
			t.Fatal("Expected inline engine definition")
		}
		if config.ContextWindow != 1000000 {
			t.Errorf("Expected context window 1000000, got %d", config.ContextWindow)
		}
	})

	t.Run("context-window omitted keeps zero default", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id": "pi",
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.ContextWindow != 0 {
			t.Errorf("Expected zero context window, got %d", config.ContextWindow)
		}
	})
}

func TestEngineExtensionsFieldExtraction(t *testing.T) {
	t.Run("Extensions field extraction with []any", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":         "pi",
				"extensions": []any{"@pi/web-search", "@pi/file-browser"},
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if len(config.Extensions) != 2 {
			t.Errorf("Expected 2 extensions, got %d", len(config.Extensions))
		}
		if config.Extensions[0] != "@pi/web-search" || config.Extensions[1] != "@pi/file-browser" {
			t.Errorf("Expected [@pi/web-search @pi/file-browser], got %v", config.Extensions)
		}
	})

	t.Run("Extensions field extraction with []string", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":         "pi",
				"extensions": []string{"@pi/web-search", "@pi/file-browser"},
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if len(config.Extensions) != 2 {
			t.Errorf("Expected 2 extensions, got %d", len(config.Extensions))
		}
		if config.Extensions[0] != "@pi/web-search" || config.Extensions[1] != "@pi/file-browser" {
			t.Errorf("Expected [@pi/web-search @pi/file-browser], got %v", config.Extensions)
		}
	})

	t.Run("Extensions field not present", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id": "pi",
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.Extensions != nil {
			t.Errorf("Expected Extensions to be nil, got %v", config.Extensions)
		}
	})

	t.Run("Extensions field with unexpected type is ignored", func(t *testing.T) {
		frontmatter := map[string]any{
			"engine": map[string]any{
				"id":         "pi",
				"extensions": "not-an-array",
			},
		}

		config := Read(frontmatter).Config
		if config == nil {
			t.Fatal("Expected config to be non-nil")
		}
		if config.Extensions != nil {
			t.Errorf("Expected Extensions to be nil for unexpected type, got %v", config.Extensions)
		}
	})
}

// TestEngineVersionTypeHandling tests that engine.version correctly handles
// numeric types (int, float) and string types as specified in the schema.
// This is a regression test to prevent type handling inconsistencies.
func TestEngineVersionTypeHandling(t *testing.T) {
	tests := []struct {
		name            string
		frontmatter     map[string]any
		expectedVersion string
	}{
		{
			name: "string version",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": "beta",
				},
			},
			expectedVersion: "beta",
		},
		{
			name: "integer version",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": 20,
				},
			},
			expectedVersion: "20",
		},
		{
			name: "float version",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": 3.11,
				},
			},
			expectedVersion: "3.11",
		},
		{
			name: "int64 version",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": int64(142),
				},
			},
			expectedVersion: "142",
		},
		{
			name: "uint64 version",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": uint64(999),
				},
			},
			expectedVersion: "999",
		},
		{
			name: "version with semantic versioning",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": "v1.2.3",
				},
			},
			expectedVersion: "v1.2.3",
		},
		{
			name: "version with build metadata",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"version": "1.0.0-beta.1+build.123",
				},
			},
			expectedVersion: "1.0.0-beta.1+build.123",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := Read(tt.frontmatter).Config

			if config == nil {
				t.Fatal("Expected config to be non-nil")
			}

			if config.Version != tt.expectedVersion {
				t.Errorf("Expected version %q, got %q", tt.expectedVersion, config.Version)
			}
		})
	}
}

// TestEngineVersionNotProvided tests that when no version is provided,
// the Version field remains empty (default behavior).
func TestEngineVersionNotProvided(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter map[string]any
	}{
		{
			name: "engine without version field",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "copilot",
				},
			},
		},
		{
			name: "engine as string (backward compatibility)",
			frontmatter: map[string]any{
				"engine": "copilot",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := Read(tt.frontmatter).Config

			if config == nil {
				t.Fatal("Expected config to be non-nil")
			}

			if config.Version != "" {
				t.Errorf("Expected empty version, got %q", config.Version)
			}
		})
	}
}

// TestEngineVersionWithOtherFields tests that version works correctly
// alongside other engine configuration fields.
func TestEngineVersionWithOtherFields(t *testing.T) {
	frontmatter := map[string]any{
		"engine": map[string]any{
			"id":      "copilot",
			"version": "0.0.369",
			"model":   "gpt-4",
			"env": map[string]any{
				"DEBUG": "true",
			},
		},
	}

	decl := Read(frontmatter)
	config, model := decl.Config, decl.Model

	if config == nil {
		t.Fatal("Expected config to be non-nil")
	}

	if config.ID != "copilot" {
		t.Errorf("Expected ID 'copilot', got %q", config.ID)
	}

	if config.Version != "0.0.369" {
		t.Errorf("Expected version '0.0.369', got %q", config.Version)
	}

	if model != "gpt-4" {
		t.Errorf("Expected model 'gpt-4', got %q", model)
	}

	if len(config.Env) != 1 {
		t.Errorf("Expected 1 env var, got %d", len(config.Env))
	}

	if config.Env["DEBUG"] != "true" {
		t.Errorf("Expected DEBUG='true', got %q", config.Env["DEBUG"])
	}
}

// TestEngineCommandField tests that the command field is correctly extracted
func TestEngineCommandField(t *testing.T) {
	tests := []struct {
		name            string
		frontmatter     map[string]any
		expectedCommand string
	}{
		{
			name: "command field provided",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "copilot",
					"command": "/usr/local/bin/custom-copilot",
				},
			},
			expectedCommand: "/usr/local/bin/custom-copilot",
		},
		{
			name: "command field not provided",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "copilot",
				},
			},
			expectedCommand: "",
		},
		{
			name: "command with relative path",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "claude",
					"command": "./bin/claude-cli",
				},
			},
			expectedCommand: "./bin/claude-cli",
		},
		{
			name: "command with environment variable",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":      "codex",
					"command": "$HOME/.local/bin/codex",
				},
			},
			expectedCommand: "$HOME/.local/bin/codex",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := Read(tt.frontmatter).Config

			if config == nil {
				t.Fatal("Expected config to be non-nil")
			}

			if config.Command != tt.expectedCommand {
				t.Errorf("Expected command %q, got %q", tt.expectedCommand, config.Command)
			}
		})
	}
}

// TestAPITargetExtraction tests that the api-target configuration is correctly
// extracted from frontmatter for custom API endpoints (GHEC, GHES, or custom AI endpoints).
func TestAPITargetExtraction(t *testing.T) {
	tests := []struct {
		name              string
		frontmatter       map[string]any
		expectedAPITarget string
	}{
		{
			name: "GHEC api-target",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":         "copilot",
					"api-target": "api.acme.ghe.com",
				},
			},
			expectedAPITarget: "api.acme.ghe.com",
		},
		{
			name: "GHES api-target",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":         "copilot",
					"api-target": "api.enterprise.githubcopilot.com",
				},
			},
			expectedAPITarget: "api.enterprise.githubcopilot.com",
		},
		{
			name: "custom api-target",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":         "codex",
					"api-target": "api.custom.endpoint.com",
				},
			},
			expectedAPITarget: "api.custom.endpoint.com",
		},
		{
			name: "no api-target",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "copilot",
				},
			},
			expectedAPITarget: "",
		},
		{
			name: "empty api-target",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":         "copilot",
					"api-target": "",
				},
			},
			expectedAPITarget: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := Read(tt.frontmatter).Config

			if config == nil {
				t.Fatal("Expected config to be non-nil")
			}

			if config.APITarget != tt.expectedAPITarget {
				t.Errorf("Expected api-target %q, got %q", tt.expectedAPITarget, config.APITarget)
			}
		})
	}
}

func TestExtractEngineConcurrencyField(t *testing.T) {
	tests := []struct {
		name                string
		frontmatter         map[string]any
		expectedConcurrency engine.JobConcurrency
		description         string
	}{
		{
			name: "Simple string concurrency (just group name)",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id":          "claude",
					"concurrency": "custom-group-${{ github.ref }}",
				},
			},
			expectedConcurrency: engine.JobConcurrency{Group: "custom-group-${{ github.ref }}"},
			description:         "String concurrency should be converted to proper YAML format",
		},
		{
			name: "Object format concurrency with group only",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "claude",
					"concurrency": map[string]any{
						"group": "custom-group",
					},
				},
			},
			expectedConcurrency: engine.JobConcurrency{Group: "custom-group"},
			description:         "Object with group only should generate proper YAML",
		},
		{
			name: "Object format concurrency with group and cancel-in-progress",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "claude",
					"concurrency": map[string]any{
						"group":              "custom-group",
						"cancel-in-progress": true,
					},
				},
			},
			expectedConcurrency: engine.JobConcurrency{Group: "custom-group", Cancel: new(true)},
			description:         "Object with cancel-in-progress should include it in YAML",
		},
		{
			name: "Object format concurrency with cancel-in-progress false",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "claude",
					"concurrency": map[string]any{
						"group":              "custom-group",
						"cancel-in-progress": false,
					},
				},
			},
			expectedConcurrency: engine.JobConcurrency{Group: "custom-group"},
			description:         "Object with cancel-in-progress false should not include it",
		},
		{
			name: "Object format concurrency with queue max",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "claude",
					"concurrency": map[string]any{
						"group": "custom-group",
						"queue": "max",
					},
				},
			},
			expectedConcurrency: engine.JobConcurrency{Group: "custom-group", Queue: "max"},
			description:         "Object with queue should include queue setting in YAML",
		},
		{
			name: "Object format concurrency with cancel-in-progress and queue",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "claude",
					"concurrency": map[string]any{
						"group":              "custom-group",
						"cancel-in-progress": true,
						"queue":              "single",
					},
				},
			},
			expectedConcurrency: engine.JobConcurrency{Group: "custom-group", Cancel: new(true), Queue: "single"},
			description:         "Object with cancel-in-progress and queue should include both",
		},
		{
			name: "No concurrency field",
			frontmatter: map[string]any{
				"engine": map[string]any{
					"id": "claude",
				},
			},
			expectedConcurrency: engine.JobConcurrency{},
			description:         "Missing concurrency field should return empty string",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := Read(tt.frontmatter).Config

			if config == nil {
				t.Fatalf("Expected config to be non-nil")
			}

			assert.Equal(t, tt.expectedConcurrency, config.Concurrency, tt.description)
		})
	}
}
