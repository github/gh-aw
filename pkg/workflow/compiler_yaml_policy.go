package workflow

import "github.com/github/gh-aw/pkg/logger"

var compilerYAMLPolicyLog = logger.New("workflow:compiler_yaml_policy")

// effectiveSafeUpdate returns true when safe update mode should be enforced for
// the given workflow. Safe update mode is equivalent to strict mode: it is
// enabled whenever strict mode is active (CLI --strict flag, repository config,
// frontmatter strict: true, or the default). It can be disabled via the CLI
// --approve flag to approve all changes.
func (c *compilation) effectiveSafeUpdate(data *WorkflowData) bool {
	if c.settings.approve {
		compilerYAMLPolicyLog.Print("Safe update disabled: --approve flag set")
		return false
	}
	if data == nil {
		return true
	}
	return c.settings.workflowStrict(data.WorkflowPolicy)
}
