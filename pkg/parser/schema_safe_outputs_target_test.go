//go:build !integration

package parser

import (
	"strings"
	"testing"
)

func TestMainWorkflowSchema_TestedCandidate(t *testing.T) {
	image := "ghcr.io/example/test@sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name  string
		value any
		valid bool
	}{
		{"literal policy", map[string]any{"image": image, "command": []any{"/bin/sh", "-c", "make test"}}, true},
		{"boolean", true, false},
		{"mutable image", map[string]any{"image": "example/test:latest", "command": []any{"test"}}, false},
		{"no command", map[string]any{"image": image}, false},
		{"empty command", map[string]any{"image": image, "command": []any{}}, false},
		{"expression", map[string]any{"image": image, "command": []any{"/bin/sh", "-c", "test ${{ inputs.value }}"}}, false},
		{"agent evidence", map[string]any{"image": image, "command": []any{"test"}, "evidence": "pass"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := map[string]any{"on": "push", "safe-outputs": map[string]any{
				"create-pull-request": map[string]any{"tested-candidate": tc.value},
			}}
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(config, "tested-candidate.md")
			if (err == nil) != tc.valid {
				t.Fatalf("schema validity = %v, want %v: %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestMainWorkflowSchema_PullRequestInitialCommit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		valid bool
	}{
		{"default", nil, true},
		{"graphql", "graphql", true},
		{"rest", "rest", true},
		{"invalid", "git", false},
		{"uppercase", "REST", false},
		{"empty", "", false},
		{"boolean", true, false},
		{"expression", "${{ inputs.initial_commit }}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := map[string]any{}
			if tc.value != nil {
				options["initial-commit"] = tc.value
			}
			frontmatter := map[string]any{
				"on": "push",
				"safe-outputs": map[string]any{
					"create-pull-request": options,
				},
			}
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "initial-commit.md")
			if (err == nil) != tc.valid {
				t.Fatalf("schema validity = %v, want %v: %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestMainWorkflowSchema_RequireAgentSuccess(t *testing.T) {
	t.Parallel()
	keys, err := GetSafeOutputTypeKeys()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if key == "require-agent-success" {
			t.Fatal("require-agent-success must not be classified as an output operation")
		}
	}
	for _, tc := range []struct {
		name  string
		value any
		valid bool
	}{
		{"enabled", true, true},
		{"disabled", false, true},
		{"string", "true", false},
		{"expression", "${{ inputs.publish }}", false},
		{"number", 1, false},
		{"null", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frontmatter := map[string]any{
				"on": "push",
				"safe-outputs": map[string]any{
					"require-agent-success": tc.value,
					"add-comment":           nil,
				},
			}
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/require-agent-success.md")
			if (err == nil) != tc.valid {
				t.Fatalf("schema validity = %v, want %v: %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestMainWorkflowSchema_CreateIssueOptOut(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		value any
		valid bool
	}{
		{"disabled", false, true},
		{"null", nil, true},
		{"empty", map[string]any{}, true},
		{"configured", map[string]any{"max": 1}, true},
		{"true", true, false},
		{"string", "false", false},
		{"zero-max", map[string]any{"max": 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frontmatter := map[string]any{
				"on": "push",
				"safe-outputs": map[string]any{
					"create-issue": tc.value,
				},
			}
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/create-issue-opt-out.md")
			if (err == nil) != tc.valid {
				t.Fatalf("schema validity = %v, want %v: %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestMainWorkflowSchema_AllowFullHistoryFetch(t *testing.T) {
	t.Parallel()
	for _, handler := range []string{"create-pull-request", "push-to-pull-request-branch"} {
		for _, tc := range []struct {
			name  string
			value any
			valid bool
		}{
			{"enabled", true, true},
			{"disabled", false, true},
			{"string", "true", false},
			{"expression", "${{ inputs.allow-history }}", false},
		} {
			t.Run(handler+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				frontmatter := map[string]any{
					"on":     "push",
					"engine": "copilot",
					"safe-outputs": map[string]any{
						handler: map[string]any{"allow-full-history-fetch": tc.value},
					},
				}
				err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/history-fetch-test.md")
				if (err == nil) != tc.valid {
					t.Fatalf("schema validity = %v, want %v: %v", err == nil, tc.valid, err)
				}
			})
		}
	}
	t.Run("reject-global-option", func(t *testing.T) {
		t.Parallel()
		frontmatter := map[string]any{
			"on":     "push",
			"engine": "copilot",
			"safe-outputs": map[string]any{
				"create-pull-request":      map[string]any{},
				"allow-full-history-fetch": true,
			},
		}
		if err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/history-fetch-test.md"); err == nil {
			t.Fatal("expected global history-fetch option to fail schema validation")
		}
	})
}

func TestMainWorkflowSchema_AllowMergedBaseBaseline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		value any
		valid bool
	}{
		{"enabled", true, true},
		{"disabled", false, true},
		{"string", "true", false},
		{"expression", "${{ inputs.allow-merged-base-baseline }}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frontmatter := map[string]any{
				"on":     "push",
				"engine": "copilot",
				"safe-outputs": map[string]any{
					"push-to-pull-request-branch": map[string]any{"allow-merged-base-baseline": tc.value},
				},
			}
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/merged-base-baseline-test.md")
			if (err == nil) != tc.valid {
				t.Fatalf("schema validity = %v, want %v: %v", err == nil, tc.valid, err)
			}
		})
	}
	t.Run("handler-scoped", func(t *testing.T) {
		t.Parallel()
		frontmatter := map[string]any{
			"on":     "push",
			"engine": "copilot",
			"safe-outputs": map[string]any{
				"create-pull-request": map[string]any{"allow-merged-base-baseline": true},
			},
		}
		if err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/merged-base-baseline-test.md"); err == nil {
			t.Fatal("expected merged-base baseline option on create-pull-request to fail schema validation")
		}
	})
}

func TestMainWorkflowSchema_SafeOutputConfigCoverage(t *testing.T) {
	t.Parallel()

	frontmatter := map[string]any{
		"on":     "push",
		"engine": "copilot",
		"safe-outputs": map[string]any{
			"add-comment": map[string]any{
				"allows-comment-ids":        []any{"IC_kwDOABCD123456"},
				"hide-older-comments-match": []any{"workflow-id"},
			},
			"assign-milestone": map[string]any{
				"auto_create": true,
			},
			"create-issue": map[string]any{
				"require-temporary-id": true,
			},
			"create-pull-request": map[string]any{
				"require-temporary-id": true,
			},
			"push-to-pull-request-branch": map[string]any{
				"base-branch": "main",
			},
			"threat-detection": map[string]any{
				"engine-config": "copilot",
				"environment":   "production",
				"model":         "gpt-5",
			},
		},
	}

	if err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/safe-output-config-coverage-test.md"); err != nil {
		t.Fatalf("expected safe-output configuration fields to pass schema validation, got: %v", err)
	}
}

func TestMainWorkflowSchema_UpdatePullRequestSupportsReplaceIsland(t *testing.T) {
	t.Parallel()

	frontmatter := map[string]any{
		"on":     "push",
		"engine": "copilot",
		"safe-outputs": map[string]any{
			"update-pull-request": map[string]any{
				"operation": "replace-island",
			},
		},
	}

	if err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/update-pull-request-replace-island-test.md"); err != nil {
		t.Fatalf("expected update-pull-request replace-island operation to pass schema validation, got: %v", err)
	}
}

func TestMainWorkflowSchema_SafeOutputsRejectsCommentMemory(t *testing.T) {
	t.Parallel()

	frontmatter := map[string]any{
		"on":     "push",
		"engine": "copilot",
		"safe-outputs": map[string]any{
			"comment-memory": map[string]any{
				"footer": true,
			},
		},
	}

	if err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/safe-output-comment-memory-test.md"); err == nil {
		t.Fatal("expected safe-outputs.comment-memory to fail schema validation")
	}
}

// TestMainWorkflowSchema_SafeOutputsTargetProperties validates that safe output
// types which support target/target-repo/allowed-repos in the Go code also accept
// those properties in the JSON schema. This is a regression test for cases where
// the Go code supports these fields but the schema was missing them, causing
// "Unknown properties" validation errors at compile time.
func TestMainWorkflowSchema_SafeOutputsTargetProperties(t *testing.T) {
	t.Parallel()

	baseFrontmatter := func(safeOutputs map[string]any) map[string]any {
		return map[string]any{
			"on":           map[string]any{"issues": map[string]any{"types": []any{"opened"}}},
			"engine":       "copilot",
			"safe-outputs": safeOutputs,
		}
	}

	// Safe output types that should accept target, target-repo, and allowed-repos
	// properties in the JSON schema.
	tests := []struct {
		name        string
		safeOutputs map[string]any
	}{
		{
			name: "resolve-pull-request-review-thread with target and target-repo",
			safeOutputs: map[string]any{
				"resolve-pull-request-review-thread": map[string]any{
					"max":           10,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "submit-pull-request-review with target and target-repo",
			safeOutputs: map[string]any{
				"submit-pull-request-review": map[string]any{
					"max":           1,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "add-comment with target",
			safeOutputs: map[string]any{
				"add-comment": map[string]any{
					"max":    5,
					"target": "*",
				},
			},
		},
		{
			name: "update-issue with target and target-repo",
			safeOutputs: map[string]any{
				"update-issue": map[string]any{
					"body":          nil,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "update-pull-request with target and target-repo",
			safeOutputs: map[string]any{
				"update-pull-request": map[string]any{
					"body":          true,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "update-discussion with target and target-repo",
			safeOutputs: map[string]any{
				"update-discussion": map[string]any{
					"body":          nil,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "close-issue with target and target-repo",
			safeOutputs: map[string]any{
				"close-issue": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "close-pull-request with target and target-repo",
			safeOutputs: map[string]any{
				"close-pull-request": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "close-discussion with target and target-repo",
			safeOutputs: map[string]any{
				"close-discussion": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "add-labels with target and target-repo",
			safeOutputs: map[string]any{
				"add-labels": map[string]any{
					"allowed":       []any{"bug", "feature"},
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "remove-labels with target and target-repo",
			safeOutputs: map[string]any{
				"remove-labels": map[string]any{
					"allowed":       []any{"bug", "feature"},
					"issues":        true,
					"pull-requests": false,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "assign-to-user with target and target-repo",
			safeOutputs: map[string]any{
				"assign-to-user": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "unassign-from-user with target and target-repo",
			safeOutputs: map[string]any{
				"unassign-from-user": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "assign-to-agent with target and target-repo",
			safeOutputs: map[string]any{
				"assign-to-agent": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "assign-milestone with target and target-repo",
			safeOutputs: map[string]any{
				"assign-milestone": map[string]any{
					"allowed":       []any{"v1.0", "v2.0"},
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "set-issue-type with target and target-repo",
			safeOutputs: map[string]any{
				"set-issue-type": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "set-issue-field with target and target-repo",
			safeOutputs: map[string]any{
				"set-issue-field": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "add-reviewer with target and target-repo",
			safeOutputs: map[string]any{
				"add-reviewer": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "hide-comment with target and target-repo",
			safeOutputs: map[string]any{
				"hide-comment": map[string]any{
					"max":           5,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "link-sub-issue with target and target-repo",
			safeOutputs: map[string]any{
				"link-sub-issue": map[string]any{
					"max":           5,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "reply-to-pull-request-review-comment with target and target-repo",
			safeOutputs: map[string]any{
				"reply-to-pull-request-review-comment": map[string]any{
					"max":           10,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "mark-pull-request-as-ready-for-review with target and target-repo",
			safeOutputs: map[string]any{
				"mark-pull-request-as-ready-for-review": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "create-pull-request-review-comment with target and target-repo",
			safeOutputs: map[string]any{
				"create-pull-request-review-comment": map[string]any{
					"max":           10,
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "merge-pull-request with target, target-repo, and samples",
			safeOutputs: map[string]any{
				"merge-pull-request": map[string]any{
					"allowed-base-branches": []any{"agent-work/*"},
					"target":                "*",
					"target-repo":           "github/github",
					"allowed-repos":         []any{"github/docs"},
					"samples": []any{
						map[string]any{
							"merge_method": "squash",
						},
					},
				},
			},
		},
		{
			name: "dispatch-workflow with target-repo, allowed-repos, and allowed-refs",
			safeOutputs: map[string]any{
				"dispatch-workflow": map[string]any{
					"workflows":     []any{"worker"},
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
					"allowed-refs":  []any{"refs/heads/release/*"},
				},
			},
		},
		{
			name: "push-to-pull-request-branch with target and target-repo",
			safeOutputs: map[string]any{
				"push-to-pull-request-branch": map[string]any{
					"target":        "*",
					"target-repo":   "github/github",
					"allowed-repos": []any{"github/docs"},
				},
			},
		},
		{
			name: "create-check-run with target",
			safeOutputs: map[string]any{
				"create-check-run": map[string]any{
					"name":   "Test Check",
					"target": "*",
				},
			},
		},
		{
			name: "issue-intent toggle accepted for close and assignment tools",
			safeOutputs: map[string]any{
				"close-issue": map[string]any{
					"issue-intent": false,
				},
				"assign-to-user": map[string]any{
					"issue-intent": false,
				},
				"assign-to-agent": map[string]any{
					"issue-intent": false,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			frontmatter := baseFrontmatter(tt.safeOutputs)
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/safe-outputs-target-schema-test.md")
			if err != nil {
				t.Fatalf("expected safe output config to pass schema validation, got: %v", err)
			}
		})
	}
}

// TestMainWorkflowSchema_SafeOutputsRejectsUnknownProperties verifies that the schema
// correctly rejects unknown properties in safe output configurations (the additionalProperties: false
// constraint is working).
func TestMainWorkflowSchema_SafeOutputsRejectsUnknownProperties(t *testing.T) {
	t.Parallel()

	baseFrontmatter := func(safeOutputs map[string]any) map[string]any {
		return map[string]any{
			"on":           map[string]any{"issues": map[string]any{"types": []any{"opened"}}},
			"engine":       "copilot",
			"safe-outputs": safeOutputs,
		}
	}

	tests := []struct {
		name        string
		safeOutputs map[string]any
		errContains string
	}{
		{
			name: "resolve-pull-request-review-thread rejects unknown property",
			safeOutputs: map[string]any{
				"resolve-pull-request-review-thread": map[string]any{
					"max":           10,
					"unknown-field": "value",
				},
			},
			errContains: "unknown-field",
		},
		{
			name: "assign-milestone rejects unknown property",
			safeOutputs: map[string]any{
				"assign-milestone": map[string]any{
					"bogus-property": true,
				},
			},
			errContains: "bogus-property",
		},
		{
			name: "hide-comment rejects unknown property",
			safeOutputs: map[string]any{
				"hide-comment": map[string]any{
					"invalid-key": "value",
				},
			},
			errContains: "invalid-key",
		},
		{
			name: "link-sub-issue rejects unknown property",
			safeOutputs: map[string]any{
				"link-sub-issue": map[string]any{
					"not-a-field": 42,
				},
			},
			errContains: "not-a-field",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			frontmatter := baseFrontmatter(tt.safeOutputs)
			err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "/tmp/gh-aw/safe-outputs-reject-test.md")
			if err == nil {
				t.Fatal("expected schema validation to reject unknown properties, but it passed")
			}
			if tt.errContains != "" {
				errStr := err.Error()
				if !contains(errStr, tt.errContains) {
					t.Errorf("expected error to contain %q, got: %v", tt.errContains, err)
				}
			}
		})
	}
}
