package workflow

import (
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/shelltext"
)

// Only the launch has a command and bindings. Setup and durable capture
// are independent steps, even when their scripts mention agentic_execution.
type engineExecution struct {
	setup   installation
	header  actions.StepOptions
	command string
	env     map[string]string
}

func executionHeader(data *EngineRun, name, toolComment string) actions.StepOptions {
	header := actions.StepOptions{Name: name, ID: "agentic_execution"}
	if toolComment != "" {
		header.Before = map[string]string{"timeout-minutes": strings.TrimSuffix(toolComment, "\n")}
	}
	timeout := resolveExecutionStepTimeoutValue(data)
	if minutes, err := strconv.Atoi(timeout); err == nil {
		header.TimeoutMinutes = minutes
		header.TimeoutMinutesSet = true
	} else {
		header.TimeoutMinutesExpression = actions.Literal(timeout)
	}
	return header
}

type launchBinding struct {
	key, value string
}

func (b launchBinding) line() string {
	return strings.TrimSuffix(formatYAMLEnv("          ", b.key, b.value), "\n")
}

// A nil main launch preserves the public engine and detector output.
type mainLaunch struct {
	bindings []launchBinding
}

func newMainLaunch(data *WorkflowData) *mainLaunch {
	main := &mainLaunch{}
	for i, secret := range connectorAzureReaderSecrets(data) {
		main.bindings = append(main.bindings, launchBinding{connectorAzurePrivateDirEnv(i), "${{ " + connectorAzureDirectory(secret) + " }}"})
	}
	if systemPromptMode(data) != "" && lazySystemPromptSupported(data, false) {
		main.bindings = append(main.bindings,
			launchBinding{"GH_AW_SYSTEM_PROMPT_MODE", systemPromptAgentMode},
			launchBinding{"GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", systemPromptManifestDigest},
			launchBinding{"GH_AW_SYSTEM_PROMPT_ISOLATION", systemPromptIsolation(data, false)})
	}
	return main
}

func (e engineExecution) steps(main *mainLaunch) []GitHubActionStep {
	return e.prepared(main).actions()
}

func (e engineExecution) prepared(main *mainLaunch) installation {
	if e.header.ID == "" {
		return e.setup
	}
	step := actions.RunStep{StepOptions: e.header}
	if main != nil {
		lines := strings.Split(e.command, "\n")
		lines = slices.Insert(lines, executionStartIndex(lines), componentExecutionEvidenceShellLines("agent", "started", agentExecutionEvidencePath)...)
		e.command = strings.Join(lines, "\n")
		for _, binding := range main.bindings {
			setEngineStepEnv(&step, binding.key, binding.value)
		}
	}
	for _, key := range sliceutil.SortedKeys(e.env) {
		if _, exists := step.Env[key]; !exists {
			setEngineStepEnv(&step, key, e.env[key])
		}
	}
	step.Run = bindLaunchExpressions(&step, e.command) + "\n"
	return append(e.setup, installStep{typed: step})
}

// Keep values available to the host shell but out of the environment inherited
// by AWF and the agent, even on direct launches without a firewall.
func bindLaunchExpressions(step *actions.RunStep, command string) string {
	if !strings.Contains(command, "${{") {
		return command
	}
	var names []string
	index := 0
	bind := func(value string) string {
		key := "GH_AW_LAUNCH_VALUE_" + strconv.Itoa(index)
		for step.Env[key] != nil {
			index++
			key = "GH_AW_LAUNCH_VALUE_" + strconv.Itoa(index)
		}
		index++
		step.SetEnv(key, actions.Literal(value))
		names = append(names, key)
		return "${" + key + "}"
	}
	command = shelltext.BindLiteralHeredocs(command, bind)
	quotes := shelltext.ExpressionQuotes(command)
	var out strings.Builder
	last := 0
	for _, match := range conditions.ExpressionPattern.FindAllStringSubmatchIndex(command, -1) {
		start, end := match[0], match[1]
		out.WriteString(command[last:start])
		ref := bind(command[start:end])
		switch quotes[start] {
		case '"':
			out.WriteString(ref)
		case '\'':
			out.WriteString(`'"` + ref + `"'`)
		default:
			out.WriteString(`"` + ref + `"`)
		}
		last = end
	}
	if len(names) == 0 {
		return command
	}
	out.WriteString(command[last:])
	return "export -n " + strings.Join(names, " ") + "\n" + out.String()
}

// Keep the exit trap ahead of the marker. AWF startup retries use the
// evidence exports immediately before invocation to undo a failed start.
func executionStartIndex(lines []string) int {
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "GH_AW_AWF_ENGINE_NAME=") {
			return i
		}
	}
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line != "set -o pipefail" && line != "gh_aw_exit_code=0" && !strings.HasPrefix(line, "trap 'gh_aw_exit_code=") {
			return i
		}
	}
	return len(lines)
}

// Registered step-only adapters have no structured launch to decorate.
func (main *mainLaunch) legacySteps(steps []GitHubActionStep) []GitHubActionStep {
	steps = slices.Clone(steps)
	for i, step := range steps {
		if !slices.ContainsFunc(step, legacyLaunchID) {
			continue
		}
		step = slices.Clone(step)
		if run := slices.IndexFunc(step, func(line string) bool { return strings.TrimSpace(line) == "run: |" }); run >= 0 {
			start := run + 1 + executionStartIndex(step[run+1:])
			lines := componentExecutionEvidenceShellLines("agent", "started", agentExecutionEvidencePath)
			for j := range lines {
				lines[j] = "          " + lines[j]
			}
			step = slices.Insert(step, start, lines...)
		}
		for j, binding := range main.bindings {
			step = slices.DeleteFunc(step, func(line string) bool {
				return strings.HasPrefix(line, "          "+binding.key+":")
			})
			env := slices.Index(step, "        env:")
			if env < 0 {
				env = len(step)
				step = append(step, "        env:")
			}
			step = slices.Insert(step, env+1+j, binding.line())
		}
		steps[i] = step
	}
	return steps
}

func legacyLaunchID(line string) bool {
	// A literal block can contain the exact ID at a deeper indentation.
	if !strings.HasPrefix(line, "        id:") && !strings.HasPrefix(line, "      - id:") {
		return false
	}
	_, value, _ := strings.Cut(line, ":")
	value, _, _ = strings.Cut(value, " #")
	return strings.TrimSpace(value) == "agentic_execution"
}
