// This file provides the single, canonical code path used to derive the minimal
// GitHub App manifest requirements (permissions and webhook events) a workflow
// needs to operate. It is shared by every caller that must determine this "config"
// from a workflow's frontmatter — whether the workflow is reached directly as a
// standalone .md file or resolved from an aw.yml package manifest — so the same
// permission scopes, safe-outputs handling, and trigger normalization rules apply
// regardless of how the workflow was discovered.
package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var githubAppRequirementsLog = logger.New("workflow:github_app_requirements")

// permissionScopesWithoutAppManifestEquivalent lists Actions-only permission scopes
// that have no corresponding GitHub App manifest "default_permissions" entry and
// must never be copied into a bootstrap App manifest. id-token and attestations are
// ephemeral Actions/OIDC token claims; models and copilot-requests gate
// Actions-hosted AI features rather than API access granted to an installed App.
var permissionScopesWithoutAppManifestEquivalent = map[PermissionScope]bool{
	PermissionIdToken:         true,
	PermissionAttestations:    true,
	PermissionModels:          true,
	PermissionCopilotRequests: true,
}

// GitHubAppManifestPermissionKey converts a workflow permission scope (as used in
// GitHub Actions frontmatter, e.g. "pull-requests") to the corresponding GitHub App
// manifest "default_permissions" key (e.g. "pull_requests"). It returns false when
// the scope has no GitHub App manifest equivalent (id-token, attestations, models,
// copilot-requests) and must be omitted from the manifest.
func GitHubAppManifestPermissionKey(scope PermissionScope) (string, bool) {
	if permissionScopesWithoutAppManifestEquivalent[scope] {
		return "", false
	}
	return strings.ReplaceAll(string(scope), "-", "_"), true
}

// ComputeGitHubAppManifestPermissions derives the GitHub App manifest
// "default_permissions" map (keyed by manifest permission name, e.g.
// "pull_requests") required to operate a workflow, given its top-level frontmatter
// "permissions" value and its already parsed/merged safe-outputs configuration
// (which itself accounts for imports and per-handler apps). Standard Actions token
// scopes honor shorthand (read-all/write-all/"all: read") via Permissions.Get;
// GitHub App-only scopes (e.g. administration) are only included when explicitly
// declared, matching validateGitHubAppOnlyPermissions. Scopes with no GitHub App
// manifest equivalent, and scopes at "none", are omitted.
func ComputeGitHubAppManifestPermissions(frontmatterPermissions any, safeOutputs *SafeOutputsConfig) map[string]string {
	permissions := tokenperms.NewParserFromValue(frontmatterPermissions).ToPermissions()
	scanningUpload := safeOutputs != nil && safeOutputs.CreateCodeScanningAlerts != nil &&
		!isHandlerStaged(templatableBoolIsTrue(safeOutputs.Staged), safeOutputs.CreateCodeScanningAlerts.Staged)
	if scanningUpload && permissions.Shorthand != "" {
		if level, ok := permissions.Get(PermissionActions); ok {
			permissions.Set(PermissionActions, level)
		}
	}
	// Merge() treats an explicit permissions map (even an empty one) as authoritative
	// and clears any read-all/write-all shorthand on the receiver, so only merge when
	// the safe-outputs config actually contributes permission scopes.
	if safeOutputsPermissions := ComputePermissionsForSafeOutputs(safeOutputs); len(safeOutputsPermissions.Permissions) > 0 {
		permissions.Merge(safeOutputsPermissions)
	}
	if scanningUpload {
		permissions.Merge(tokenperms.NewSecurityEventsWriteActionsRead())
	}

	result := make(map[string]string)
	addManifestPermission := func(scope PermissionScope, level PermissionLevel, ok bool) {
		if !ok || level == "" || level == PermissionNone {
			return
		}
		key, supported := GitHubAppManifestPermissionKey(scope)
		if !supported {
			return
		}
		result[key] = string(level)
	}

	for _, scope := range tokenperms.TokenScopes() {
		level, ok := permissions.Get(scope)
		addManifestPermission(scope, level, ok)
	}
	// GitHub App-only scopes must not be derived from read-all/write-all/"all: read"
	// shorthand: only an explicit declaration in frontmatter grants them.
	for _, scope := range tokenperms.GitHubAppOnlyScopes() {
		level, ok := permissions.GetExplicit(scope)
		addManifestPermission(scope, level, ok)
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

// ComputeGitHubAppManifestWebhookPermissions derives the receiving GitHub App
// permissions required for the selected webhook events in a workflow's "on" value.
// These are separate from permissions granted to the workflow's GITHUB_TOKEN.
func ComputeGitHubAppManifestWebhookPermissions(onValue any) map[string]string {
	eventPermissions := map[string]PermissionScope{
		"projects_v2_item":    PermissionOrganizationProj,
		"code_scanning_alert": PermissionSecurityEvents,
		"dependabot_alert":    PermissionVulnerabilityAlerts,
	}

	result := make(map[string]string)
	for _, event := range NormalizeGitHubAppWebhookEvents(onValue) {
		scope, ok := eventPermissions[event]
		if !ok {
			continue
		}
		key, supported := GitHubAppManifestPermissionKey(scope)
		if supported {
			result[key] = "read"
		}
	}
	subscriptions, err := ParseWebhookSubscriptions(onValue, "manifest")
	if err != nil {
		githubAppRequirementsLog.Print("Cannot infer gateway App permissions: invalid gateway trigger declaration")
		return nil
	}
	for _, subscription := range subscriptions {
		addGatewaySubscriptionPermissions(result, subscription)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// nonWebhookOnTriggers lists workflow "on:" triggers that Actions supports but that
// are not deliverable to a GitHub App webhook subscription: they are driven by
// Actions scheduling/dispatch/composition, not by a webhook event delivered to an
// installed App.
var nonWebhookOnTriggers = map[string]bool{
	"schedule":            true,
	"workflow_dispatch":   true,
	"repository_dispatch": true,
	"workflow_call":       true,
}

// commandTriggerDefaultWebhookEvents lists the underlying GitHub webhook events a
// "command:" trigger (or its "/name" shorthand, expanded to "slash_command" by the
// compiler) listens to by default, when it does not restrict itself with an
// explicit "events:" list.
var commandTriggerDefaultWebhookEvents = []string{"issues", "issue_comment", "pull_request", "pull_request_review_comment"}

// labelCommandDefaultWebhookEvents lists the underlying GitHub webhook events a
// "label_command:" trigger listens to by default.
var labelCommandDefaultWebhookEvents = []string{"issues", "pull_request", "discussion"}

// rawOnSectionTriggerNames extracts the top-level trigger key(s) from a workflow's
// "on" frontmatter value, which may be a string, a list of strings, or a mapping of
// trigger name to trigger configuration.
func rawOnSectionTriggerNames(onValue any) []string {
	var names []string
	switch value := onValue.(type) {
	case string:
		names = append(names, value)
	case []any:
		for _, item := range value {
			if name, ok := item.(string); ok {
				names = append(names, name)
			}
		}
	case map[string]any:
		for name := range value {
			names = append(names, name)
		}
	}
	return names
}

// NormalizeGitHubAppWebhookEvents extracts the set of GitHub App webhook events that
// a workflow's "on:" frontmatter section requires. It expands gh-aw's compiler-only
// command trigger shorthands ("/name" slash command strings, "command:", and
// "label_command:") to their underlying webhook events, maps pull_request_target to
// the pull_request webhook, and excludes both non-webhook Actions triggers
// (schedule, workflow_dispatch, repository_dispatch, workflow_call) and gh-aw's
// on:-section extension keys (reaction, status-comment, github-app, bots, roles,
// etc.) that are not themselves webhook events.
func NormalizeGitHubAppWebhookEvents(onValue any) []string {
	if !exclusiveGatewayDispatchEnrollment(onValue) {
		githubAppRequirementsLog.Print("Cannot infer gateway App events: gateway-dispatch cannot be combined with other triggers")
		return nil
	}
	eventSet := map[string]struct{}{}
	addEvents := func(events []string) {
		for _, event := range events {
			eventSet[event] = struct{}{}
		}
	}

	for _, name := range rawOnSectionTriggerNames(onValue) {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if events, ok := firstClassWebhookEvents(name, onValue); ok {
			addEvents(events)
			continue
		}

		if strings.HasPrefix(name, "/") {
			// Slash command shorthand, e.g. "on: /my-bot".
			addEvents(commandTriggerDefaultWebhookEvents)
			continue
		}
		if strings.HasPrefix(name, "label-command ") {
			addEvents(labelCommandDefaultWebhookEvents)
			continue
		}

		switch name {
		case "slash_command", "command":
			addEvents(commandTriggerDefaultWebhookEvents)
			continue
		case "label_command":
			addEvents(labelCommandDefaultWebhookEvents)
			continue
		}

		if nonWebhookOnTriggers[name] || ghAwOnSectionKeys[name] {
			continue
		}
		if !isKnownGitHubEvent(name) {
			continue
		}
		if name == "pull_request_target" {
			name = "pull_request"
		}
		eventSet[name] = struct{}{}
	}

	events := make([]string, 0, len(eventSet))
	for event := range eventSet {
		events = append(events, event)
	}
	slices.Sort(events)
	return events
}

func exclusiveGatewayDispatchEnrollment(onValue any) bool {
	on, ok := onValue.(map[string]any)
	if !ok {
		return true
	}
	if _, gateway := on["gateway-dispatch"]; !gateway {
		return true
	}
	return validateGatewayDispatchExclusive(on) == nil
}

func firstClassWebhookEvents(name string, onValue any) ([]string, bool) {
	if name != "gateway-dispatch" {
		return nil, false
	}
	subscriptions, err := ParseWebhookSubscriptions(onValue, "manifest")
	if err != nil {
		githubAppRequirementsLog.Print("Cannot infer gateway App events: invalid gateway trigger declaration")
		return nil, true
	}
	events := make([]string, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		if subscription.Provider != "" {
			continue
		}
		if len(subscription.NativeEvents) > 0 {
			events = append(events, subscription.NativeEvents...)
		} else {
			events = append(events, subscription.Event)
		}
	}
	return events, true
}
