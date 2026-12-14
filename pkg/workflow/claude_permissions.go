package workflow

import "strings"

// Bare deny rules remove tools from Claude's context before permission-mode approval,
// so auto, acceptEdits, and bypassPermissions cannot re-enable disabled native tools.
func claudeDisabledTools(data *WorkflowData, allowed string) []string {
	granted := make(map[string]struct{})
	for tool := range strings.SplitSeq(allowed, ",") {
		name, _, _ := strings.Cut(tool, "(")
		granted[name] = struct{}{}
	}
	has := func(name string) bool {
		_, ok := granted[name]
		return ok
	}
	denied := []string{"AskUserQuestion"}
	if data.effectiveTools().bashDisabled || data.effectiveTools().bashRefused() || !has("Bash") {
		denied = append(denied, "Bash")
	}
	for _, tool := range []string{"WebFetch", "WebSearch"} {
		if !has(tool) {
			denied = append(denied, tool)
		}
	}
	// Keep native editor removal in sync with claudeRepositoryEditPolicy in claude_runtime.cjs.
	for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit"} {
		if !has(tool) {
			denied = append(denied, tool)
		}
	}
	return denied
}
