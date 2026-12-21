package safeoutputs

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var safeOutputsPermissionsLog = logger.New("workflow:safe_outputs_permissions")

// oidcVaultActions is the list of known GitHub Actions that require id-token: write
// to authenticate with secret vaults or cloud providers via OIDC (OpenID Connect).
// Inclusion criteria: actions that use the GitHub OIDC token to authenticate to
// external cloud providers or secret management systems. Add new entries when
// a well-known action is identified that exchanges an OIDC JWT for cloud credentials.
var oidcVaultActions = []string{
	"aws-actions/configure-aws-credentials", // AWS OIDC / Secrets Manager
	"azure/login",                           // Azure Key Vault / OIDC
	"google-github-actions/auth",            // GCP Secret Manager / OIDC
	"hashicorp/vault-action",                // HashiCorp Vault
	"cyberark/conjur-action",                // CyberArk Conjur
}

// checkoutActions is the list of GitHub Actions that require contents: read to
// clone or fetch repository contents. When a user-provided safe-output step uses
// one of these actions, the compiled safe_outputs job must include contents: read
// so the checkout succeeds in private repositories.
var checkoutActions = []string{
	"actions/checkout",
}

// stepsRequireContentsRead returns true if any of the provided steps use an action
// that needs to read repository contents (e.g. actions/checkout).
func stepsRequireContentsRead(steps []any) bool {
	for _, step := range steps {
		stepMap, ok := step.(map[string]any)
		if !ok {
			continue
		}
		uses, ok := stepMap["uses"].(string)
		if !ok || uses == "" {
			continue
		}
		// Strip the @version suffix before matching
		actionRef, _, _ := strings.Cut(uses, "@")
		if slices.Contains(checkoutActions, actionRef) {
			return true
		}
	}
	return false
}

// StepsRequireIDToken returns true if any of the provided steps use a known
// OIDC/secret-vault action that requires the id-token: write permission.
func StepsRequireIDToken(steps []any) bool {
	for _, step := range steps {
		stepMap, ok := step.(map[string]any)
		if !ok {
			continue
		}
		uses, ok := stepMap["uses"].(string)
		if !ok || uses == "" {
			continue
		}
		// Strip the @version suffix before matching
		actionRef, _, _ := strings.Cut(uses, "@")
		if slices.Contains(oidcVaultActions, actionRef) {
			return true
		}
	}
	return false
}

// IsHandlerStaged returns true when a safe output handler is effectively staged
// (i.e., it will only emit preview output, not make API mutations). A handler is
// staged when either the global safe-outputs staged flag is true, or the
// per-handler staged flag is true. Staged handlers do not require write permissions.
func IsHandlerStaged(globalStaged bool, handlerStaged *model.TemplatableBool) bool {
	return globalStaged || TemplatableBoolIsTrue(handlerStaged)
}

// GetPushFallbackAsPullRequest returns the effective fallback-as-pull-request setting (defaults to true).
func GetPushFallbackAsPullRequest(config *model.PushToPullRequestBranchConfig) bool {
	if config == nil || config.FallbackAsPullRequest == nil {
		return true // Default
	}
	return *config.FallbackAsPullRequest
}

// ComputePermissionsForSafeOutputs computes the minimal required permissions
// based on the configured safe-outputs. This function is used by both the
// consolidated safe outputs job and the conclusion job to ensure they only
// request the permissions they actually need.
//
// This implements the principle of least privilege by only including
// permissions that are required by the configured safe outputs.
// Handlers that are staged (globally or per-handler) only receive read
// permissions needed for target lookups and filter validation before previews.
func ComputePermissionsForSafeOutputs(safeOutputs *model.SafeOutputsConfig) *permission.Permissions {
	return PermissionsForTarget(safeOutputs, false)
}

func PermissionsForTarget(safeOutputs *model.SafeOutputsConfig, excludePerHandlerApps bool) *permission.Permissions { //nolint:largefunc // Permission aggregation is clearer as one sequential pass.
	if safeOutputs == nil {
		safeOutputsPermissionsLog.Print("No safe outputs configured, returning empty permissions")
		return tokenperms.New()
	}

	permissions := tokenperms.New()
	if len(safeOutputs.ClaimAdapters) > 0 && !TemplatableBoolIsTrue(safeOutputs.Staged) {
		for _, adapter := range safeOutputs.ClaimAdapters {
			if adapter != nil && adapter.EffectType == "github_rest" && adapter.Request != nil {
				permissions.Set(permission.PermissionScope(adapter.Request.Permission), permission.PermissionWrite)
			} else if adapter != nil && adapter.EffectType == "github_graphql" && adapter.GraphQL != nil {
				permissions.Set(permission.PermissionScope(adapter.GraphQL.Permission), permission.PermissionWrite)
			} else if adapter != nil && adapter.EffectType == "git_tree" && adapter.GitTree != nil {
				permissions.Set(permission.PermissionContents, permission.PermissionWrite)
				if adapter.GitTree.PullRequest {
					permissions.Set(permission.PermissionPullRequests, permission.PermissionWrite)
				}
			} else {
				permissions.Set(permission.PermissionIssues, permission.PermissionWrite)
			}
		}
	}

	target := Job
	if excludePerHandlerApps {
		target = SharedApp
	}
	for grant := range HandlerGrants(safeOutputs, target) {
		safeOutputsPermissionsLog.Printf("Adding permissions for %s", grant.Key)
		permissions.Merge(grant.Permissions)
	}

	if safeOutputs.AddComments != nil && AddCommentTargetsEnabled(safeOutputs.AddComments) {
		// Mention resolution fetches explicit comment targets through the Issues API,
		// including when add-comment is configured for pull requests only. Add this
		// only when the selected safe-output token does not already have Issues access.
		if _, hasIssuesPermission := permissions.Get(permission.PermissionIssues); !hasIssuesPermission {
			permissions.Set(permission.PermissionIssues, permission.PermissionRead)
		}
	}

	// Route grants depend on the target and credential source, not a handler App.
	permissions.Merge(DispatchPermissions(safeOutputs, target))
	permissions.Merge(ContinuationPermissions(safeOutputs, target))
	if safeOutputs.WorkQueueApprovalReads {
		// Dispatchers read approval Issues through the own-repository dependency client.
		if level, exists := permissions.Get(permission.PermissionIssues); !exists || level == permission.PermissionNone {
			permissions.Set(permission.PermissionIssues, permission.PermissionRead)
		}
	}

	// NoOp and MissingTool don't require write permissions beyond what's already included
	// They only need to comment if add-comment is already configured

	// Handle id-token permission for OIDC/secret vault actions in user-provided steps.
	// Explicit "none" disables auto-detection; explicit "write" always adds it;
	// otherwise auto-detect from the steps list.
	if safeOutputs.IDToken != nil && *safeOutputs.IDToken == "none" {
		safeOutputsPermissionsLog.Print("id-token permission explicitly disabled (none)")
	} else if safeOutputs.IDToken != nil && *safeOutputs.IDToken == "write" {
		safeOutputsPermissionsLog.Print("id-token: write explicitly requested")
		permissions.Set(permission.PermissionIdToken, permission.PermissionWrite)
	} else if StepsRequireIDToken(safeOutputs.Steps) || SafeOutputsAuthorizationNeedsOIDC(safeOutputs) {
		safeOutputsPermissionsLog.Print("Auto-detected OIDC/vault action in steps; adding id-token: write")
		permissions.Set(permission.PermissionIdToken, permission.PermissionWrite)
	}

	// Auto-detect checkout actions in user-provided steps and add contents: read.
	// Without this, private-repository checkouts in safe-output steps would fail
	// because the safe_outputs job would not include a contents permission.
	// Only add contents: read when no contents permission is already present; a
	// handler-derived contents: write must not be downgraded to read.
	if stepsRequireContentsRead(safeOutputs.Steps) {
		if _, exists := permissions.Get(permission.PermissionContents); !exists {
			safeOutputsPermissionsLog.Print("Auto-detected checkout action in steps; adding contents: read")
			permissions.Set(permission.PermissionContents, permission.PermissionRead)
		}
	}

	// If safeOutputs is configured but no permissions were accumulated,
	// return explicit empty permissions so the compiled safe_outputs job renders
	// "permissions: {}" rather than omitting the block and inheriting workflow-level permissions.
	// This makes the security posture self-documenting in the generated YAML.
	if len(permissions.Permissions) == 0 {
		safeOutputsPermissionsLog.Print("All handlers staged; returning explicit empty permissions (permissions: {})")
		return tokenperms.NewEmpty()
	}

	safeOutputsPermissionsLog.Printf("Computed permissions with %d scopes", len(permissions.Permissions))
	return permissions
}

func AddCommentTargetsEnabled(config *model.AddCommentsConfig) bool {
	return config != nil &&
		((config.Issues == nil || *config.Issues) ||
			(config.PullRequests == nil || *config.PullRequests))
}

// SafeOutputsConfigFromKeys builds a minimal SafeOutputsConfig from a list of safe-output
// key names (e.g. "create-issue", "add-comment"). Only the fields needed for permission
// computation are populated. This is used by external callers (e.g. the interactive wizard)
// that want to call ComputePermissionsForSafeOutputs without constructing a full config.
func SafeOutputsConfigFromKeys(keys []string) *model.SafeOutputsConfig {
	config := &model.SafeOutputsConfig{}
	for _, key := range keys {
		handler, ok := getSafeOutputHandlerByKey(key)
		if !ok || handler.NewConfig == nil {
			continue
		}
		if hasSafeOutputFieldSet(config, handler.StructField) {
			continue
		}
		if !setSafeOutputField(config, handler.StructField, handler.NewConfig()) {
			safeOutputsPermissionsLog.Printf(
				"Warning: failed to set safe-output field %q for key %q from descriptor constructor",
				handler.StructField,
				key,
			)
		}
	}
	return config
}
