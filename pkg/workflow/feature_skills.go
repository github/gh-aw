package workflow

import "github.com/github/gh-aw/pkg/workflow/feature/skills"

// applySkillsSlice stores the decoded/pinned skills slice on workflowData and
// populates the compatibility Skills and SkillReferences fields until 02p
// switches downstream compiler readers onto workflowData.Slices.Skills.
func applySkillsSlice(data *WorkflowData, cfg skills.Config) {
	data.Slices.Skills = cfg
	if cfg.Enabled() {
		data.SkillReferences = append([]SkillReference(nil), cfg.References...)
		data.Skills = cfg.Specs()
		return
	}
	data.SkillReferences = nil
	data.Skills = nil
}
