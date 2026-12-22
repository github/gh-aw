package actionrefs

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
)

var actionRefLog = logger.New("workflow:action_reference")

const (
	// GitHubOrgRepo is the organization and repository name for custom action references
	GitHubOrgRepo = "github/gh-aw"

	// GitHubActionsOrgRepo is the organization and repository name for the external gh-aw-actions repository
	GitHubActionsOrgRepo = "github/gh-aw-actions"
)

// Setup resolves the gh-aw setup action
// that accepts an optional actionsOrgRepo override. When actionsOrgRepo is empty,
// GitHubActionsOrgRepo is used.
func Setup(ctx context.Context, actionMode ActionMode, version string, actionTag string, resolver actionpins.SHAResolver, actionsOrgRepo string) string {
	if actionsOrgRepo == "" {
		actionsOrgRepo = GitHubActionsOrgRepo
	}

	localPath := "./actions/setup"

	if actionMode == ActionModeDev {
		actionRefLog.Printf("Dev mode: using local action path: %s", localPath)
		return localPath
	}
	if actionMode == ActionModeAction {
		return resolveSetupActionModeRef(ctx, actionTag, version, resolver, actionsOrgRepo, localPath)
	}
	if actionMode == ActionModeRelease {
		return resolveSetupReleaseModeRef(ctx, actionTag, version, resolver, localPath)
	}
	actionRefLog.Printf("WARNING: Unknown action mode %s, defaulting to local path", actionMode)
	return localPath
}

func resolveSetupActionModeRef(ctx context.Context, actionTag string, version string, resolver actionpins.SHAResolver, actionsOrgRepo string, localPath string) string {
	tag, ok := resolveSetupTag(actionTag, version, localPath)
	if !ok {
		return localPath
	}
	actionRepo := path.Join(actionsOrgRepo, "setup")
	remoteRef := fmt.Sprintf("%s@%s", actionRepo, tag)
	ref := tryResolveSetupSHA(ctx, resolver, actionRepo, tag, remoteRef, "Action mode")
	if ref != "" {
		return ref
	}
	actionRefLog.Printf("Action mode: using tag-based external actions repo reference: %s (SHA will be resolved later)", remoteRef)
	return remoteRef
}

func resolveSetupReleaseModeRef(ctx context.Context, actionTag string, version string, resolver actionpins.SHAResolver, localPath string) string {
	tag, ok := resolveSetupTag(actionTag, version, localPath)
	if !ok {
		return localPath
	}
	actionPath := strings.TrimPrefix(localPath, "./")
	actionRepo := fmt.Sprintf("%s/%s", GitHubOrgRepo, actionPath)
	remoteRef := fmt.Sprintf("%s@%s", actionRepo, tag)
	ref := tryResolveSetupSHA(ctx, resolver, actionRepo, tag, remoteRef, "Release mode")
	if ref != "" {
		return ref
	}
	actionRefLog.Printf("Release mode: using tag-based remote action reference: %s (SHA will be resolved later)", remoteRef)
	return remoteRef
}

func resolveSetupTag(actionTag string, version string, localPath string) (string, bool) {
	tag := actionTag
	if tag == "" {
		tag = version
	}
	if tag == "" || tag == "dev" {
		actionRefLog.Printf("WARNING: No release tag available in binary version (version is 'dev' or empty), falling back to local path: %s", localPath)
		return "", false
	}
	return tag, true
}

func tryResolveSetupSHA(ctx context.Context, resolver actionpins.SHAResolver, actionRepo, tag, remoteRef, modeLabel string) string {
	if resolver == nil {
		return ""
	}
	// A full SHA is already pinned; resolving it would cache an identity pin that
	// later acts as a fallback for unrelated versions of the same action.
	if gitutil.IsValidFullSHA(tag) {
		return actionpins.FormatPinnedActionReference(actionRepo, tag, tag)
	}
	sha, err := resolver.ResolveSHA(ctx, actionRepo, tag)
	if err == nil && sha != "" {
		pinnedRef := actionpins.FormatPinnedActionReference(actionRepo, sha, tag)
		actionRefLog.Printf("%s: resolved %s to SHA-pinned reference: %s", modeLabel, remoteRef, pinnedRef)
		return pinnedRef
	}
	if err != nil {
		actionRefLog.Printf("Failed to resolve SHA for %s@%s: %v", actionRepo, tag, err)
	}
	return ""
}
