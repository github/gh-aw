package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var unassignFromUserLog = logger.New("workflow:unassign_from_user")

type UnassignFromUserConfig = model.UnassignFromUserConfig

// parseUnassignFromUserConfig handles unassign-from-user configuration
func (c *safeOutputDecoder) parseUnassignFromUserConfig(outputMap map[string]any) *UnassignFromUserConfig {
	config := parseConfigScaffoldWithPostProcess(outputMap, "unassign-from-user", unassignFromUserLog,
		func(err error) *UnassignFromUserConfig {
			unassignFromUserLog.Printf("Failed to unmarshal config: %v", err)
			// For backward compatibility, use defaults
			unassignFromUserLog.Print("Using default configuration")
			return &UnassignFromUserConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: defaultIntStr(1)},
			}
		},
		func(config *UnassignFromUserConfig) {
			// Set default max if not specified
			if config.Max == nil {
				config.Max = defaultIntStr(1)
			}

			unassignFromUserLog.Printf("Parsed configuration: allowed_count=%d, target=%s", len(config.Allowed), config.Target)
		})

	return config
}
