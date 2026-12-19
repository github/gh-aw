//go:build !integration

package workflow

import (
	"strings"
	"testing"

	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestCollectRequiredPermissions(t *testing.T) {
	tests := []struct {
		name     string
		toolsets []string
		readOnly bool
		expected map[PermissionScope]PermissionLevel
	}{
		{
			name:     "Context toolset requires no permissions",
			toolsets: []string{"context"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{},
		},
		{
			name:     "Repos toolset in read-write mode",
			toolsets: []string{"repos"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents: PermissionRead,
			},
		},
		{
			name:     "Repos toolset in read-only mode",
			toolsets: []string{"repos"},
			readOnly: true,
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents: PermissionRead,
			},
		},
		{
			name:     "Issues toolset in read-write mode",
			toolsets: []string{"issues"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionIssues: PermissionRead,
			},
		},
		{
			name:     "Multiple toolsets",
			toolsets: []string{"repos", "issues", "pull_requests"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionRead,
				PermissionIssues:       PermissionRead,
				PermissionPullRequests: PermissionRead,
			},
		},
		{
			name:     "Default toolsets in read-write mode",
			toolsets: DefaultGitHubToolsets,
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionRead,
				PermissionIssues:       PermissionRead,
				PermissionPullRequests: PermissionRead,
			},
		},
		{
			name:     "Actions toolset",
			toolsets: []string{"actions"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionActions: PermissionRead,
			},
		},
		{
			name:     "Code security toolset",
			toolsets: []string{"code_security"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionSecurityEvents: PermissionRead,
			},
		},
		{
			name:     "Discussions toolset",
			toolsets: []string{"discussions"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionDiscussions: PermissionRead,
			},
		},
		{
			name:     "Dependabot toolset requires security-events and vulnerability-alerts",
			toolsets: []string{"dependabot"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				PermissionSecurityEvents:      PermissionRead,
				PermissionVulnerabilityAlerts: PermissionRead,
			},
		},
		{
			name:     "Projects toolset (requires PAT - no permissions)",
			toolsets: []string{"projects"},
			readOnly: false,
			expected: map[PermissionScope]PermissionLevel{
				// No permissions required - projects require PAT, not GITHUB_TOKEN
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := collectRequiredPermissions(tt.toolsets, tt.readOnly)

			if len(result) != len(tt.expected) {
				t.Errorf("Expected %d permissions, got %d: %v", len(tt.expected), len(result), result)
				return
			}

			for scope, expectedLevel := range tt.expected {
				actualLevel, found := result[scope]
				if !found {
					t.Errorf("Expected permission %s not found in result", scope)
					continue
				}
				if actualLevel != expectedLevel {
					t.Errorf("Permission %s: expected level %s, got %s", scope, expectedLevel, actualLevel)
				}
			}
		})
	}
}

func TestValidatePermissions_MissingPermissions(t *testing.T) {
	tests := []struct {
		name               string
		permissions        *Permissions
		githubToolConfig   *GitHubToolConfig
		expectMissing      map[PermissionScope]PermissionLevel
		expectMissingCount int
		expectHasIssues    bool
	}{
		{
			name:               "No GitHub tool configured",
			permissions:        tokenperms.New(),
			githubToolConfig:   nil,
			expectMissing:      map[PermissionScope]PermissionLevel{},
			expectMissingCount: 0,
			expectHasIssues:    false,
		},
		{
			name:        "Default toolsets with no permissions",
			permissions: tokenperms.New(),
			githubToolConfig: &GitHubToolConfig{
				Toolset: GitHubToolsets{"default"},
			},
			expectMissingCount: 3, // contents, issues, pull-requests
			expectHasIssues:    true,
		},
		{
			name: "Default toolsets with all required permissions",
			permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionRead,
				PermissionIssues:       PermissionRead,
				PermissionPullRequests: PermissionRead,
			}),
			githubToolConfig: &GitHubToolConfig{
				Toolset:  GitHubToolsets{"default"},
				ReadOnly: false,
			},
			expectMissingCount: 0,
			expectHasIssues:    false,
		},
		{
			name: "Default toolsets with no permissions (missing read)",
			permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
				PermissionContents: PermissionRead,
			}),
			githubToolConfig: &GitHubToolConfig{
				Toolset:  GitHubToolsets{"default"},
				ReadOnly: false, // Only read permissions required
			},
			expectMissingCount: 2, // Missing issues: read, pull-requests: read
			expectHasIssues:    true,
		},
		{
			name: "Read-only mode with read permissions",
			permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
				PermissionContents:     PermissionRead,
				PermissionIssues:       PermissionRead,
				PermissionPullRequests: PermissionRead,
			}),
			githubToolConfig: &GitHubToolConfig{
				Toolset:  GitHubToolsets{"default"},
				ReadOnly: true,
			},
			expectMissingCount: 0,
			expectHasIssues:    false,
		},
		{
			name: "Specific toolsets with partial permissions",
			permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
				PermissionContents: PermissionRead,
			}),
			githubToolConfig: &GitHubToolConfig{
				Toolset:  GitHubToolsets{"repos", "issues"},
				ReadOnly: false,
			},
			expectMissingCount: 1, // Missing issues: read
			expectHasIssues:    true,
		},
		{
			name: "Actions toolset with read permission",
			permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
				PermissionActions: PermissionRead,
			}),
			githubToolConfig: &GitHubToolConfig{
				Toolset: GitHubToolsets{"actions"},
			},
			expectMissingCount: 0,
			expectHasIssues:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidatePermissions(tt.permissions, tt.githubToolConfig)

			if len(result.MissingPermissions) != tt.expectMissingCount {
				t.Errorf("Expected %d missing permissions, got %d: %v",
					tt.expectMissingCount, len(result.MissingPermissions), result.MissingPermissions)
			}

			if result.HasValidationIssues != tt.expectHasIssues {
				t.Errorf("Expected HasValidationIssues=%v, got %v", tt.expectHasIssues, result.HasValidationIssues)
			}

			if tt.expectMissing != nil {
				for scope, expectedLevel := range tt.expectMissing {
					actualLevel, found := result.MissingPermissions[scope]
					if !found {
						t.Errorf("Expected missing permission %s not found", scope)
						continue
					}
					if actualLevel != expectedLevel {
						t.Errorf("Missing permission %s: expected level %s, got %s", scope, expectedLevel, actualLevel)
					}
				}
			}
		})
	}
}

func TestFormatValidationMessage(t *testing.T) {
	tests := []struct {
		name              string
		result            *PermissionsValidationResult
		strict            bool
		expectContains    []string
		expectNotContains []string
	}{
		{
			name: "No validation issues",
			result: &PermissionsValidationResult{
				HasValidationIssues: false,
			},
			strict:         false,
			expectContains: []string{},
		},
		{
			name: "Missing permissions message",
			result: &PermissionsValidationResult{
				HasValidationIssues: true,
				MissingPermissions: map[PermissionScope]PermissionLevel{
					PermissionContents: PermissionWrite,
					PermissionIssues:   PermissionWrite,
				},
				MissingToolsetDetails: map[string][]PermissionScope{
					"repos":  {PermissionContents},
					"issues": {PermissionIssues},
				},
			},
			strict: false,
			expectContains: []string{
				"Missing required permissions for GitHub toolsets:",
				"contents: write (required by repos)",
				"issues: write (required by issues)",
				"Option 1: Add missing permissions to your workflow frontmatter:",
				"Option 2: Reduce the required toolsets in your workflow:",
			},
			expectNotContains: []string{
				"ERROR:",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := FormatValidationMessage(tt.result, tt.strict)

			if !tt.result.HasValidationIssues {
				if message != "" {
					t.Errorf("Expected empty message for no issues, got: %s", message)
				}
				return
			}

			for _, expected := range tt.expectContains {
				if !strings.Contains(message, expected) {
					t.Errorf("Expected message to contain %q, got:\n%s", expected, message)
				}
			}

			for _, notExpected := range tt.expectNotContains {
				if strings.Contains(message, notExpected) {
					t.Errorf("Expected message NOT to contain %q, got:\n%s", notExpected, message)
				}
			}
		})
	}
}

func TestToolsetPermissionsMapping(t *testing.T) {
	toolsetPermissionsMap := getToolsetPermissionsMap()

	// Verify that all toolsets are properly defined
	expectedToolsets := []string{
		"context", "repos", "issues", "pull_requests", "actions",
		"code_quality", "code_security", "copilot", "dependabot", "discussions",
		"gists", "labels", "notifications", "orgs", "projects",
		"secret_protection", "security_advisories", "stargazers",
		"users",
	}

	for _, toolset := range expectedToolsets {
		if _, exists := toolsetPermissionsMap[toolset]; !exists {
			t.Errorf("Toolset %q not defined in toolsetPermissionsMap", toolset)
		}
	}

	// Verify that default toolsets are valid
	for _, toolset := range DefaultGitHubToolsets {
		if _, exists := toolsetPermissionsMap[toolset]; !exists {
			t.Errorf("Default toolset %q not defined in toolsetPermissionsMap", toolset)
		}
	}
}

func TestToolsetPermissionsMapping_RestoredGitHubMCPTools(t *testing.T) {
	toolsetPermissionsMap := getToolsetPermissionsMap()

	tests := []struct {
		toolset string
		tools   []string
	}{
		{
			toolset: "issues",
			tools:   []string{"find_duplicate", "semantic_issue_similarity_search", "semantic_issues_search"},
		},
		{
			toolset: "copilot_issue_intents",
			tools:   []string{"assign_copilot_to_issue_with_intent"},
		},
		{
			toolset: "secret_protection",
			tools:   []string{"run_secret_scanning"},
		},
		{
			toolset: "security_advisories",
			tools:   []string{"check_dependency_vulnerabilities"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.toolset, func(t *testing.T) {
			permissions, exists := toolsetPermissionsMap[tt.toolset]
			if !exists {
				t.Fatalf("Toolset %q not defined in toolsetPermissionsMap", tt.toolset)
			}

			tools := make(map[string]struct{}, len(permissions.Tools))
			for _, tool := range permissions.Tools {
				tools[tool] = struct{}{}
			}

			for _, tool := range tt.tools {
				if _, ok := tools[tool]; !ok {
					t.Errorf("Expected tool %q in toolset %q", tool, tt.toolset)
				}
			}
		})
	}
}

func TestValidatePermissions_ComplexScenarios(t *testing.T) {
	tests := []struct {
		name             string
		permissions      *Permissions
		githubToolConfig *GitHubToolConfig
		expectMsg        []string
	}{
		{
			name:        "Shorthand read-all with default toolsets (sufficient in read-only mode)",
			permissions: tokenperms.NewReadAll(),
			githubToolConfig: &GitHubToolConfig{
				Toolset:  GitHubToolsets{"default"},
				ReadOnly: false,
			},
			expectMsg: []string{}, // read-all satisfies the read-only permission requirements
		},
		{
			name:        "All: read with discussions toolset (sufficient in read-only mode)",
			permissions: tokenperms.NewAllRead(),
			githubToolConfig: &GitHubToolConfig{
				Toolset:  GitHubToolsets{"discussions"},
				ReadOnly: false,
			},
			expectMsg: []string{}, // all:read satisfies discussions read requirement
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidatePermissions(tt.permissions, tt.githubToolConfig)
			message := FormatValidationMessage(result, false)

			for _, expected := range tt.expectMsg {
				if !strings.Contains(message, expected) {
					t.Errorf("Expected message to contain %q, got:\n%s", expected, message)
				}
			}
		})
	}
}
