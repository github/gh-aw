package workflow

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// Only the launch has a command and bindings. Setup and durable capture
// are independent steps, even when their scripts mention agentic_execution.
type engineExecution struct {
	setup   installation
	header  actions.RunStep
	command string
	env     map[string]string
	values  *launchValues
}

func executionHeader(data *EngineRun, name, toolComment string) actions.RunStep {
	step := actions.RunStep{StepOptions: actions.StepOptions{Name: name, ID: "agentic_execution"}}
	if data == nil {
		return step
	}
	timeout := resolveExecutionStepTimeoutValue(data)
	if minutes, err := strconv.Atoi(timeout); err == nil && minutes >= 0 {
		step.TimeoutMinutes = minutes
		step.TimeoutMinutesSet = true
	} else {
		step.TimeoutMinutesExpression = actions.Literal(timeout)
	}
	if toolComment != "" {
		step.Before = map[string]string{"timeout-minutes": strings.TrimSuffix(toolComment, "\n")}
	}
	if hasLaunchAuthorText(data) {
		step = actions.WithAuthorText(step)
	}
	return step
}

func hasLaunchAuthorText(data *EngineRun) bool {
	if config := data.EngineConfig(); config != nil && (config.Command != "" || len(config.Args) != 0) {
		return true
	}
	if agent := getAgentConfig(data); agent != nil && (agent.Command != "" || len(agent.Args) != 0 || len(agent.Mounts) != 0) {
		return true
	}
	firewall := data.Network().Firewall
	return conditions.ContainsExpression(data.Budgets().MaxTurns) || (firewall != nil && len(firewall.Args) != 0)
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
	for i, secret := range connectorAzureReaderSecrets(workflowEngineSettings(data)) {
		main.bindings = append(main.bindings, launchBinding{connectorAzurePrivateDirEnv(i), "${{ " + connectorAzureDirectory(secret) + " }}"})
	}
	if systemPromptMode(data.WorkflowPolicy.Features) != "" && lazySystemPromptSupported(data, false) {
		main.bindings = append(main.bindings,
			launchBinding{"GH_AW_SYSTEM_PROMPT_MODE", systemPromptAgentMode},
			launchBinding{"GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", systemPromptManifestDigest},
			launchBinding{"GH_AW_SYSTEM_PROMPT_ISOLATION", systemPromptIsolation(data, false)})
	}
	return main
}

func (e engineExecution) steps(main *mainLaunch) []GitHubActionStep {
	if main != nil || e.header.ID == "" || len(e.header.Env) != 0 {
		return e.prepared(main).actions()
	}
	// The public API keeps the original env quoting and ordered trailing bindings.
	e.header.Run = e.values.finish(e.command, nil) + "\n"
	var bindings []launchBinding
	if e.values != nil {
		bindings = e.values.bindings
	}
	return append(e.setup.actions(), formatExecutionStep(workflowyaml.EngineStep(e.header), nil, e.env, bindings...))
}

func (e engineExecution) prepared(main *mainLaunch) installation {
	if e.header.ID == "" {
		return e.setup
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
	step := e.header
	for _, binding := range first {
		setEngineStepEnv(&step, binding.key, binding.value)
	}
	for _, key := range sliceutil.SortedKeys(e.env) {
		if step.Env[key] == nil {
			value := e.env[key]
			// The legacy asset producer quotes these for direct YAML insertion.
			if key == "GH_AW_ASSETS_BRANCH" || key == "GH_AW_ASSETS_ALLOWED_EXTS" {
				if decoded, err := strconv.Unquote(value); err == nil {
					value = decoded
				}
			}
			setEngineStepEnv(&step, key, value)
		}
	}
	if e.values != nil {
		for _, binding := range e.values.bindings {
			step.SetEnv(binding.key, actions.Literal(binding.value))
		}
	}
	step.Run = e.values.finish(e.command, nil) + "\n"
	return append(e.setup, installStep{typed: step})
}

// Bind only compiler-owned values. An env reference can read a sibling at
// shell runtime, but a compound expression needs the original Actions context.
func launchEnvReference(full string) (name string, compound bool) {
	expr, ok := actionslanguageservice.WrappedExpression(full)
	if !ok {
		return "", false
	}
	if path, ok := actionslanguageservice.Reference(expr); ok && len(path) == 2 && path[0] == "env" && conditions.SecretIdentifier(path[1]) {
		return path[1], false
	}
	for _, path := range actionslanguageservice.References(expr) {
		if len(path) > 0 && path[0] == "env" {
			return "", true
		}
	}
	return "", false
}

type launchValues struct {
	bindings []launchBinding
	reserved map[string]bool
	next     int
}

func newLaunchValues(run *EngineRun) *launchValues {
	v := &launchValues{reserved: make(map[string]bool)}
	if config := run.EngineConfig(); config != nil {
		for key := range config.Env {
			v.reserved[strings.ToUpper(key)] = true
		}
	}
	return v
}

func (v *launchValues) bind(full string) string {
	if name, compound := launchEnvReference(full); name != "" {
		return "${" + name + "}"
	} else if compound || v == nil {
		return full
	}
	key := "GH_AW_LAUNCH_VALUE_" + strconv.Itoa(v.next)
	for v.reserved[key] {
		v.next++
		key = "GH_AW_LAUNCH_VALUE_" + strconv.Itoa(v.next)
	}
	v.next++
	v.bindings = append(v.bindings, launchBinding{key, full})
	return "${" + key + "}"
}

func (v *launchValues) argument(value string) string {
	if v == nil {
		return shellEscapeArg(value)
	}
	return shellArgument(value, v.bind)
}

func (v *launchValues) interpolate(value string) (string, []string) {
	var names []string
	value = conditions.ExpressionPattern.ReplaceAllStringFunc(value, func(full string) string {
		ref := v.bind(full)
		if ref != full {
			names = append(names, ref[2:len(ref)-1])
		}
		return ref
	})
	return value, names
}

// Some engines supply a CLI fragment rather than argv. Only replace complete
// plain or simply quoted arguments. Never interpret a script or heredoc.
func simpleLaunchArgs(command string, bind func(string) string) string {
	if !strings.Contains(command, "${{") || strings.Contains(command, "<<") {
		return command
	}
	var out strings.Builder
	last := 0
	for _, match := range conditions.ExpressionPattern.FindAllStringSubmatchIndex(command, -1) {
		start, end := match[0], match[1]
		full := command[start:end]
		if start > 0 && end < len(command) && (command[start-1] == '"' || command[start-1] == '\'') && command[start-1] == command[end] {
			start--
			end++
		}
		if start > 0 && !strings.ContainsRune(" \t\n=", rune(command[start-1])) || end < len(command) && !strings.ContainsRune(" \t\n", rune(command[end])) {
			continue
		}
		if _, compound := launchEnvReference(full); compound {
			continue
		}
		out.WriteString(command[last:start])
		out.WriteString(`"` + bind(full) + `"`)
		last = end
	}
	out.WriteString(command[last:])
	return out.String()
}

func childShellArguments(command string) (string, string) {
	var args []string
	command = simpleLaunchArgs(command, func(full string) string {
		args = append(args, `"`+full+`"`)
		return "${" + strconv.Itoa(len(args)) + "}"
	})
	if len(args) == 0 {
		return command, ""
	}
	return command, " bash " + strings.Join(args, " ")
}

func (v *launchValues) finish(command string, env map[string]string) string {
	if v == nil || len(v.bindings) == 0 {
		return command
	}
	var names []string
	for _, binding := range v.bindings {
		if env != nil {
			env[binding.key] = binding.value
		}
		names = append(names, binding.key)
	}
	// The host shell expands these values; do not export them to the agent.
	return "export -n " + strings.Join(names, " ") + "\n" + command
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
