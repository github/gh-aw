package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var createPRLog = logger.New("workflow:create_pull_request")

var createPRStringOrArrayFields = []string{"reviewers", "team-reviewers", "assignees"}
var createPRExpressionArrayFields = []string{"labels", "allowed-repos", "allowed-base-branches", "allowed-branches"}

// getFallbackAsIssue returns the effective fallback-as-issue setting (defaults to true).
func getFallbackAsIssue(config *CreatePullRequestsConfig) bool {
	if config == nil || config.FallbackAsIssue == nil {
		return true // Default
	}
	return *config.FallbackAsIssue
}

// isCloseOlderPullRequestsEnabled returns true when close-older-pull-requests is
// configured and not explicitly set to false ("false" or "0"). Any other non-empty
// value, including GitHub Actions expressions like "${{ ... }}", is treated as enabled.
// Used for compile-time permission calculation.
func isCloseOlderPullRequestsEnabled(config *CreatePullRequestsConfig) bool {
	if config == nil || config.Enabled == nil {
		return false
	}
	v := *config.Enabled
	return v != "" && v != "false" && v != "0"
}

// isStackedPullRequestsEnabled returns the effective `stacked` setting (defaults to true).
// Instances without stacked pull request support (e.g. GitHub Enterprise Server) turn the feature
// off with `stacked: false`.
func isStackedPullRequestsEnabled(config *CreatePullRequestsConfig) bool {
	if config == nil || config.Stacked == nil {
		return true
	}
	return *config.Stacked
}

func validateSteeringIssue(data *WorkflowData) error {
	if data == nil || data.SafeOutputs == nil || !data.SafeOutputs.Steer {
		return nil
	}

	if isTemplatableStagedExpression(data.SafeOutputs.Staged) {
		return errors.New("safe-outputs.steer cannot be combined with an expression-valued staged option")
	}
	if isSteeringIssueStaged(data) {
		return nil
	}
	if data.SafeOutputs.FailureIssueRepo != "" {
		return errors.New("safe-outputs.steer cannot be combined with safe-outputs.failure-issue-repo because the steering issue is reused for failure reporting")
	}
	return nil
}

func validateSteeringIssuePermissions(data *WorkflowData, permissions *Permissions) error {
	if !isSteeringIssueEnabled(data) {
		return nil
	}
	if permissions == nil {
		return errors.New("safe-outputs.steer requires issues: read, which is required to read steering issue comments")
	}
	level, ok := permissions.Get(PermissionIssues)
	if !ok || (level != PermissionRead && level != PermissionWrite) {
		return errors.New("safe-outputs.steer requires issues: read, which is required to read steering issue comments")
	}
	return nil
}

// isTemplatableStagedExpression reports whether a staged value is a GitHub Actions
// expression that can only be resolved at runtime.
func isTemplatableStagedExpression(value *TemplatableBool) bool {
	return value != nil && conditions.IsExpression(value.String())
}

type CreatePullRequestReviewConfig = model.CreatePullRequestReviewConfig

type CreatePullRequestsConfig = model.CreatePullRequestsConfig

// parseCreatePullRequestsConfig handles only create-pull-request (singular) configuration.
//
//nolint:funlen // Large config parser keeps all create-pull-request validation in one place for clarity.
func (c *safeOutputDecoder) parseCreatePullRequestsConfig(outputMap map[string]any) *CreatePullRequestsConfig {
	// Check for singular form only
	if _, exists := outputMap["create-pull-request"]; !exists {
		createPRLog.Print("No create-pull-request configuration found")
		return nil
	}

	var protectedFilesExclude []string
	config := parseCreateEntityConfig(
		outputMap,
		"create-pull-request",
		CreateParseOptions{
			BoolFields:    []string{"draft", "allow-empty", "footer", "auto-close-issue", "close-older-pull-requests"},
			IntFields:     []string{"max"},
			HandleExpires: true,
		},
		createPRLog,
		func(err error) *CreatePullRequestsConfig {
			createPRLog.Printf("Failed to unmarshal config: %v", err)
			// For backward compatibility, handle nil/empty config
			return &CreatePullRequestsConfig{}
		},
		func(configData map[string]any) bool {
			coerceStringOrArrayFields(configData, createPRStringOrArrayFields, createPRLog)

			// Pre-process protected-files: supports string enum OR object form {policy, exclude}.
			// Object form is preprocessed to extract the policy (stored back as string) and
			// the exclude list (stored in a local variable and assigned to the config after unmarshaling).
			protectedFilesExclude = preprocessProtectedFilesField(configData, createPRLog)

			// Validate protected-files string enum after object-form preprocessing.
			validateStringEnumField(configData, "protected-files", []string{"blocked", "allowed", "fallback-to-issue", "request_review", "request-review"}, createPRLog)
			if value, ok := configData["protected-files"].(string); ok {
				configData["protected-files"] = normaliseProtectedFilesPolicy(value)
			}

			// Pre-process patch-format: valid values are "bundle" (default) and "am".
			validateStringEnumField(configData, "patch-format", []string{"am", "bundle"}, createPRLog)

			if val, exists := configData["auto-merge"]; exists {
				switch v := val.(type) {
				case bool:
					if v {
						configData["auto-merge"] = "true"
					} else {
						configData["auto-merge"] = "false"
					}
				case string:
					if !conditions.IsExpression(v) && v != "true" && v != "false" && v != "squash" && v != "merge" && v != "rebase" {
						createPRLog.Printf("Invalid auto-merge value %q, ignoring", v)
						delete(configData, "auto-merge")
					}
				default:
					createPRLog.Printf("Invalid auto-merge value type %T, ignoring", val)
					delete(configData, "auto-merge")
				}
			}

			// Pre-process list fields that also accept a GitHub Actions expression string.
			// An expression is wrapped in a single-element []string so the []string struct field
			// can receive it after YAML unmarshaling; the handler config builder later re-emits it
			// as a JSON string for runtime evaluation.
			for _, field := range createPRExpressionArrayFields {
				if err := preprocessStringArrayFieldAsTemplatable(configData, field, createPRLog); err != nil {
					createPRLog.Printf("Invalid %s value: %v", field, err)
					return false
				}
			}

			return true
		},
		func(configData map[string]any, config *CreatePullRequestsConfig, expiresDisabled bool) {
			config.Enabled = closeOlderEnabledFromConfigData(configData, "close-older-pull-requests")

			if expiresDisabled {
				createPRLog.Print("Pull request expiration disabled")
			}

			// Log expires if configured
			if config.Expires > 0 {
				createPRLog.Printf("Pull request expiration configured: %d hours", config.Expires)
			}

			// Apply the exclude list extracted from the object-form protected-files field.
			config.ProtectedFilesExclude = protectedFilesExclude

			// Set default max if not explicitly configured (default is 1)
			if config.Max == nil {
				config.Max = defaultIntStr(1)
				createPRLog.Print("Using default max count: 1")
			} else {
				createPRLog.Printf("Pull request max count configured: %s", *config.Max)
			}

			// Parse head-github-app manually so that the app-id alias is honoured
			// (YAML unmarshal would silently ignore app-id since GitHubAppConfig only
			// declares the canonical client-id tag).
			if headAppData, exists := configData["head-github-app"]; exists {
				if headAppMap, ok := headAppData.(map[string]any); ok {
					createPRLog.Print("Parsed head-github-app from config")
					config.HeadGitHubApp = parseAppConfig(headAppMap)
				}
			}
			if reviewMap, ok := configData["review"].(map[string]any); ok {
				if config.Review == nil {
					config.Review = &CreatePullRequestReviewConfig{}
				}
				if appMap, ok := reviewMap["github-app"].(map[string]any); ok {
					config.Review.GitHubApp = parseAppConfig(appMap)
				}
			}
		},
	)
	if config == nil {
		return nil
	}

	return config
}
