package workflowyaml

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

func ArtifactRetentionDays(config *repoconfig.RepoConfig, fallback string) string {
	if config != nil && config.ArtifactRetentionDays != nil {
		artifactRetentionLog.Print("Using repo-configured artifact retention days")
		return config.ArtifactRetentionDays.String()
	}
	artifactRetentionLog.Printf("Using fallback artifact retention days: %s", fallback)
	if conditions.IsExpression(fallback) {
		fallback = "(" + conditions.StripExpressionWrapper(fallback) + ")"
	} else {
		fallback = "'" + strings.ReplaceAll(fallback, "'", "''") + "'"
	}
	return fmt.Sprintf("${{ vars.%s || %s }}", compilerenv.DefaultArtifactRetentionDays, fallback)
}

func isRetentionUploadAction(uses string, config *repoconfig.RepoConfig) bool {
	repo := actionpins.ExtractRepo(uses)
	if strings.EqualFold(repo, "actions/upload-artifact") {
		return true
	}
	if config != nil {
		for source, target := range config.ActionPins {
			if strings.EqualFold(actionpins.ExtractRepo(source), "actions/upload-artifact") &&
				strings.EqualFold(repo, actionpins.ExtractRepo(target)) && actionpins.ExtractVersion(uses) == actionpins.ExtractVersion(target) {
				return true
			}
		}
	}
	return false
}

var artifactRetentionLog = logger.New("workflow:artifact_retention")
