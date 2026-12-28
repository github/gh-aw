package workflow

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"
	yamlv3 "go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var actionSHACheckerLog = logger.New("workflow:action_sha_checker")

// actionUsesPattern matches action references in lock files:
// owner/repo@40-char-hex-sha. The version is a separate YAML comment.
var actionUsesPattern = regexp.MustCompile(`^([a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)*)@([0-9a-f]{40})$`)

// ActionUsage represents an action used in a workflow with its SHA
type ActionUsage struct {
	Repo    string // e.g., "actions/checkout"
	SHA     string // The SHA currently used
	Version string // The version tag if available (e.g., "v5")
}

// ActionUpdateCheck represents the result of checking if an action needs updating
type ActionUpdateCheck struct {
	Action      ActionUsage
	NeedsUpdate bool
	LatestSHA   string
	Message     string
}

// ExtractActionsFromLockFile parses a lock.yml file and extracts all action usages
func ExtractActionsFromLockFile(lockFilePath string) ([]ActionUsage, error) {
	actionSHACheckerLog.Printf("Extracting actions from lock file: %s", lockFilePath)

	content, err := os.ReadFile(lockFilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read lock file: %w", err)
	}

	// Validate lock file schema compatibility before parsing
	if err := ValidateLockSchemaCompatibility(string(content), lockFilePath); err != nil {
		return nil, err
	}
	// Keep the lock reader's validation, including duplicate keys inside jobs.
	var decoded map[string]any
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return nil, fmt.Errorf("failed to parse lock file YAML: %w", err)
	}
	var workflowData struct {
		Jobs yamlv3.Node `yaml:"jobs"`
	}
	if err := yamlv3.Unmarshal(content, &workflowData); err != nil {
		return nil, fmt.Errorf("failed to parse lock file YAML: %w", err)
	}
	seen := make(map[string]bool)
	result := []ActionUsage{}
	collect := func(node *yamlv3.Node) {
		uses := workflowyaml.MappingValue(node, "uses")
		if uses != nil && uses.Kind == yamlv3.AliasNode {
			uses = uses.Alias
		}
		if uses == nil || uses.Kind != yamlv3.ScalarNode || seen[uses.Value] {
			return
		}
		match := actionUsesPattern.FindStringSubmatch(uses.Value)
		if match == nil {
			return
		}
		seen[uses.Value] = true
		repo, sha := match[1], match[2]
		result = append(result, ActionUsage{Repo: repo, SHA: sha, Version: resolveActionUsageVersion(repo, sha, uses.LineComment)})
	}
	jobs := workflowData.Jobs.Content
	for i := 1; i < len(jobs); i += 2 {
		job := jobs[i]
		collect(job)
		collectLockSteps(workflowyaml.MappingValue(job, "steps"), collect)
	}

	actionSHACheckerLog.Printf("Extracted %d unique actions", len(result))
	return result, nil
}

func collectLockSteps(steps *yamlv3.Node, collect func(*yamlv3.Node)) {
	if steps == nil || steps.Kind != yamlv3.SequenceNode {
		return
	}
	for _, step := range steps.Content {
		collect(step)
		collectLockSteps(workflowyaml.MappingValue(step, "parallel"), collect)
	}
}

func resolveActionUsageVersion(repo, sha, comment string) string {
	if words := strings.Fields(strings.TrimPrefix(comment, "#")); len(words) > 0 {
		actionSHACheckerLog.Printf("Found action: %s@%s (version: %s)", repo, sha, words[0])
		return words[0]
	}
	if pin, found := getLatestActionPinByRepo(repo); found {
		actionSHACheckerLog.Printf("Found action: %s@%s (version from pins: %s)", repo, sha, pin.Version)
		return pin.Version
	}
	actionSHACheckerLog.Printf("Found action: %s@%s (no version)", repo, sha)
	return ""
}

// CheckActionSHAUpdates checks if actions need updating by comparing with latest SHAs
func CheckActionSHAUpdates(ctx context.Context, actions []ActionUsage, resolver *actioncache.ActionResolver) []ActionUpdateCheck {
	actionSHACheckerLog.Printf("Checking %d actions for updates", len(actions))

	results := make([]ActionUpdateCheck, 0, len(actions))

	for _, action := range actions {
		check := ActionUpdateCheck{
			Action:      action,
			NeedsUpdate: false,
		}

		// Skip if we don't have a version to check against
		if action.Version == "" {
			actionSHACheckerLog.Printf("Skipping %s: no version tag available", action.Repo)
			continue
		}
		// A commit SHA cannot move; resolving it would only cache an identity pin.
		if gitutil.IsValidFullSHA(action.Version) {
			actionSHACheckerLog.Printf("Skipping %s: version is an immutable commit SHA", action.Repo)
			continue
		}

		// Resolve the latest SHA for this version
		latestSHA, err := resolver.ResolveSHA(ctx, action.Repo, action.Version)
		if err != nil {
			actionSHACheckerLog.Printf("Failed to resolve %s@%s: %v", action.Repo, action.Version, err)
			check.Message = fmt.Sprintf("Unable to check for updates: %v", err)
			results = append(results, check)
			continue
		}

		check.LatestSHA = latestSHA

		// Compare SHAs
		if action.SHA != latestSHA {
			check.NeedsUpdate = true
			check.Message = fmt.Sprintf("Action %s@%s is using SHA %s but latest is %s",
				action.Repo, action.Version, action.SHA[:7], latestSHA[:7])
			actionSHACheckerLog.Printf("UPDATE NEEDED: %s", check.Message)
		} else {
			actionSHACheckerLog.Printf("Action %s@%s is up to date", action.Repo, action.Version)
		}

		results = append(results, check)
	}

	return results
}
