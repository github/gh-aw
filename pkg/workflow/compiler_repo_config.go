package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

// loadRepoConfig loads and caches repository-level configuration from aw.json.
func (c *operation) loadRepoConfig() (*RepoConfig, error) {
	if c.repoConfigLoaded {
		repoConfigLog.Print("loadRepoConfig: returning cached repo config")
		return c.repoConfig, c.repoConfigErr
	}

	repoConfigLog.Printf("loadRepoConfig: loading repo config from git root: %s", c.gitRoot)
	c.repoConfig, c.repoConfigErr = LoadRepoConfig(c.gitRoot)
	c.repoConfigLoaded = true
	if c.repoConfigErr != nil {
		repoConfigLog.Printf("loadRepoConfig: failed to load repo config: %v", c.repoConfigErr)
		if errors.Is(c.repoConfigErr, repoconfig.ErrWorkQueueConfig) {
			c.emitDiagnostic(formatCompilerMessage(RepoConfigFileName, "error", fmt.Sprintf("invalid global work_queue configuration: %v", c.repoConfigErr)))
			return c.repoConfig, c.repoConfigErr
		}
		c.emitCountedWarning(
			formatCompilerMessage(
				RepoConfigFileName,
				"warning",
				fmt.Sprintf(
					"failed to load aw.json; compilation will continue with defaults, and action_failure_issue_expires will fall back to %d hours where applicable: %v",
					DefaultActionFailureIssueExpiresHours,
					c.repoConfigErr,
				),
			),
		)
	} else {
		repoConfigLog.Print("loadRepoConfig: repo config loaded successfully")
		if cfg := c.repoConfig; cfg != nil {
			c.repositoryPins.actions = cfg.ActionPins
			c.repositoryPins.prefixes = cfg.ActionPinPrefixes
			if len(cfg.ContainerPins) > 0 {
				c.repositoryPins.containers = make(map[string]string, len(cfg.ContainerPins))
				for source, target := range cfg.ContainerPins {
					c.repositoryPins.containers[source] = target.Image + "@" + target.Digest
				}
			}
		}
	}
	return c.repoConfig, c.repoConfigErr
}

// getCompiledProjectUTCOffset returns the validated repo-configured UTC offset
// that should be baked into compiled workflow job env for runtime scripts.
func (c *compilation) getCompiledProjectUTCOffset() string {
	repoConfig, err := c.settings.loadRepoConfig()
	if err != nil || repoConfig == nil {
		return ""
	}
	return strings.TrimSpace(repoConfig.UTC)
}

func (c *compilation) addIssueLabelEnv(env map[string]string) map[string]string {
	config, err := c.settings.loadRepoConfig()
	if err != nil || config == nil || config.IssueLabel == "" {
		return env
	}
	if env == nil {
		env = make(map[string]string)
	}
	env["GH_AW_ISSUE_LABEL"] = fmt.Sprintf("%q", config.IssueLabel)
	return env
}

// repositoryPins is read-only after the repository snapshot is loaded.
type repositoryPins struct {
	actions, prefixes, containers map[string]string
}

func (c *compilation) protectedFileExclusions() []string {
	if c.settings.repoConfig == nil || c.settings.repoConfigErr != nil {
		return nil
	}
	return c.settings.repoConfig.ProtectedFiles.Exclude
}
