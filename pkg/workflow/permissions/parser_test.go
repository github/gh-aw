//go:build !integration

package permissions

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPermissionsParser_HasContentsReadAccess(t *testing.T) {
	tests := []struct {
		name        string
		permissions string
		expected    bool
	}{
		{
			name:        "shorthand read-all grants contents access",
			permissions: "permissions: read-all",
			expected:    true,
		},
		{
			name:        "shorthand write-all grants contents access",
			permissions: "permissions: write-all",
			expected:    true,
		},
		{
			name:        "invalid shorthand read does not grant contents access",
			permissions: "permissions: read",
			expected:    false, // "read" is no longer a valid shorthand
		},
		{
			name:        "invalid shorthand write does not grant contents access",
			permissions: "permissions: write",
			expected:    false, // "write" is no longer a valid shorthand
		},
		{
			name:        "shorthand none denies contents access",
			permissions: "permissions: none",
			expected:    false,
		},
		{
			name: "explicit contents read grants access",
			permissions: `permissions:
  contents: read
  issues: write`,
			expected: true,
		},
		{
			name: "explicit contents write grants access",
			permissions: `permissions:
  contents: write
  issues: read`,
			expected: true,
		},
		{
			name: "no contents permission denies access",
			permissions: `permissions:
  issues: write
  pull-requests: read`,
			expected: false,
		},
		{
			name: "explicit contents none denies access",
			permissions: `permissions:
  contents: none
  issues: write`,
			expected: false,
		},
		{
			name:        "empty permissions denies access",
			permissions: "",
			expected:    false,
		},
		{
			name:        "just permissions label denies access",
			permissions: "permissions:",
			expected:    false,
		},
		// Additional extensive edge case tests
		{
			name:        "whitespace only permissions denies access",
			permissions: "permissions:   \n  \t",
			expected:    false,
		},
		{
			name: "permissions with extra whitespace",
			permissions: `permissions:  
  contents:   read  
  issues: write`,
			expected: true,
		},
		{
			name:        "invalid shorthand permission denies access",
			permissions: "permissions: invalid-permission",
			expected:    false,
		},
		{
			name: "mixed case contents permission",
			permissions: `permissions:
  CONTENTS: read`,
			expected: false, // YAML is case-sensitive
		},
		{
			name: "contents with mixed case value",
			permissions: `permissions:
  contents: READ`,
			expected: false, // Values are case-sensitive
		},
		{
			name: "permissions with numeric contents value",
			permissions: `permissions:
  contents: 123`,
			expected: false,
		},
		{
			name: "permissions with boolean contents value",
			permissions: `permissions:
  contents: true`,
			expected: false,
		},
		{
			name: "deeply nested permissions structure",
			permissions: `permissions:
  security:
    contents: read
  contents: write`,
			expected: true, // Should parse the top-level contents
		},
		{
			name: "permissions with comments",
			permissions: `permissions:
  contents: read  # This grants read access
  issues: write`,
			expected: true,
		},
		{
			name: "permissions with array syntax",
			permissions: `permissions:
  contents: [read, write]`,
			expected: false, // Array values not supported
		},
		{
			name: "permissions with quoted values",
			permissions: `permissions:
  contents: "read"
  issues: write`,
			expected: true,
		},
		{
			name: "permissions with single quotes",
			permissions: `permissions:
  contents: 'write'
  issues: read`,
			expected: true,
		},
		{
			name: "malformed YAML permissions",
			permissions: `permissions:
  contents: read
    issues: write`, // Bad indentation
			expected: false,
		},
		{
			name: "permissions without colon separator",
			permissions: `permissions
  contents read`,
			expected: false,
		},
		{
			name:        "extremely long permission value",
			permissions: "permissions: " + strings.Repeat("a", 1000),
			expected:    false,
		},
		{
			name: "special characters in permission values",
			permissions: `permissions:
  contents: read@#$%
  issues: write`,
			expected: false,
		},
		{
			name: "unicode characters in permissions",
			permissions: `permissions:
  contents: 读取
  issues: write`,
			expected: false,
		},
		{
			name: "null value for contents",
			permissions: `permissions:
  contents: null
  issues: write`,
			expected: false,
		},
		{
			name: "empty string for contents",
			permissions: `permissions:
  contents: ""
  issues: write`,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParser(tt.permissions)
			result := parser.HasContentsReadAccess()
			if result != tt.expected {
				t.Errorf("HasContentsReadAccess() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestPermissionsParser_ContentsIsNone(t *testing.T) {
	tests := []struct {
		name        string
		permissions string
		expected    bool
	}{
		{
			name:        "shorthand none reports contents is none",
			permissions: "permissions: none",
			expected:    true,
		},
		{
			name:        "shorthand read-all does not report contents is none",
			permissions: "permissions: read-all",
			expected:    false,
		},
		{
			name: "explicit contents: none reports contents is none",
			permissions: `permissions:
  contents: none
  issues: write`,
			expected: true,
		},
		{
			name: "explicit contents: read does not report contents is none",
			permissions: `permissions:
  contents: read`,
			expected: false,
		},
		{
			name: "no contents permission does not report contents is none",
			permissions: `permissions:
  issues: write`,
			expected: false,
		},
		{
			name:        "empty permissions does not report contents is none",
			permissions: "",
			expected:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParser(tt.permissions)
			result := parser.ContentsIsNone()
			if result != tt.expected {
				t.Errorf("ContentsIsNone() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestNewPermissionsParserFromValue_ContentsIsNone(t *testing.T) {
	tests := []struct {
		name        string
		permissions any
		expected    bool
	}{
		{
			name:        "raw string shorthand none",
			permissions: "none",
			expected:    true,
		},
		{
			name:        "raw map with contents: none",
			permissions: map[string]any{"contents": "none", "issues": "write"},
			expected:    true,
		},
		{
			name:        "raw map with contents: read",
			permissions: map[string]any{"contents": "read"},
			expected:    false,
		},
		{
			name:        "nil permissions",
			permissions: nil,
			expected:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParserFromValue(tt.permissions)
			result := parser.ContentsIsNone()
			if result != tt.expected {
				t.Errorf("ContentsIsNone() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestPermissionsParser_Parse(t *testing.T) {
	tests := []struct {
		name          string
		permissions   string
		expectedMap   map[string]string
		expectedShort bool
		expectedValue string
	}{
		{
			name:          "shorthand read-all",
			permissions:   "permissions: read-all",
			expectedMap:   map[string]string{},
			expectedShort: true,
			expectedValue: "read-all",
		},
		{
			name: "explicit map permissions",
			permissions: `permissions:
  contents: read
  issues: write`,
			expectedMap: map[string]string{
				"contents": "read",
				"issues":   "write",
			},
			expectedShort: false,
			expectedValue: "",
		},
		{
			name: "multiline without permissions prefix",
			permissions: `contents: read
issues: write
pull-requests: read`,
			expectedMap: map[string]string{
				"contents":      "read",
				"issues":        "write",
				"pull-requests": "read",
			},
			expectedShort: false,
			expectedValue: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParser(tt.permissions)

			if parser.isShorthand != tt.expectedShort {
				t.Errorf("isShorthand = %v, expected %v", parser.isShorthand, tt.expectedShort)
			}

			if parser.shorthandValue != tt.expectedValue {
				t.Errorf("shorthandValue = %v, expected %v", parser.shorthandValue, tt.expectedValue)
			}

			if !tt.expectedShort {
				for key, expectedValue := range tt.expectedMap {
					if actualValue, exists := parser.parsedPerms[key]; !exists || actualValue != expectedValue {
						t.Errorf("parsedPerms[%s] = %v, expected %v", key, actualValue, expectedValue)
					}
				}
			}
		})
	}
}

func TestPermissionsParser_AllRead(t *testing.T) {
	tests := []struct {
		name        string
		permissions string
		expected    bool
		scope       string
		level       string
	}{
		{
			name: "all: read grants contents read access",
			permissions: `permissions:
  all: read
  contents: write`,
			expected: true,
			scope:    "contents",
			level:    "read",
		},
		{
			name: "all: read grants contents write access when overridden",
			permissions: `permissions:
  all: read
  contents: write`,
			expected: true,
			scope:    "contents",
			level:    "write",
		},
		{
			name: "all: read grants issues read access",
			permissions: `permissions:
  all: read
  contents: write`,
			expected: true,
			scope:    "issues",
			level:    "read",
		},
		{
			name: "all: read denies issues write access by default",
			permissions: `permissions:
  all: read`,
			expected: false,
			scope:    "issues",
			level:    "write",
		},
		{
			name: "all: read with explicit write override",
			permissions: `permissions:
  all: read
  issues: write`,
			expected: true,
			scope:    "issues",
			level:    "write",
		},
		{
			name: "all: write is not allowed - should fail parsing",
			permissions: `permissions:
  all: write`,
			expected: false,
			scope:    "contents",
			level:    "read",
		},
		{
			name: "all: read with none is not allowed - should fail parsing",
			permissions: `permissions:
  all: read
  contents: none`,
			expected: false,
			scope:    "contents",
			level:    "read",
		},
		{
			name: "all: read grants id-token write access when overridden",
			permissions: `permissions:
  all: read
  id-token: write`,
			expected: true,
			scope:    "id-token",
			level:    "write",
		},
		{
			name: "all: read does not grant id-token read access (not supported)",
			permissions: `permissions:
  all: read`,
			expected: false,
			scope:    "id-token",
			level:    "read",
		},
		{
			name: "all: read denies id-token write access by default (not included in expansion)",
			permissions: `permissions:
  all: read`,
			expected: false,
			scope:    "id-token",
			level:    "write",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParser(tt.permissions)
			result := parser.IsAllowed(tt.scope, tt.level)
			if result != tt.expected {
				t.Errorf("IsAllowed(%s, %s) = %v, want %v", tt.scope, tt.level, result, tt.expected)
			}
		})
	}
}

func TestPermissionsParser_ToPermissions(t *testing.T) {
	tests := []struct {
		name        string
		input       any
		wantYAML    string
		contains    []string
		notContains []string
	}{
		{
			name:     "shorthand read-all",
			input:    "read-all",
			wantYAML: "permissions: read-all",
		},
		{
			name:     "shorthand write-all",
			input:    "write-all",
			wantYAML: "permissions: write-all",
		},
		{
			name: "all: read without overrides",
			input: map[string]any{
				"all": "read",
			},
			contains: []string{
				"permissions:",
				"      actions: read",
				"      contents: read",
				"      issues: read",
			},
			notContains: []string{
				"      id-token: read", // id-token doesn't support read
			},
		},
		{
			name: "all: read with contents: write override",
			input: map[string]any{
				"all":      "read",
				"contents": "write",
			},
			contains: []string{
				"permissions:",
				"      actions: read",
				"      contents: write", // Override
				"      issues: read",
			},
			notContains: []string{
				"      contents: read",
			},
		},
		{
			name: "all: read with id-token: write override",
			input: map[string]any{
				"all":      "read",
				"id-token": "write",
			},
			contains: []string{
				"permissions:",
				"      actions: read",
				"      contents: read",
				"      id-token: write", // Explicitly set
			},
			notContains: []string{
				"      id-token: read",
			},
		},
		{
			name: "explicit permissions without all",
			input: map[string]any{
				"contents": "read",
				"issues":   "write",
			},
			wantYAML: "permissions:\n      contents: read\n      issues: write",
		},
		{
			name: "all: write is not allowed",
			input: map[string]any{
				"all": "write",
			},
			wantYAML: "",
		},
		{
			name: "all: read with none is not allowed",
			input: map[string]any{
				"all":      "read",
				"contents": "none",
			},
			wantYAML: "",
		},
		{
			name:     "explicit empty map preserves deny-all",
			input:    map[string]any{},
			wantYAML: "permissions: {}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParserFromValue(tt.input)
			permissions := parser.ToPermissions()
			yaml := permissions.RenderToYAML()

			if tt.wantYAML != "" && yaml != tt.wantYAML {
				t.Errorf("ToPermissions().RenderToYAML() = %q, want %q", yaml, tt.wantYAML)
			}

			for _, expected := range tt.contains {
				if !strings.Contains(yaml, expected) {
					t.Errorf("ToPermissions().RenderToYAML() should contain %q, but got:\n%s", expected, yaml)
				}
			}

			for _, notExpected := range tt.notContains {
				if strings.Contains(yaml, notExpected) {
					t.Errorf("ToPermissions().RenderToYAML() should NOT contain %q, but got:\n%s", notExpected, yaml)
				}
			}
		})
	}
}

func TestActivationHooksPermissionsConversion(t *testing.T) {
	assert.Nil(t, FromActivationHooks(nil))

	empty := FromActivationHooks(&activationhooks.Permissions{ExplicitEmpty: true})
	require.NotNil(t, empty)
	assert.Contains(t, empty.RenderToYAML(), "permissions: {}")

	readAll := FromActivationHooks(&activationhooks.Permissions{Shorthand: "read-all"})
	require.NotNil(t, readAll)
	level, ok := readAll.Get(permission.PermissionIssues)
	assert.True(t, ok)
	assert.Equal(t, permission.PermissionRead, level)

	allReadOverride := FromActivationHooks(&activationhooks.Permissions{
		All:    "read",
		Scopes: map[string]string{"issues": "write"},
	})
	require.NotNil(t, allReadOverride)
	level, ok = allReadOverride.Get(permission.PermissionIssues)
	assert.True(t, ok)
	assert.Equal(t, permission.PermissionWrite, level)
	prLevel, ok := allReadOverride.Get(permission.PermissionPullRequests)
	assert.True(t, ok)
	assert.Equal(t, permission.PermissionRead, prLevel)
}
