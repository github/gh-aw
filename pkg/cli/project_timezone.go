package cli

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var projectTimezoneLog = logger.New("cli:project_timezone")

var findGitRootForProjectTimezone = gitutil.FindGitRoot
var loadRepoConfigForProjectTimezone = workflow.LoadCLIRepoConfig

// ConfigureProject checks compiler compatibility and applies the project timezone.
// Repo-level aw.json takes precedence over the enterprise default env var.
func ConfigureProject(ignoreVersion bool) error {
	utcOffset := strings.TrimSpace(compilerenv.ResolveDefaultUTC(""))

	gitRoot, err := findGitRootForProjectTimezone()
	if err == nil {
		loadConfig := loadRepoConfigForProjectTimezone
		if ignoreVersion {
			loadConfig = workflow.LoadRepoConfig
		}
		var syntaxErr *json.SyntaxError
		if repoConfig, loadErr := loadConfig(gitRoot); loadErr == nil && repoConfig != nil && strings.TrimSpace(repoConfig.UTC) != "" {
			utcOffset = strings.TrimSpace(repoConfig.UTC)
		} else if errors.Is(loadErr, workflow.ErrCompilerVersion) || errors.As(loadErr, &syntaxErr) {
			return loadErr
		} else if loadErr != nil {
			projectTimezoneLog.Printf("Failed to load repo config for UTC offset resolution: %v", loadErr)
		}
	} else {
		projectTimezoneLog.Printf("Failed to find git root for UTC offset resolution: %v", err)
	}

	if utcOffset == "" {
		console.ResetTimeLocation()
		return nil
	}

	location, err := workflow.ParseUTCOffsetLocation(utcOffset)
	if err != nil {
		projectTimezoneLog.Printf("Invalid configured UTC offset %q: %v", utcOffset, err)
		console.ResetTimeLocation()
		return nil
	}

	projectTimezoneLog.Printf("Configuring CLI rendered times to use UTC offset %q", utcOffset)
	console.SetTimeLocation(location)
	return nil
}
