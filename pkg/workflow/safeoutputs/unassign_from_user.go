package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var unassignFromUserLog = logger.New("workflow:unassign_from_user")

// parseUnassignFromUserConfig handles unassign-from-user configuration
func (c *safeOutputDecoder) parseUnassignFromUserConfig(outputMap map[string]any) *model.UnassignFromUserConfig {
	config := parseConfigScaffoldWithPostProcess(outputMap, "unassign-from-user", unassignFromUserLog,
		func(err error) *model.UnassignFromUserConfig {
			unassignFromUserLog.Printf("Failed to unmarshal config: %v", err)
			// For backward compatibility, use defaults
			unassignFromUserLog.Print("Using default configuration")
			return &model.UnassignFromUserConfig{
				BaseSafeOutputConfig: model.BaseSafeOutputConfig{Max: DefaultIntStr(1)},
			}
		},
		func(config *model.UnassignFromUserConfig) {
			// Set default max if not specified
			if config.Max == nil {
				config.Max = DefaultIntStr(1)
			}

			unassignFromUserLog.Printf("Parsed configuration: allowed_count=%d, target=%s", len(config.Allowed), config.Target)
		})

	return config
}
