package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

// applySkillsSlice stores the decoded/pinned skills slice on workflowData and
// populates the compatibility Skills and SkillReferences fields until 02p
// switches downstream compiler readers onto workflowData.Slices.Skills.
func applySkillsSlice(data *WorkflowData, cfg skills.Config) {
	data.Slices.Skills = cfg
	if cfg.Enabled() {
		data.SkillReferences = slices.Clone(cfg.References)
		for i := range data.SkillReferences {
			data.SkillReferences[i].GitHubApp = data.SkillReferences[i].GitHubApp.Clone()
		}
		data.Skills = cfg.Specs()
		return
	}
	data.SkillReferences = nil
	data.Skills = nil
}

// Callers compiling pre-parsed data can still edit the compatibility fields.
func syncSkillsFromCompatibilityFields(data *WorkflowData) {
	if data != nil {
		data.Slices.Skills.References = activationSkillReferences(data)
	}
}
