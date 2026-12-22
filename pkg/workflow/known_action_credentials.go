// This file handles detection and cleanup of credentials left by known GitHub Actions.
//
// # Known Action Credentials Cleanup
//
// Certain well-known GitHub Actions authenticate to cloud providers or container
// registries and leave credentials on disk. If these actions are detected in a
// workflow, a cleanup step is injected before the agentic engine executes to
// remove those credentials.
//
// # Known Actions
//
// The following actions are recognized and their credential locations cleared:
//   - google-github-actions/auth  → ./gha-creds-*.json (GCP service account keys)
//   - aws-actions/configure-aws-credentials → ~/.aws/credentials (AWS access keys)
//   - azure/login                 → ~/.azure/ (Azure service principal credentials)
//   - docker/login-action         → ~/.docker/config.json (Docker registry auth tokens)
//   - actions/checkout (with deploy key) → ~/.ssh/ (SSH private keys from deploy key)
//     Only triggered when the step has a non-empty 'with.ssh-key' input.
//

package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/aw"
)

var knownActionCredentialsLog = logger.New("workflow:known_action_credentials")

// knownCredentialLeakingAction describes a GitHub Action that leaves credentials
// on disk that must be cleaned before the agentic engine executes.
type knownCredentialLeakingAction struct {
	// actionPrefix is the action reference without the @version suffix
	// (e.g., "aws-actions/configure-aws-credentials")
	actionPrefix string
	// envVar is the environment variable set to "true" when this action is detected,
	// controlling which cleanup is performed by the shell script
	envVar string
	// credentialPaths describes the credentials the action creates (used in log messages)
	credentialPaths string
	// extraCheck is an optional additional predicate evaluated against the full step
	// map when the action prefix matches. When non-nil, both the prefix match and this
	// predicate must return true for the action to be considered detected.
	// When nil, the prefix match alone is sufficient.
	extraCheck func(step map[string]any) bool
}

// checkoutHasSSHKey returns true when an actions/checkout step has a non-empty
// 'with.ssh-key' input, which indicates a deploy key is being used and SSH
// credentials will be left on disk.
func checkoutHasSSHKey(step map[string]any) bool {
	withVal, ok := step["with"]
	if !ok {
		return false
	}
	withMap, ok := withVal.(map[string]any)
	if !ok {
		return false
	}
	sshKey, ok := withMap["ssh-key"]
	if !ok {
		return false
	}
	switch v := sshKey.(type) {
	case string:
		return strings.TrimSpace(v) != ""
	default:
		// Non-string value (e.g. an expression object) is treated as present
		return true
	}
}

// knownCredentialLeakingActions is the ordered list of GitHub Actions known to leave
// credentials on disk. Order determines the env-var order in the generated YAML step.
var knownCredentialLeakingActions = []knownCredentialLeakingAction{
	{
		actionPrefix:    "google-github-actions/auth",
		envVar:          "GH_AW_CLEAN_GCP",
		credentialPaths: "./gha-creds-*.json (GCP service account keys)",
	},
	{
		actionPrefix:    "aws-actions/configure-aws-credentials",
		envVar:          "GH_AW_CLEAN_AWS",
		credentialPaths: "~/.aws/credentials (AWS access keys)",
	},
	{
		actionPrefix:    "azure/login",
		envVar:          "GH_AW_CLEAN_AZURE",
		credentialPaths: "~/.azure/ (Azure service principal credentials)",
	},
	{
		actionPrefix:    "docker/login-action",
		envVar:          "GH_AW_CLEAN_DOCKER",
		credentialPaths: "~/.docker/config.json (Docker registry auth tokens)",
	},
	{
		actionPrefix:    "actions/checkout",
		envVar:          "GH_AW_CLEAN_SSH",
		credentialPaths: "~/.ssh/ (SSH private keys from deploy key)",
		// Only clean SSH keys when a deploy key is explicitly configured via ssh-key input.
		// Standard token-based checkouts do not leave SSH credentials on disk.
		extraCheck: checkoutHasSSHKey,
	},
}

// Agent hooks are pinned later than top-level steps. An exact mapping takes
// precedence over the source version that final YAML rendering uses for a SHA.
func cleanupActionRepo(uses string, pins *actionpins.PinContext) (string, error) {
	repo, version, _ := strings.Cut(uses, "@")
	if pins == nil || len(pins.Mappings) == 0 {
		return repo, nil
	}
	if mapped, ok := pins.Mappings[uses]; ok {
		return actionpins.ExtractRepo(mapped), nil
	}
	if !gitutil.IsValidFullSHA(version) {
		return repo, nil
	}
	ref, err := actionpins.ResolveActionPin(repo, version, pins)
	if err != nil {
		return "", err
	}
	_, source := pinnedUsesRepoAndSourceVersion(ref)
	if mapped, ok := pins.Mappings[actionpins.FormatCacheKey(repo, source)]; ok {
		return actionpins.ExtractRepo(mapped), nil
	}
	return repo, nil
}

// DetectKnownCredentialLeakingActions scans a list of workflow steps and returns a
// map of environment variable names to true for each known credential-leaking action
// found. The returned map is used to generate the cleanup step env block.
// Returns nil when no known actions are detected.
func DetectKnownCredentialLeakingActions(steps []aw.ExecutionStep, pins *actionpins.PinContext) (map[string]struct{}, error) {
	detected := map[string]struct {
	}{}

	for _, step := range steps {
		stepMap := step.Fields
		uses, ok := stepMap["uses"].(string)
		if !ok || uses == "" {
			continue
		}

		// Strip inline comment annotations (e.g., "actions/checkout@v4 # pinned")
		uses, _, _ = strings.Cut(uses, " #")
		uses = strings.TrimSpace(uses)
		actionRef := actionpins.ExtractRepo(uses)
		if strings.HasPrefix(step.Path, "jobs.agent.") {
			var err error
			actionRef, err = cleanupActionRepo(uses, pins)
			if err != nil {
				return nil, err
			}
		}

		for _, known := range knownCredentialLeakingActions {
			if !strings.EqualFold(actionRef, known.actionPrefix) {
				continue
			}
			// When an extra predicate is configured, both the prefix match and the
			// predicate must pass before treating this action as detected.
			if known.extraCheck != nil && !known.extraCheck(stepMap) {
				continue
			}
			detected[known.envVar] = struct {
			}{}
			knownActionCredentialsLog.Printf(
				"Detected known credential-leaking action: %s → will clean %s",
				actionRef, known.credentialPaths,
			)
		}
	}

	if len(detected) == 0 {
		return nil, nil
	}
	return detected, nil
}
