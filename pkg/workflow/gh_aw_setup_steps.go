package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var ghAwSetupLog = logger.New("workflow:gh_aw_setup_steps")

type ghAwSetupStepConfig struct {
	actionMode           ActionMode
	ifCondition          string
	cliVersion           string
	actionRepo           string
	fallbackActionRefTag string
	// actionRef, when set, is the already-resolved setup-cli reference.
	actionRef    string
	workflowData engineInput
	withFields   map[string]actions.Expression
	actionPins   actionPinServices
}

func generateGhAwSetupStep(config ghAwSetupStepConfig) (actions.Step, error) {
	ghAwSetupLog.Printf("Generating gh-aw setup step: action_mode=%s, action_repo=%s, cli_version=%s, with_field_count=%d",
		config.actionMode, config.actionRepo, config.cliVersion, len(config.withFields))
	if config.actionMode == ActionModeDev {
		ghAwSetupLog.Print("Using dev mode: build and install gh-aw CLI from source")
		step := actions.RunStep{StepOptions: installHeader("Build and install gh-aw CLI from source", config.ifCondition), Run: `gh extension remove aw || true
make build
gh extension install .
gh aw version
`}
		step.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
		return step, nil
	}

	// Pinning errors are non-fatal: we still emit a valid step with the fallback
	// action reference so compilation and workflow execution can continue.
	actionRef, pinErr := resolveGhAwSetupActionRef(config)
	if pinErr != nil {
		ghAwSetupLog.Printf("Action ref resolution returned non-fatal error: %v (using fallback ref %s)", pinErr, actionRef)
	} else {
		ghAwSetupLog.Printf("Resolved action ref: %s", actionRef)
	}
	step := actions.ActionStep{StepOptions: installHeader("Install gh-aw extension", config.ifCondition), Uses: actionRef}
	step.SetWith("version", actions.Literal(config.cliVersion))
	setRuntimeInputs(&step, config.withFields)
	return step, pinErr
}

// resolveGhAwSetupActionRef resolves the setup-cli action reference in priority order:
//  1. Use workflow-aware pin resolution when WorkflowData exists.
//  2. Otherwise use the static pin table (getActionPin) when available.
//  3. Otherwise fall back to repo@tag, then repo with no ref as a final fallback.
func resolveGhAwSetupActionRef(config ghAwSetupStepConfig) (reference string, err error) {
	defer func() {
		if config.actionPins.recordGeneratedRef != nil {
			config.actionPins.recordGeneratedRef(reference)
		}
	}()
	if config.actionRef != "" {
		return config.actionRef, nil
	}
	if config.actionPins.settings(config.workflowData) != nil {
		actionRef := fmt.Sprintf("%s@%s", config.actionRepo, config.cliVersion)
		pinnedRef, err := resolveActionPinWithPins(config.actionRepo, config.cliVersion, config.workflowData, true, config.actionPins)
		if err != nil {
			return actionRef, err
		}
		if pinnedRef != "" {
			ghAwSetupLog.Printf("Using workflow-aware action pin: %s", pinnedRef)
			return pinnedRef, nil
		}
		ghAwSetupLog.Printf("No workflow-aware pin available, falling back to repo@tag: %s", actionRef)
		return actionRef, nil
	}

	actionRef := getActionPin(config.actionRepo)
	if actionRef != "" {
		ghAwSetupLog.Printf("Using static action pin: %s", actionRef)
		return actionRef, nil
	}

	if config.fallbackActionRefTag != "" {
		fallback := fmt.Sprintf("%s@%s", config.actionRepo, config.fallbackActionRefTag)
		ghAwSetupLog.Printf("Using fallback action ref tag: %s", fallback)
		return fallback, nil
	}
	ghAwSetupLog.Printf("Using bare action repo (no ref): %s", config.actionRepo)
	return config.actionRepo, nil
}
