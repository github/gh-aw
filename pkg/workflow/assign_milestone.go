package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var assignMilestoneLog = logger.New("workflow:assign_milestone")

type AssignMilestoneConfig = model.AssignMilestoneConfig

// parseAssignMilestoneConfig handles assign-milestone configuration
func (c *safeOutputDecoder) parseAssignMilestoneConfig(outputMap map[string]any) *AssignMilestoneConfig {
	return parseConfigScaffoldWithPostProcess(outputMap, "assign-milestone", assignMilestoneLog,
		func(err error) *AssignMilestoneConfig {
			assignMilestoneLog.Printf("Failed to unmarshal config: %v", err)
			// Handle null case: create empty config (allows any milestones)
			assignMilestoneLog.Print("Null milestone config, allowing any milestones")
			return &AssignMilestoneConfig{}
		},
		func(config *AssignMilestoneConfig) {
			assignMilestoneLog.Printf("Parsed milestone config: target=%s, allowed_count=%d",
				config.Target, len(config.Allowed))
		})
}
