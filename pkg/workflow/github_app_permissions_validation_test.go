//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestValidateGitHubAppOnlyPermissions(t *testing.T) {
	tests := []struct {
		name          string
		permissions   string
		parsedTools   *ToolsConfig
		safeOutputs   *SafeOutputsConfig
		activationApp *GitHubAppConfig
		shouldError   bool
		errorContains string
	}{
		{
			name:        "no permissions - should pass",
			permissions: "",
			shouldError: false,
		},
		{
			name:        "GitHub Actions-only permissions - should pass without github-app",
			permissions: "permissions:\n  contents: read\n  issues: write",
			shouldError: false,
		},
		{
			name:          "organization-projects (App-only) without github-app - should error",
			permissions:   "permissions:\n  organization-projects: read",
			shouldError:   true,
			errorContains: "GitHub App-only permissions require a GitHub App",
		},
		{
			name:          "members permission without github-app - should error",
			permissions:   "permissions:\n  members: read",
			shouldError:   true,
			errorContains: "GitHub App-only permissions require a GitHub App",
		},
		{
			name:          "administration permission without github-app - should error",
			permissions:   "permissions:\n  administration: read",
			shouldError:   true,
			errorContains: "GitHub App-only permissions require a GitHub App",
		},
		{
			name:        "members permission with tools.github.github-app - should pass",
			permissions: "permissions:\n  members: read",
			parsedTools: &ToolsConfig{
				GitHub: &GitHubToolConfig{
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			},
			shouldError: false,
		},
		{
			name:        "members permission with safe-outputs.github-app - should pass",
			permissions: "permissions:\n  members: read",
			safeOutputs: &SafeOutputsConfig{
				GitHubApp: &GitHubAppConfig{
					AppID:      "${{ vars.APP_ID }}",
					PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
				},
			},
			shouldError: false,
		},
		{
			name:        "members permission with activation github-app - should pass",
			permissions: "permissions:\n  members: read",
			activationApp: &GitHubAppConfig{
				AppID:      "${{ vars.APP_ID }}",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
			shouldError: false,
		},
		{
			name:          "workflows permission without github-app - should error",
			permissions:   "permissions:\n  workflows: write",
			shouldError:   true,
			errorContains: "workflows",
		},
		{
			name:        "vulnerability-alerts permission without github-app - should pass (GITHUB_TOKEN scope)",
			permissions: "permissions:\n  vulnerability-alerts: read",
			shouldError: false,
		},
		{
			name:        "mixed Actions and App-only permissions with github-app - should pass",
			permissions: "permissions:\n  contents: read\n  members: read\n  administration: read",
			parsedTools: &ToolsConfig{
				GitHub: &GitHubToolConfig{
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			},
			shouldError: false,
		},
		{
			name:          "mixed Actions and App-only permissions without github-app - should error",
			permissions:   "permissions:\n  contents: read\n  members: read",
			shouldError:   true,
			errorContains: "GitHub App-only permissions require a GitHub App",
		},
		{
			name:        "read-all shorthand should NOT require a GitHub App",
			permissions: "read-all",
			shouldError: false,
		},
		{
			name:        "write-all shorthand should NOT require a GitHub App",
			permissions: "write-all",
			shouldError: false,
		},
		{
			name:        "all:read should NOT require a GitHub App",
			permissions: "permissions:\n  all: read",
			shouldError: false,
		},
		{
			name:          "organization-events with write - should error (no write on App-only scopes)",
			permissions:   "permissions:\n  organization-events: write",
			shouldError:   true,
			errorContains: "safe-outputs",
		},
		{
			name:          "organization-plan with write - should error (no write on App-only scopes)",
			permissions:   "permissions:\n  organization-plan: write",
			shouldError:   true,
			errorContains: "safe-outputs",
		},
		{
			name:          "email-addresses with write - should error (no write on App-only scopes)",
			permissions:   "permissions:\n  email-addresses: write",
			shouldError:   true,
			errorContains: "safe-outputs",
		},
		{
			name:          "codespaces-metadata with write - should error (no write on App-only scopes)",
			permissions:   "permissions:\n  codespaces-metadata: write",
			shouldError:   true,
			errorContains: "safe-outputs",
		},
		{
			name:        "organization-events with read and github-app - should pass",
			permissions: "permissions:\n  organization-events: read",
			parsedTools: &ToolsConfig{
				GitHub: &GitHubToolConfig{
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			},
			shouldError: false,
		},
		{
			name:          "administration with write - should error (no write on App-only scopes)",
			permissions:   "permissions:\n  administration: write",
			shouldError:   true,
			errorContains: "safe-outputs",
		},
		{
			name:        "members with write - should error even with github-app (no write on App-only scopes)",
			permissions: "permissions:\n  members: write",
			parsedTools: &ToolsConfig{
				GitHub: &GitHubToolConfig{
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			},
			shouldError:   true,
			errorContains: "safe-outputs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflowData := &WorkflowData{
				Permissions: tokenperms.NewParser(tt.permissions).ToPermissions(),
				Tools:       tt.parsedTools,
				SafeOutputs: tt.safeOutputs,
				Triggers:    TriggerSummary{ActivationCredentials: activationcredentials.Config{GitHubApp: tt.activationApp}},
			}

			err := validateGitHubAppOnlyPermissions(workflowData, workflowData.Permissions)

			if tt.shouldError {
				if err == nil {
					t.Errorf("Expected error but got none")
					return
				}
				if tt.errorContains != "" && !strings.Contains(err.Error(), tt.errorContains) {
					t.Errorf("Expected error to contain %q, but got: %v", tt.errorContains, err)
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error but got: %v", err)
				}
			}
		})
	}
}

func TestValidateMentionGitHubAppPermissionsReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name        string
		permissions map[string]string
		wantError   bool
	}{
		{name: "read and none are accepted", permissions: map[string]string{"members": "read", "issues": "none"}},
		{name: "write is rejected", permissions: map[string]string{"members": "write"}, wantError: true},
		{name: "unknown levels are rejected", permissions: map[string]string{"issues": "admin"}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMentionGitHubAppPermissionsReadOnly(&WorkflowData{
				SafeOutputs: &SafeOutputsConfig{Mentions: &MentionsConfig{
					GitHubApp: &GitHubAppConfig{Permissions: tc.permissions},
				}},
			})
			if tc.wantError {
				if err == nil {
					t.Fatal("expected invalid mention app permissions to fail")
				}
				if !strings.Contains(err.Error(), "safe-outputs.mentions.github-app.permissions") {
					t.Fatalf("expected mention-specific diagnostic, got: %v", err)
				}
			} else if err != nil {
				t.Fatalf("expected read-only permissions to pass: %v", err)
			}
		})
	}
}

func TestConvertPermissionsToAppTokenFields_GitHubAppOnly(t *testing.T) {
	tests := []struct {
		name           string
		permissions    *Permissions
		expectedFields map[string]string
		absentFields   []string
	}{
		{
			name: "members permission maps to permission-members",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionMembers, PermissionRead)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-members": "read",
			},
		},
		{
			name: "administration permission maps to permission-administration",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionAdministration, PermissionRead)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-administration": "read",
			},
		},
		{
			name: "workflows permission maps to permission-workflows",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionWorkflows, PermissionWrite)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-workflows": "write",
			},
		},
		{
			name: "vulnerability-alerts maps correctly",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionVulnerabilityAlerts, PermissionRead)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-vulnerability-alerts": "read",
			},
		},
		{
			name: "secret-scanning-alerts maps correctly",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionSecretScanningAlerts, PermissionRead)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-secret-scanning-alerts": "read",
			},
		},
		{
			name: "secret-scanning-alerts none is omitted",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionSecretScanningAlerts, PermissionNone)
				return p
			}(),
			absentFields: []string{
				"permission-secret-scanning-alerts",
			},
		},
		{
			name: "discussions permission IS mapped (actions/create-github-app-token reads all INPUT_PERMISSION-* env vars)",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionDiscussions, PermissionWrite)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-discussions": "write",
			},
		},
		{
			name: "models permission is NOT mapped (no GitHub App equivalent)",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionModels, PermissionRead)
				return p
			}(),
			absentFields: []string{"permission-models"},
		},
		{
			name: "id-token permission is NOT mapped (not applicable to GitHub Apps)",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionIdToken, PermissionWrite)
				return p
			}(),
			absentFields: []string{"permission-id-token"},
		},
		{
			name: "organization-packages permission maps correctly",
			permissions: func() *Permissions {
				p := tokenperms.New()
				p.Set(PermissionOrganizationPackages, PermissionRead)
				return p
			}(),
			expectedFields: map[string]string{
				"permission-organization-packages": "read",
			},
		},
		{
			name:        "read-all shorthand does NOT produce App-only permission fields",
			permissions: tokenperms.NewReadAll(),
			// App-only scopes must not appear when using shorthand
			absentFields: []string{
				"permission-members",
				"permission-administration",
				"permission-workflows",
				"permission-organization-projects",
			},
		},
		{
			name:        "write-all shorthand does NOT produce App-only permission fields",
			permissions: tokenperms.NewWriteAll(),
			absentFields: []string{
				"permission-members",
				"permission-administration",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields := convertPermissionsToAppTokenFields(tt.permissions)

			for key, expectedValue := range tt.expectedFields {
				if actualValue, exists := fields[key]; !exists {
					t.Errorf("Expected field %q to be present, but it was not. Got fields: %v", key, fields)
				} else if actualValue != expectedValue {
					t.Errorf("Expected field %q = %q, got %q", key, expectedValue, actualValue)
				}
			}

			for _, absentKey := range tt.absentFields {
				if _, exists := fields[absentKey]; exists {
					t.Errorf("Expected field %q to be absent, but it was present with value %q", absentKey, fields[absentKey])
				}
			}
		})
	}
}
