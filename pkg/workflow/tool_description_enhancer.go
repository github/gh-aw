package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var toolDescriptionEnhancerLog = logger.New("workflow:tool_description_enhancer")

// enhanceToolDescription adds configuration-specific constraints to tool descriptions
// This provides agents with context about limits and restrictions configured in the workflow
func enhanceToolDescription(toolName, baseDescription string, safeOutputs *SafeOutputsConfig) string {
	toolDescriptionEnhancerLog.Printf("Enhancing tool description: tool=%s", toolName)

	if safeOutputs == nil {
		return baseDescription
	}

	constraints := safeoutputs.BuildToolDescriptionConstraints(toolName, safeOutputs)

	if len(constraints) == 0 {
		toolDescriptionEnhancerLog.Printf("No constraints found for tool: %s", toolName)
		return baseDescription
	}

	toolDescriptionEnhancerLog.Printf("Added %d constraints to tool description: tool=%s", len(constraints), toolName)
	constraintText := strings.Join(constraints, " ")
	if strings.Contains(baseDescription, "CONSTRAINTS:") {
		return baseDescription + " " + constraintText
	}
	return baseDescription + " CONSTRAINTS: " + constraintText
}
