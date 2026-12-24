package workflow

import (
	"fmt"
	"maps"
	"regexp"
)

var durableDependencyVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?$`)

func (e *BehaviorDefinedEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *BehaviorDefinedEngine) durableInputs(run *EngineRun) (*BehaviorDefinedEngine, *EngineDurableDefinition, []string, error) {
	behavior := e.behavior()
	if behavior == nil || behavior.Durable == nil {
		_, err := e.BaseEngine.GetDurableExecutionPlan(nil, "")
		return nil, nil, nil, err
	}
	engine, durable, err := e.durableExecutionEngine(run)
	if err != nil {
		return nil, nil, nil, err
	}
	files, err := resolveDurableFilePaths(durable.Files, engine.definition.Behaviors.Execution.Env["GH_AW_DURABLE_CHECKPOINT"])
	if err != nil {
		return nil, nil, nil, fmt.Errorf("engine %q behaviors.durable.files: %w", e.GetID(), err)
	}
	for _, dependency := range durable.Installation {
		if dependency.PackageManager != "npm" || !durableDependencyVersion.MatchString(dependency.Version) ||
			dependency.PackageName == "" || dependency.VerifyCommand == "" {
			return nil, nil, nil, fmt.Errorf("engine %q behaviors.durable.installation requires npm dependencies with a literal pinned version, package-name and verify-command", e.GetID())
		}
		if err := validateNpmPackageName(dependency.PackageName); err != nil {
			return nil, nil, nil, fmt.Errorf("engine %q durable dependency: %w", e.GetID(), err)
		}
	}
	return engine, durable, files, nil
}

func (e *BehaviorDefinedEngine) getDurableExecutionPlan(run *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	engine, durable, files, err := e.durableInputs(run)
	if err != nil {
		return nil, err
	}
	plan := &preparedDurablePlan{DurableExecutionPlan: &DurableExecutionPlan{Files: files}}
	launch := engine.prepareExecution(run, logFile, pins)
	for _, dependency := range durable.Installation {
		depData := run.WithVersion(dependency.Version)
		depDefinition := deepCopyEngineDefinition(*engine.definition)
		depDefinition.Behaviors.Installation = &dependency
		depEngine, err := NewBehaviorDefinedEngine(&depDefinition)
		if err != nil {
			return nil, err
		}
		plan.installation = append(plan.installation, depEngine.getInstallationSteps(depData, pins)...)
	}
	plan.setup, plan.ExecutionSteps = launch.prepared(main)
	return plan, nil
}

func (e *BehaviorDefinedEngine) durableExecutionEngine(data *EngineRun) (*BehaviorDefinedEngine, *EngineDurableDefinition, error) {
	behavior := e.behavior()
	if behavior == nil || behavior.Durable == nil {
		return nil, nil, fmt.Errorf("engine %q does not support durable execution", e.GetID())
	}
	durable := behavior.Durable
	if durable.Execution == nil || durable.Execution.CommandName == "" {
		return nil, nil, fmt.Errorf("engine %q behaviors.durable requires execution.command-name and session files", e.GetID())
	}
	if durable.Execution.ProtectedSessionCapture != e.protectedSessionCaptureEnabled() {
		return nil, nil, fmt.Errorf("engine %q behaviors.durable.execution.protected-session-capture must match behaviors.execution.protected-session-capture so capture and publication use the same source", e.GetID())
	}
	if data == nil || data.EngineConfig() == nil {
		return nil, nil, fmt.Errorf("engine %q durable execution requires engine.durable", e.GetID())
	}
	config := data.EngineConfig()
	if config.Command != "" || config.Driver != "" || config.HarnessScript != "" {
		return nil, nil, fmt.Errorf("engine %q durable execution cannot be overridden by command, driver or harness", e.GetID())
	}
	env, err := durableExecutionEnv(data)
	if err != nil {
		return nil, nil, err
	}
	definition := deepCopyEngineDefinition(*e.definition)
	definition.Behaviors.Execution = definition.Behaviors.Durable.Execution
	definition.Behaviors.HarnessScript = durable.HarnessScript
	definition.Behaviors.Durable = nil
	if definition.Behaviors.Execution.Env == nil {
		definition.Behaviors.Execution.Env = make(map[string]string)
	}
	maps.Copy(definition.Behaviors.Execution.Env, env)
	engine, err := NewBehaviorDefinedEngine(&definition)
	if err != nil {
		return nil, nil, err
	}
	return engine, durable, nil
}

func resolveDurableFilePaths(declared []string, checkpoint string) ([]string, error) {
	files := make([]string, 0, len(declared))
	for _, file := range declared {
		if file == "$GH_AW_DURABLE_CHECKPOINT" {
			file = checkpoint
		}
		files = append(files, file)
	}
	return files, validateDurableFiles(files)
}
