package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var createProjectLog = logger.New("workflow:create_project")

type CreateProjectsConfig = model.CreateProjectsConfig

// parseCreateProjectsConfig handles create-project configuration
func (c *safeOutputDecoder) parseCreateProjectsConfig(outputMap map[string]any) *CreateProjectsConfig {
	if configData, exists := outputMap["create-project"]; exists {
		createProjectLog.Print("Parsing create-project configuration")
		createProjectsConfig := &CreateProjectsConfig{}
		createProjectsConfig.Max = defaultIntStr(1) // Default max is 1

		if configMap, ok := configData.(map[string]any); ok {
			// Parse base config (max, github-token)
			safeoutputs.ParseBase(configMap, &createProjectsConfig.BaseSafeOutputConfig, 1)

			// Parse target-owner if specified
			if targetOwner, exists := configMap["target-owner"]; exists {
				if targetOwnerStr, ok := targetOwner.(string); ok {
					createProjectsConfig.TargetOwner = targetOwnerStr
					createProjectLog.Printf("Default target owner configured: %s", targetOwnerStr)
				}
			}

			// Parse title-prefix if specified
			if titlePrefix, exists := configMap["title-prefix"]; exists {
				if titlePrefixStr, ok := titlePrefix.(string); ok {
					createProjectsConfig.TitlePrefix = titlePrefixStr
					createProjectLog.Printf("Title prefix configured: %s", titlePrefixStr)
				}
			}

			// Parse views if specified
			createProjectsConfig.Views = parseProjectViews(configMap, createProjectLog)

			// Parse field-definitions if specified
			createProjectsConfig.FieldDefinitions = parseProjectFieldDefinitions(configMap, createProjectLog)
		}

		createProjectLog.Printf("Parsed create-project config: max=%v, hasCustomToken=%v, hasTargetOwner=%v, hasTitlePrefix=%v, viewCount=%d, fieldDefinitionCount=%d",
			createProjectsConfig.Max, createProjectsConfig.GitHubToken != "", createProjectsConfig.TargetOwner != "", createProjectsConfig.TitlePrefix != "", len(createProjectsConfig.Views), len(createProjectsConfig.FieldDefinitions))
		return createProjectsConfig
	}
	createProjectLog.Print("No create-project configuration found")
	return nil
}
