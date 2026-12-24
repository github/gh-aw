package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

type installKind uint8

const (
	installOther installKind = iota
	installNode
	installAWF
)

// Engine contributors should tag Node and AWF where they are added, not by
// their display names. Keep the effective Node condition for ARC's path step.
type installStep struct {
	typed     actions.Step
	lines     GitHubActionStep
	kind      installKind
	condition string
}

type installation []installStep

func (steps installation) actions() []GitHubActionStep {
	var actions []GitHubActionStep
	for _, step := range steps {
		if step.typed != nil {
			actions = append(actions, workflowyaml.EngineStep(step.typed))
		} else {
			actions = append(actions, step.lines)
		}
	}
	return actions
}

func (steps installation) hasNode() bool {
	return slices.ContainsFunc(steps, func(step installStep) bool { return step.kind == installNode })
}

func (steps installation) appendActions(actions ...GitHubActionStep) installation {
	for _, action := range actions {
		steps = append(steps, installStep{lines: action})
	}
	return steps
}

// The public engine API and npm helper accept finished actions without metadata.
func acceptInstallation(actions []GitHubActionStep) installation {
	var steps installation
	for _, action := range actions {
		step := installStep{lines: action}
		text := strings.Join(action, "\n")
		switch {
		case strings.Contains(text, "install_awf_binary.sh"):
			step.kind = installAWF
		case jobsteps.ExtractStepName(text) == "Setup Node.js":
			step.kind = installNode
			for _, line := range action {
				if value, ok := strings.CutPrefix(line, stepIndent(action)+"if:"); ok {
					step.condition = strings.TrimSpace(value)
					break
				}
			}
		}
		steps = append(steps, step)
	}
	return steps
}

func stepIndent(action GitHubActionStep) string {
	first := action[0]
	return first[:len(first)-len(strings.TrimLeft(first, " "))] + "  "
}

func (e *BehaviorDefinedEngine) detectorPrerequisites(run *EngineRun, pins actionPinServices, gate string) installation {
	var result installation
	for _, step := range e.getInstallationSteps(run, pins) {
		// The detector supplies Node through its runtimes and installs AWF separately.
		if step.kind == installOther {
			result = append(result, step.withCondition(gate))
		}
	}
	return result
}

func (step installStep) withCondition(gate string) installStep {
	switch value := step.typed.(type) {
	case actions.RunStep:
		step.condition = combineInstallCondition(gate, value.If)
		value.If = actions.Context(step.condition)
		step.typed = value
		return step
	case actions.ActionStep:
		step.condition = combineInstallCondition(gate, value.If)
		value.If = actions.Context(step.condition)
		step.typed = value
		return step
	}
	action := step.lines
	if len(action) == 0 {
		return installStep{}
	}
	indent := stepIndent(action)
	step = installStep{lines: slices.Clone(action), condition: gate}
	for i, line := range action {
		if value, ok := strings.CutPrefix(line, indent+"if:"); ok {
			step.condition = combineInstallCondition(gate, value)
			step.lines[i] = indent + "if: " + step.condition
			return step
		}
	}
	step.lines = slices.Insert(step.lines, 1, indent+"if: "+gate)
	return step
}
