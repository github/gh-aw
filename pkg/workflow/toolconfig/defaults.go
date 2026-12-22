package toolconfig

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/model"
)

// Requirements holds the resolved workflow policies that affect built-in tools.
type Requirements struct {
	Sandbox         bool
	Steering        bool
	GitCommands     bool
	OmitSandboxEdit bool
}

// ApplyDefaults updates validated effective settings in place, once per workflow.
func ApplyDefaults(t *model.ToolsConfig, req Requirements) {
	if t.DefaultsApplied {
		return
	}
	t.DefaultsApplied = true
	if t.GitHub == nil && (!t.IsDisabled("github") || req.Steering) {
		t.GitHub = &model.GitHubToolConfig{ReadOnly: true}
	}
	if req.Steering {
		t.GitHub.EnsureIssueRead()
	}
	if (req.Sandbox && !req.OmitSandboxEdit || req.GitCommands) && t.Edit == nil && !t.IsDisabled("edit") {
		t.Edit = &model.EditToolConfig{ExplicitTrue: req.Sandbox}
	}
	applyBashDefaults(t, req.Sandbox, req.GitCommands)
	if t.ExplicitlyDisabledTools == nil {
		t.ExplicitlyDisabledTools = make(map[string]struct{}, len(t.Disabled))
	}
	maps.Copy(t.ExplicitlyDisabledTools, t.Disabled)
	if req.GitCommands {
		delete(t.ExplicitlyDisabledTools, "bash")
	}
	_, bashDisabled := t.ExplicitlyDisabledTools["bash"]
	t.BashDisabled = bashDisabled || t.BashRefused()
}

func applyBashDefaults(t *model.ToolsConfig, sandbox, git bool) {
	switch {
	case t.InvalidBash:
		// Anonymous bash is rejected by validation before defaults.
		if !git {
			t.InvalidBash = false
			t.Bash = &model.BashToolConfig{AllowedCommands: slices.Clone(constants.DefaultBashTools)}
		}
		return
	case t.IsDisabled("bash") && !git:
		t.Bash = nil
		return
	case t.Bash == nil && sandbox:
		t.Bash = &model.BashToolConfig{AllowedCommands: []string{"*"}}
	case t.Bash == nil && git:
		t.Bash = &model.BashToolConfig{AllowedCommands: []string{}}
	case t.Bash == nil:
		return
	case t.Bash.AllowedCommands == nil:
		t.Bash.AllowedCommands = []string{"*"}
		return
	}

	commands := t.Bash.AllowedCommands
	if git {
		delete(t.Disabled, "bash")
		if t.Bash.Restricted() {
			for _, cmd := range []string{"git checkout:*", "git branch:*", "git switch:*", "git add:*", "git rm:*", "git commit:*", "git merge:*", "git status"} {
				if !slices.Contains(commands, cmd) {
					commands = append(commands, cmd)
				}
			}
		}
	}
	if len(commands) == 0 {
		return
	}
	var defaults []string
	for _, cmd := range constants.DefaultBashTools {
		if !slices.Contains(commands, cmd) {
			defaults = append(defaults, cmd)
		}
	}
	t.Bash.AllowedCommands = append(defaults, commands...)
}
