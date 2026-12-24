package workflow

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// Only the launch has a command and bindings. Setup and durable capture
// are independent steps, even when their scripts mention agentic_execution.
type engineExecution struct {
	setup   []actions.Step
	header  launchHeader
	command string
	env     map[string]string
}

type launchHeader struct {
	name, timeout, comment string
}

func newLaunchHeader(data *EngineRun, name, toolComment string) launchHeader {
	return launchHeader{name, resolveExecutionStepTimeoutValue(data), toolComment}
}

func executionHeader(timeout, name, toolComment string) []string {
	header := []string{"      - name: " + name, "        id: agentic_execution"}
	if toolComment != "" {
		for line := range strings.SplitSeq(strings.TrimSuffix(toolComment, "\n"), "\n") {
			header = append(header, strings.TrimSuffix(line, "\r"))
		}
	}
	if timeout != "" {
		header = append(header, "        timeout-minutes: "+timeout)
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
	typed, deferred := e.prepared(main)
	var steps []GitHubActionStep
	for _, step := range typed {
		steps = append(steps, workflowyaml.EngineStep(step))
	}
	return append(steps, deferred...)
}

func (e engineExecution) prepared(main *mainLaunch) ([]actions.Step, []GitHubActionStep) {
	if e.header.name == "" && e.command == "" {
		return e.setup, nil
	}
	var first []launchBinding
	if main != nil {
		lines := strings.Split(e.command, "\n")
		lines = slices.Insert(lines, executionStartIndex(lines), componentExecutionEvidenceShellLines("agent", "started", agentExecutionEvidencePath)...)
		e.command = strings.Join(lines, "\n")
		first = main.bindings
		if len(first) > 0 {
			e.env = maps.Clone(e.env)
			for _, binding := range first {
				delete(e.env, binding.key)
			}
		}
	}
	h := e.header
	// Shell-form engine.command expressions cannot be treated as a single argv value.
	if strings.Contains(e.command, "${{") {
		header := executionHeader(h.timeout, h.name, h.comment)
		return e.setup, []GitHubActionStep{formatExecutionStep(header, e.command, e.env, first)}
	}
	step := actions.RunStep{Run: strings.TrimRight(e.command, "\n") + "\n"}
	step.ID, step.Name = "agentic_execution", h.name
	if h.comment != "" {
		step.Before = map[string]string{"timeout-minutes": strings.ReplaceAll(strings.TrimSpace(h.comment), "\n        ", "\n")}
	}
	if h.timeout != "" {
		if minutes, err := strconv.Atoi(h.timeout); err == nil && minutes > 0 {
			step.TimeoutMinutes = minutes
		} else {
			step.TimeoutMinutesExpression = actions.Literal(h.timeout)
		}
	}
	for _, binding := range first {
		step.SetEnv(binding.key, actions.Literal(binding.value))
	}
	for _, key := range sliceutil.SortedKeys(e.env) {
		value := strings.TrimSuffix(e.env[key], "\n")
		if strings.Contains(value, "\n") {
			value += "\n"
		}
		step.SetEnv(key, actions.Literal(value))
	}
	return append(e.setup, step), nil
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
