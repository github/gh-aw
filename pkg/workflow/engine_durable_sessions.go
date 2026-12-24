package workflow

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

func durableSessionDirectory(engine string) string {
	return path.Join(constants.TmpGhAwAgentDir, "durable-sessions", engine)
}

func sessionDurableFiles(engine string) []string {
	root := durableSessionDirectory(engine)
	var files []string
	switch engine {
	case "claude":
		files = append(files, path.Join(root, "session.json"), path.Join(root, "projects"), path.Join(root, "tasks"), path.Join(root, "todos"))
	case "codex":
		files = append(files, path.Join(root, "session.json"), path.Join(root, "sessions"), path.Join(root, "archived_sessions"))
	case "copilot":
		files = append(files, path.Join(root, "session.json"), path.Join(root, "session-state"))
	case "gemini":
		files = append(files, path.Join(root, "home/.gemini/tmp"), path.Join(root, "home/.gemini/projects.json"))
	case "agy":
		files = append(files, path.Join(root, "home/.gemini/antigravity-cli/conversations"))
	case "pi":
		files = append(files, path.Join(root, "session.jsonl"))
	}
	return files
}

func sessionDurableExecutionPlan(engine actionPinExecEngine, data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	if err := validateSessionDurable(engine.GetID(), data); err != nil {
		return nil, err
	}
	plan := &preparedDurablePlan{DurableExecutionPlan: &DurableExecutionPlan{Files: sessionDurableFiles(engine.GetID())}}
	if engine.GetID() == "copilot" {
		plan.capture = []actions.Step{durableSessionStep(engine.GetID(), "capture-copilot")}
	}
	plan.setup, plan.ExecutionSteps = engine.prepareExecution(data, logFile, pins).prepared(main)
	return plan, nil
}

func validateSessionDurable(id string, input engineInput) error {
	if id == "pi" && piSessionSettings(input).Enabled {
		return errors.New("pi durable execution owns session selection; remove engine.config.session")
	}
	config := engineSettings(input).EngineConfig()
	if config == nil || config.Durable == nil {
		return fmt.Errorf("engine %q durable execution requires engine.durable", id)
	}
	builtinPiDriver := id == "pi" && (config.Driver == "pi_agent_core_driver.cjs" || config.Driver == "pi_rpc_driver.cjs")
	if config.Command != "" || (config.Driver != "" && !builtinPiDriver) || config.HarnessScript != "" {
		return fmt.Errorf("engine %q durable execution does not support custom commands, drivers or harnesses", id)
	}
	if err := validateDurableSessionArgs(id, config.Args); err != nil {
		return err
	}
	if id == "copilot" {
		agent := getAgentConfig(engineSettings(input))
		if config.Env["COPILOT_HOME"] != "" || (agent != nil && agent.Env["COPILOT_HOME"] != "") {
			return errors.New("copilot durable execution cannot override COPILOT_HOME because it collects the native session directory")
		}
	}
	return nil
}

func validateDurableSessionArgs(engine string, args []string) error {
	var selectors []string
	switch engine {
	case "claude":
		selectors = []string{"--resume", "-r", "--continue", "-c", "--session-id", "--fork-session", "--no-session-persistence"}
	case "copilot":
		selectors = []string{"--resume", "-r", "--continue", "--session-id"}
	case "codex":
		selectors = []string{"resume", "fork", "--last", "--ephemeral"}
	case "pi":
		selectors = []string{"--session", "--session-dir", "--session-id", "--resume", "-r", "--continue", "-c", "--fork", "--no-session"}
	}
	for _, arg := range args {
		flag, _, _ := strings.Cut(arg, "=")
		if slices.Contains(selectors, flag) {
			return fmt.Errorf("engine %q durable execution owns session selection and persistence; remove %q from engine.args", engine, arg)
		}
	}
	return nil
}

func durableSessionStep(engine, operation string) actions.RunStep {
	step := actions.RunStep{Run: `node "${RUNNER_TEMP}/gh-aw/actions/durable_session.cjs" ` + operation}
	step.Name = "Scope Copilot session logs to current run"
	step.If = actions.Context("always() && steps.agentic_execution.outcome != '' && steps.agentic_execution.outcome != 'skipped'")
	if operation == "capture-copilot" {
		step.Name = "Collect Copilot durable session files"
		step.ID = "capture_durable_sessions"
	}
	step.SetEnv("GH_AW_DURABLE_ENGINE", actions.Literal(engine))
	step.SetEnv("GH_AW_DURABLE_FILES", actions.Literal(durableFilesJSON(sessionDurableFiles(engine))))
	step.SetEnv("GH_AW_DURABLE_SESSION_DIR", actions.Literal(durableSessionDirectory(engine)))
	step.SetEnv("GH_AW_DURABLE_RESUMED", actions.Context("steps.durable_checkpoint.outputs.restored == 'true' && 'true' || 'false'"))
	return step
}

func (e *ClaudeEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *ClaudeEngine) getDurableExecutionPlan(data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	return sessionDurableExecutionPlan(e, data, logFile, pins, main)
}

func (e *CodexEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *CodexEngine) getDurableExecutionPlan(data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	return sessionDurableExecutionPlan(e, data, logFile, pins, main)
}

func (e *CopilotEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *CopilotEngine) getDurableExecutionPlan(data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	return sessionDurableExecutionPlan(e, data, logFile, pins, main)
}

func (e *GeminiEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *GeminiEngine) getDurableExecutionPlan(data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	return sessionDurableExecutionPlan(e, data, logFile, pins, main)
}

func (e *AgyEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *AgyEngine) getDurableExecutionPlan(data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	return sessionDurableExecutionPlan(e, data, logFile, pins, main)
}

func (e *PiEngine) GetDurableExecutionPlan(data *WorkflowData, logFile string) (*DurableExecutionPlan, error) {
	return publicDurablePlan(e.getDurableExecutionPlan(NewMainEngineRun(data), logFile, actionPinServices{}, nil))
}

func (e *PiEngine) getDurableExecutionPlan(data *EngineRun, logFile string, pins actionPinServices, main *mainLaunch) (*preparedDurablePlan, error) {
	return sessionDurableExecutionPlan(e, data, logFile, pins, main)
}

func applyDurableSessionEnv(env map[string]string, data *EngineRun) {
	engine := data.EngineConfig().ID
	root := durableSessionDirectory(engine)
	env["GH_AW_DURABLE_ENGINE"] = engine
	env["GH_AW_DURABLE_SESSION_DIR"] = root
	switch engine {
	case "claude":
		env["CLAUDE_CONFIG_DIR"] = root
	case "codex":
		env["CODEX_HOME"] = root
	case "gemini":
		env["GEMINI_CLI_HOME"] = path.Join(root, "home")
	}
}
