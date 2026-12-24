package workflow

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

type DurableConfig = engine.DurableConfig

const durableStateDirectory = "/tmp/gh-aw/agent/durable"

type DurableExecutionPlan struct {
	Files             []string
	InstallationSteps []GitHubActionStep
	ExecutionSteps    []GitHubActionStep
}

type preparedDurablePlan struct {
	*DurableExecutionPlan
	installation installation
	setup        installation
	capture      []actions.Step
}

func (plan *preparedDurablePlan) setExecution(launch engineExecution, main *mainLaunch) {
	if main == nil {
		plan.ExecutionSteps = launch.steps(nil)
		return
	}
	plan.setup = launch.prepared(main)
}

func publicDurablePlan(plan *preparedDurablePlan, err error) (*DurableExecutionPlan, error) {
	if err != nil {
		return nil, err
	}
	result := &DurableExecutionPlan{Files: plan.Files, InstallationSteps: plan.installation.actions()}
	result.ExecutionSteps = plan.ExecutionSteps
	for _, step := range plan.capture {
		result.ExecutionSteps = append(result.ExecutionSteps, workflowyaml.EngineStep(step))
	}
	return result, nil
}

func durableWorkflowID(id, name string) string {
	if id == "" {
		id = name
	}
	return strings.ReplaceAll(stringutil.SanitizeForFilename(id), ".", "-")
}

func durableCheckpointName(data *EngineRun) string {
	// Preserve the checkpoint path contract used by imported native engines.
	return "pi-durable-" + durableWorkflowID(data.WorkflowID(), data.Name()) + ".json"
}

func (engines engineBinding) validateEngineDurable(data *WorkflowData, pins actionPinServices, authoredConcurrency string) error {
	if data.Engine == nil {
		return nil
	}
	if data.Engine.DurableError != nil {
		return data.Engine.DurableError
	}
	if data.Engine.Durable == nil {
		return nil
	}
	if data.Engine.Durable.RetentionDays < 1 || data.Engine.Durable.RetentionDays > 90 {
		return errors.New("engine.durable.retention-days must be an integer from 1 to 90")
	}
	if authoredConcurrency != "" || data.Engine.Concurrency.Group != "" {
		return errors.New("engine.durable manages workflow concurrency; remove explicit concurrency settings to serialize checkpoint publication")
	}
	if hasWorkflowCallTrigger(data.Triggers.YAML) || data.EffectiveTools().WorkQueue.HasPolicy() {
		return errors.New("engine.durable does not support workflow_call or work-queue workers; use a single workflow invocation")
	}
	engine, err := engines.getAgenticEngine(engineConfigID(data.Engine))
	if err != nil {
		return err
	}
	if imported, ok := engine.(*BehaviorDefinedEngine); ok {
		_, _, err := imported.durableInputs(pins.settings(data), pins)
		return err
	}
	if _, builtin := engine.(actionPinDurableEngine); builtin {
		return validateSessionDurable(engine.GetID(), workflowEngineSettings(data))
	}
	// Registered engines own their validation through the public plan hook.
	_, err = validatedDurablePlan(engine, data, pins)
	return err
}

func validatedDurablePlan(engine CodingAgentEngine, data *WorkflowData, pins actionPinServices) (*preparedDurablePlan, error) {
	plan, err := getEngineDurableExecutionPlanWithPins(engine, data, constants.AgentStdioLogPath, pins)
	if err != nil {
		return nil, err
	}
	if plan == nil || plan.DurableExecutionPlan == nil || (len(plan.setup) == 0 && len(plan.ExecutionSteps) == 0) {
		return nil, fmt.Errorf("engine %q returned an incomplete durable execution plan", engine.GetID())
	}
	if err := validateDurableFiles(plan.Files); err != nil {
		return nil, err
	}
	return plan, nil
}

func validateDurableFiles(files []string) error {
	if len(files) == 0 {
		return errors.New("durable execution requires engine-declared session files or directories")
	}
	for i, file := range files {
		if !strings.HasPrefix(file, constants.TmpGhAwAgentDir) || path.Clean(file) != file ||
			strings.ContainsAny(file, "\n\r\x00*?[]") || strings.Contains(file, "${{") ||
			file == durableStateDirectory || strings.HasPrefix(file, durableStateDirectory+"/bundle") {
			return fmt.Errorf("durable file %q must be an explicit path under /tmp/gh-aw/agent/, outside the artifact bundle", file)
		}
		for _, other := range files[:i] {
			if file == other || strings.HasPrefix(file, other+"/") || strings.HasPrefix(other, file+"/") {
				return fmt.Errorf("durable files must not overlap: %q and %q", other, file)
			}
		}
	}
	return nil
}

func durableExecutionEnv(data *EngineRun) (map[string]string, error) {
	if data.EngineConfig() == nil || data.EngineConfig().Durable == nil {
		return nil, errors.New("engine.durable is required for durable execution")
	}

	return map[string]string{
		"GH_AW_DURABLE_STORAGE":       "artifact",
		"GH_AW_DURABLE_DIR":           durableStateDirectory,
		"GH_AW_DURABLE_CHECKPOINT":    path.Join(durableStateDirectory, durableCheckpointName(data)),
		"GH_AW_DURABLE_RESUMED":       "${{ steps.durable_checkpoint.outputs.restored == 'true' && 'true' || 'false' }}",
		"GH_AW_DURABLE_PARENT_RUN_ID": "${{ steps.durable_checkpoint.outputs.parent-run-id }}",
	}, nil
}

func applyDurableExecutionEnv(env map[string]string, data *EngineRun) {
	if data.EngineConfig() == nil || data.EngineConfig().Durable == nil {
		return
	}
	durableEnv, err := durableExecutionEnv(data)
	if err != nil {
		panic(fmt.Sprintf("BUG: unvalidated durable configuration: %v", err))
	}
	maps.Copy(env, durableEnv)
	applyDurableSessionEnv(env, data)
}
