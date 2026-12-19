package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var updateReleaseLog = logger.New("workflow:update_release")

type UpdateReleaseConfig = model.UpdateReleaseConfig

// parseUpdateReleaseConfig handles update-release configuration
func (c *safeOutputDecoder) parseUpdateReleaseConfig(outputMap map[string]any) *UpdateReleaseConfig {
	updateReleaseLog.Print("Parsing update-release config")
	return parseUpdateEntityConfigTyped(c, outputMap,
		UpdateEntityRelease, "update-release", updateReleaseLog,
		func(cfg *UpdateReleaseConfig) []UpdateEntityFieldSpec {
			return []UpdateEntityFieldSpec{
				updateEntityFooterField(&cfg.Footer),
			}
		}, nil)
}
