package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/model"
)

// ParseAppConfig parses the app configuration from a map.
func ParseAppConfig(appMap map[string]any) *model.GitHubAppConfig {
	return githubapp.Parse(appMap)
}
