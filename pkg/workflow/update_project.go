package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var updateProjectLog = logger.New("workflow:update_project")

type (
	ProjectView            = model.ProjectView
	ProjectFieldDefinition = model.ProjectFieldDefinition
	UpdateProjectConfig    = model.UpdateProjectConfig
)

// parseUpdateProjectConfig handles update-project configuration
func (c *safeOutputDecoder) parseUpdateProjectConfig(outputMap map[string]any) *UpdateProjectConfig {
	if configData, exists := outputMap["update-project"]; exists {
		updateProjectLog.Print("Parsing update-project configuration")
		updateProjectConfig := &UpdateProjectConfig{}
		updateProjectConfig.Max = defaultIntStr(10) // Default max is 10

		if configMap, ok := configData.(map[string]any); ok {
			// Parse base config (max, github-token)
			safeoutputs.ParseBase(configMap, &updateProjectConfig.BaseSafeOutputConfig, 10)

			// Parse project URL override if specified
			if project, exists := configMap["project"]; exists {
				if projectStr, ok := project.(string); ok {
					updateProjectConfig.Project = projectStr
					updateProjectLog.Printf("Using custom project URL for update-project: %s", projectStr)
				}
			}

			// Parse target-repo for cross-repo content resolution (no wildcard allowed)
			targetRepoSlug, isInvalid := parseTargetRepoWithValidation(configMap)
			if isInvalid {
				return nil
			}
			updateProjectConfig.TargetRepoSlug = targetRepoSlug

			// Parse allowed-repos for cross-repo content resolution
			updateProjectConfig.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", updateProjectLog)

			// Parse views if specified
			updateProjectConfig.Views = parseProjectViews(configMap, updateProjectLog)

			// Parse field-definitions if specified
			updateProjectConfig.FieldDefinitions = parseProjectFieldDefinitions(configMap, updateProjectLog)
		}

		updateProjectLog.Printf("Parsed update-project config: max=%v, hasCustomToken=%v, hasCustomProject=%v, targetRepo=%q, allowedReposCount=%d, viewCount=%d, fieldDefinitionCount=%d",
			updateProjectConfig.Max, updateProjectConfig.GitHubToken != "", updateProjectConfig.Project != "", updateProjectConfig.TargetRepoSlug, len(updateProjectConfig.AllowedRepos), len(updateProjectConfig.Views), len(updateProjectConfig.FieldDefinitions))
		return updateProjectConfig
	}
	updateProjectLog.Print("No update-project configuration found")
	return nil
}
