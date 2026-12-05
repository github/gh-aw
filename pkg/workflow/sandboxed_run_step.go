// This file implements sandboxed run steps.
//
// A custom `run:` step in pre-steps, steps, pre-agent-steps or post-steps opts
// into the Agent Workflow Firewall (AWF) by declaring a step-level `network:`
// and/or `sandbox:` key:
//
//	steps:
//	  - run: npm ci
//	    network:
//	      allowed: [node]
//	    sandbox:
//	      memory: 4g
//
// The compiler removes both keys and compiles them into an AWF config file
// (the same AWFConfigFile schema the agent step uses), passed through the step
// environment, plus a fixed GitHub Actions custom shell that runs the script
// inside AWF:
//
//	- run: npm ci
//	  shell: bash -c "umask 077 && d=$(mktemp -d ...) && trap 'rm -rf \"$d\"' EXIT && ... awf --config ... --home \"$d/home\" --mount ... -- \"$GH_AW_AWF_RUN\"" awf {0}
//	  env:
//	    GH_AW_AWF_CONFIG: '{"$schema":"...","network":{"allowDomains":[...]},...}'
//	    GH_AW_AWF_MOUNTS: ""
//	    GH_AW_AWF_RUN: cd "$GITHUB_WORKSPACE" && exec bash -e /tmp/gh-aw-sandboxed-run/step
//
// AWF only reads its config from a file (--config), so the shell writes the
// environment value to a file first. Each step stages its script and config in
// a private directory created with mktemp under RUNNER_TEMP, which is not
// mounted into any AWF sandbox, and removes it when AWF exits. The script is
// mounted read-only at a fixed container path. Because a --mount flag replaces
// the config mounts, user mounts are passed as --mount flags too. AWF runs with
// --home pointing at a fresh per-step directory, so the sandbox never sees the
// runner's real home directory, where AWF and other host tools are installed.

package workflow

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var sandboxedRunStepLog = logger.New("workflow:sandboxed_run_step")

// sandboxedRunStepSectionOrder lists step sections in agent job execution order.
var sandboxedRunStepSectionOrder = []string{"pre-steps", "steps", "pre-agent-steps", "post-steps"}

func hasSandboxedRunSteps(workflowData *WorkflowData) bool {
	if hasSandboxedAgentRunSteps(workflowData) {
		return true
	}
	if workflowData != nil {
		for _, raw := range workflowData.Jobs {
			job, ok := raw.(map[string]any)
			if ok && (containsSandboxedRunStep(job["pre-steps"]) || containsSandboxedRunStep(job["steps"])) {
				return true
			}
		}
	}
	return false
}

func hasSandboxedAgentRunSteps(workflowData *WorkflowData) bool {
	if workflowData == nil {
		return false
	}
	for _, section := range sandboxedRunStepSectionOrder {
		if workflowData.sandboxedRunStepSections[section] {
			return true
		}
	}
	return false
}

// sandboxedRunStepUnsafeChars are characters that cannot be embedded safely in a
// custom shell template (format placeholders, quoting, expansion, separators).
// Domains additionally allow the leading '*' wildcard.
const sandboxedRunStepUnsafeChars = "{}\"'`$\\ \t\n\r,;&|<>()?"

var sandboxedRunStepMemoryPattern = regexp.MustCompile(`^[0-9]+[bkmgBKMG]?$`)

// These variables must be overridden in the step environment, before the
// runner starts Bash, rather than only unset inside the shell body.
var sandboxedRunStepHostStartupEnvVarNames = []string{
	"BASH_ENV",
	"GLIBC_TUNABLES",
	"LD_AUDIT",
	"LD_LIBRARY_PATH",
	"LD_PRELOAD",
}

// sandboxedRunStepConfig is the step-level AWF configuration of a run step.
type sandboxedRunStepConfig struct {
	// HasNetwork is true when the step declares `network:`; otherwise the
	// "defaults" ecosystem is used (the top-level network: is not inherited).
	HasNetwork bool
	Allowed    []string
	Blocked    []string
	LogLevel   string
	Mounts     []string
	Memory     string
}

// isSandboxedRunStep reports whether a raw step map opts into AWF.
func isSandboxedRunStep(step map[string]any) bool {
	_, hasNetwork := step["network"]
	_, hasSandbox := step["sandbox"]
	return hasNetwork || hasSandbox
}

// expandSandboxedRunSteps rewrites sandboxed run steps in a raw step list into
// plain run steps with an AWF custom shell. Other steps are returned unchanged.
func expandSandboxedRunSteps(steps []any, sectionName string, workflowData *WorkflowData) ([]any, error) {
	return expandSandboxedRunStepsWithJobContext(steps, sectionName, workflowData, nil)
}

func expandSandboxedRunStepsWithJobContext(steps []any, sectionName string, workflowData *WorkflowData, jobConfig map[string]any) ([]any, error) {
	result := make([]any, 0, len(steps))
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if ok && containsSandboxedRunStep(step["parallel"]) {
			return nil, fmt.Errorf("%s[%d]: %w", sectionName, i, NewValidationError("parallel", "", "sandboxed run steps cannot run inside a 'parallel' group",
				"AWF runs one sandbox at a time, so sandboxed run steps must run sequentially. Move the step with 'network'/'sandbox' out of the 'parallel' group."))
		}
		if !ok || !isSandboxedRunStep(step) {
			result = append(result, raw)
			continue
		}
		workflowData.sandboxedRunStepCounter++
		expanded, err := expandSandboxedRunStep(step, workflowData, workflowData.sandboxedRunStepCounter, jobConfig)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", sectionName, i, err)
		}
		if workflowData.sandboxedRunStepSections == nil {
			workflowData.sandboxedRunStepSections = make(map[string]bool)
		}
		workflowData.sandboxedRunStepSections[sectionName] = true
		sandboxedRunStepLog.Printf("Expanded sandboxed run step %d in %s", i, sectionName)
		result = append(result, expanded)
	}
	return result, nil
}

// containsSandboxedRunStep reports whether a raw `parallel:` group contains a
// sandboxed run step, including in nested groups.
func containsSandboxedRunStep(group any) bool {
	steps, ok := group.([]any)
	if !ok {
		return false
	}
	for _, raw := range steps {
		step, ok := raw.(map[string]any)
		if ok && (isSandboxedRunStep(step) || containsSandboxedRunStep(step["parallel"])) {
			return true
		}
	}
	return false
}

func expandSandboxedRunStep(step map[string]any, workflowData *WorkflowData, stepIndex int, jobConfig map[string]any) (map[string]any, error) {
	if _, hasUses := step["uses"]; hasUses {
		return nil, NewValidationError("network", "uses", "step-level 'network' and 'sandbox' are only supported on 'run' steps",
			"Remove 'network'/'sandbox' from the 'uses' step, or replace it with a 'run' step.")
	}
	// AWF uses fixed container and network names, so only one sandbox can
	// run at a time on a runner.
	if background, hasBackground := step["background"]; hasBackground && background != false {
		return nil, NewValidationError("background", fmt.Sprint(background), "sandboxed run steps cannot run in the background",
			"AWF runs one sandbox at a time, so sandboxed run steps must run sequentially. Remove 'background' from the step with 'network'/'sandbox'.")
	}
	firewallConfig := getFirewallConfig(workflowData)
	if !awfSupportsHome(firewallConfig) {
		effectiveVersion := string(constants.DefaultFirewallVersion)
		if firewallConfig != nil && firewallConfig.Version != "" {
			effectiveVersion = firewallConfig.Version
		}
		return nil, NewValidationError("sandbox.agent.version", effectiveVersion,
			fmt.Sprintf("sandboxed run steps require AWF %s or newer (for --home)", constants.AWFHomeMinVersion),
			fmt.Sprintf("The effective AWF version is %s. Set sandbox.agent.version or network.firewall.version to %s or newer, or remove 'network'/'sandbox' from the run step.", effectiveVersion, constants.AWFHomeMinVersion))
	}
	if isArcDindTopology(workflowData) {
		return nil, NewValidationError("runner.topology", string(RunnerTopologyArcDind), "sandboxed run steps are not supported on ARC/DinD runners",
			"AWF --home, which isolates sandboxed run steps from the runner home directory, requires a Compose agent without ARC/DinD. Remove 'network'/'sandbox' from the run step or use a non-ARC runner.")
	}
	if _, ok := step["run"].(string); !ok {
		return nil, NewValidationError("run", "", "a step with 'network' or 'sandbox' must define a 'run' script",
			"Add a 'run:' script to the step, for example:\n  - run: npm ci\n    network:\n      allowed: [node]")
	}
	cfg, err := parseSandboxedRunStepConfig(step)
	if err != nil {
		return nil, err
	}
	innerShell, _ := step["shell"].(string)
	workingDir, _ := step["working-directory"].(string)
	command, err := buildSandboxedRunStepCommand(innerShell, workingDir)
	if err != nil {
		return nil, err
	}
	configJSON, err := buildSandboxedRunStepAWFConfig(cfg, workflowData, jobConfig, step)
	if err != nil {
		return nil, err
	}
	mounts := buildSandboxedRunStepMountArgs(cfg.Mounts)
	// These values are emitted as env values, which Actions evaluates before
	// they reach a shell, so an expression here would be interpolated into a
	// shell command.
	for name, value := range map[string]string{sandboxedRunStepCommandEnv: command, sandboxedRunStepConfigEnv: configJSON, sandboxedRunStepMountsEnv: mounts} {
		if strings.Contains(value, "${{") {
			return nil, NewValidationError("env."+name, value, "sandboxed run step settings must not contain GitHub Actions expressions",
				"Use literal values for shell, working-directory, network and sandbox settings. Pass dynamic data to the script through env: and read it as $VAR.")
		}
	}
	env, err := buildSandboxedRunStepEnv(step, configJSON, command, mounts, stepIndex)
	if err != nil {
		return nil, err
	}
	expanded := make(map[string]any, len(step)+1)
	for k, v := range step {
		if k != "network" && k != "sandbox" && k != "working-directory" {
			expanded[k] = v
		}
	}
	expanded["shell"] = sandboxedRunStepShell()
	expanded["env"] = env
	return expanded, nil
}

func parseSandboxedRunStepConfig(step map[string]any) (*sandboxedRunStepConfig, error) {
	cfg := &sandboxedRunStepConfig{}
	if raw, ok := step["network"]; ok {
		cfg.HasNetwork = true
		if err := parseSandboxedRunStepNetwork(raw, cfg); err != nil {
			return nil, err
		}
	}
	if raw, ok := step["sandbox"]; ok {
		if err := parseSandboxedRunStepSandbox(raw, cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func parseSandboxedRunStepNetwork(raw any, cfg *sandboxedRunStepConfig) error {
	if raw == nil {
		return nil
	}
	network, ok := raw.(map[string]any)
	if !ok {
		return NewValidationError("network", fmt.Sprintf("%v", raw), "step-level 'network' must be an object",
			"Use an object, for example:\n  network:\n    allowed: [defaults, python]")
	}
	var err error
	for key, value := range network {
		switch key {
		case "allowed":
			cfg.Allowed, err = parseSandboxedRunStepStringList("network.allowed", value)
		case "blocked":
			cfg.Blocked, err = parseSandboxedRunStepStringList("network.blocked", value)
		case "firewall":
			cfg.LogLevel, err = parseSandboxedRunStepFirewall(value)
		default:
			err = NewValidationError("network."+key, "", "unknown step-level network field",
				"Supported step-level network fields are: allowed, blocked, firewall.")
		}
		if err != nil {
			return err
		}
	}
	for i, domain := range cfg.Allowed {
		if err := validateSandboxedRunStepDomain(fmt.Sprintf("network.allowed[%d]", i), domain); err != nil {
			return err
		}
	}
	for i, domain := range cfg.Blocked {
		if err := validateSandboxedRunStepDomain(fmt.Sprintf("network.blocked[%d]", i), domain); err != nil {
			return err
		}
	}
	return nil
}

func parseSandboxedRunStepFirewall(raw any) (string, error) {
	firewall, ok := raw.(map[string]any)
	if !ok {
		return "", NewValidationError("network.firewall", fmt.Sprintf("%v", raw), "step-level 'network.firewall' must be an object",
			"Use an object, for example:\n  firewall:\n    log-level: debug")
	}
	logLevel := ""
	for key, value := range firewall {
		if key != "log-level" {
			return "", NewValidationError("network.firewall."+key, "", "unknown step-level firewall field",
				"The only supported step-level firewall field is: log-level.")
		}
		level, ok := value.(string)
		if !ok {
			return "", NewValidationError("network.firewall.log-level", fmt.Sprintf("%v", value), "log-level must be a string",
				"Use one of: debug, info, warn, error.")
		}
		if err := ValidateLogLevel(level); err != nil {
			return "", fmt.Errorf("network.firewall.log-level: %w", err)
		}
		logLevel = level
	}
	return logLevel, nil
}

func parseSandboxedRunStepSandbox(raw any, cfg *sandboxedRunStepConfig) error {
	if raw == nil {
		return nil
	}
	sandbox, ok := raw.(map[string]any)
	if !ok {
		return NewValidationError("sandbox", fmt.Sprintf("%v", raw), "step-level 'sandbox' must be an object",
			"Use an object, for example:\n  sandbox:\n    memory: 4g")
	}
	for key, value := range sandbox {
		switch key {
		case "mounts":
			mounts, err := parseSandboxedRunStepStringList("sandbox.mounts", value)
			if err != nil {
				return err
			}
			for i, mount := range mounts {
				if err := validateSandboxedRunStepMount(fmt.Sprintf("sandbox.mounts[%d]", i), mount); err != nil {
					return err
				}
			}
			if len(mounts) > 0 {
				return NewValidationError("sandbox.mounts", "", "custom sandbox mounts are temporarily disabled because path-based checks cannot reliably rule out Docker socket aliases",
					"Keep input and output files in the workspace or /tmp/gh-aw. Do not mount host paths until AWF can provide race-free socket-alias protection.")
			}
			cfg.Mounts = mounts
		case "memory":
			memory, ok := value.(string)
			if !ok || !sandboxedRunStepMemoryPattern.MatchString(memory) {
				return NewValidationError("sandbox.memory", fmt.Sprintf("%v", value), "memory must be a size such as '512m' or '4g'",
					"Use a quoted size with an optional b, k, m or g suffix, for example: memory: 4g")
			}
			cfg.Memory = memory
		default:
			return NewValidationError("sandbox."+key, "", "unknown step-level sandbox field",
				"Supported step-level sandbox fields are: mounts, memory.")
		}
	}
	return nil
}

func parseSandboxedRunStepStringList(field string, raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, NewValidationError(field, fmt.Sprintf("%v", raw), field+" must be an array of strings",
			"Use a YAML list, for example: ["+exampleForSandboxedRunStepField(field)+"]")
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok || s == "" {
			return nil, NewValidationError(field, fmt.Sprintf("%v", item), field+" entries must be non-empty strings",
				"Use a YAML list, for example: ["+exampleForSandboxedRunStepField(field)+"]")
		}
		values = append(values, s)
	}
	return values, nil
}

func exampleForSandboxedRunStepField(field string) string {
	if field == "sandbox.mounts" {
		return "/opt/cache:/opt/cache:ro"
	}
	return "defaults, example.com"
}

func validateSandboxedRunStepDomain(field, domain string) error {
	if domain == "*" {
		return NewValidationError(field, domain, "step-level network does not support the allow-all wildcard '*'",
			"Remove 'network' from the step to run it without the firewall, or list the domains it needs.")
	}
	if strings.ContainsAny(domain, sandboxedRunStepUnsafeChars) {
		return NewValidationError(field, domain, "domain contains characters that are not allowed in a step-level network list",
			"Use a plain domain name (e.g., 'example.com' or '*.example.com') or an ecosystem identifier (e.g., 'python').")
	}
	if isEcosystemIdentifier(domain) {
		if isKnownEcosystemIdentifier(domain) {
			return nil
		}
		return NewValidationError(field, domain, fmt.Sprintf("'%s' is not a valid ecosystem identifier", domain),
			"Use a valid ecosystem identifier or a domain name containing a dot (e.g., 'example.com').\n\nValid ecosystem identifiers: "+strings.Join(getValidEcosystemIdentifiers(), ", "))
	}
	if err := validateDomainPattern(domain); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	return nil
}

func validateSandboxedRunStepMount(field, mount string) error {
	parts := strings.Split(mount, ":")
	validMode := len(parts) == 2 || (len(parts) == 3 && (parts[2] == "ro" || parts[2] == "rw"))
	if strings.ContainsAny(mount, sandboxedRunStepUnsafeChars+"*") || !validMode ||
		!isCanonicalSandboxedRunStepMountPath(parts[0]) || !isCanonicalSandboxedRunStepMountPath(parts[1]) {
		return NewValidationError(field, mount, "mount must be 'host-path:container-path[:ro|rw]' with canonical absolute literal paths other than /",
			"Use a literal absolute path without spaces, quotes, expressions, '.' or '..' segments, or trailing slashes, for example: /opt/cache:/opt/cache:ro")
	}
	source, target := parts[0], parts[1]
	for _, socket := range modelRoutingDockerSocketPaths {
		if mountPathsOverlap(source, socket) {
			return NewValidationError(field, mount, "mount exposes the host Docker socket, which would let the step bypass the firewall",
				"Mount a narrower host directory that does not contain "+socket+".")
		}
	}
	if mountPathsOverlap(target, sandboxedRunStepContainerDir) {
		return NewValidationError(field, mount, "mount overlaps "+sandboxedRunStepContainerDir+", which is reserved for the sandboxed step script",
			"Use a container path outside "+sandboxedRunStepContainerDir+".")
	}
	return nil
}

// isCanonicalSandboxedRunStepMountPath reports whether p is a clean absolute
// path other than the root, so prefix checks cannot be bypassed with '.', '..'
// or repeated slashes.
func isCanonicalSandboxedRunStepMountPath(p string) bool {
	return strings.HasPrefix(p, "/") && p != "/" && path.Clean(p) == p
}

const (
	// sandboxedRunStepContainerDir is the sandbox directory where the step
	// script is mounted read-only.
	sandboxedRunStepContainerDir = "/tmp/gh-aw-sandboxed-run"
	// sandboxedRunStepAWFPath is the runner-side AWF binary installed outside
	// paths mounted into the sandbox.
	sandboxedRunStepAWFPath = "$RUNNER_TEMP/gh-aw-sandboxed-run-awf/bin/awf"
	// sandboxedRunStepScript is the step script path inside AWF.
	sandboxedRunStepScript = sandboxedRunStepContainerDir + "/step"
	// sandboxedRunStepConfigEnv carries the AWF config JSON to the custom shell.
	sandboxedRunStepConfigEnv = "GH_AW_AWF_CONFIG"
	// sandboxedRunStepCommandEnv carries the command AWF runs inside the sandbox.
	sandboxedRunStepCommandEnv = "GH_AW_AWF_RUN"
	// sandboxedRunStepMountsEnv carries the user mounts as AWF --mount flags.
	sandboxedRunStepMountsEnv = "GH_AW_AWF_MOUNTS"
	// sandboxedRunStepIndexEnv identifies this invocation to the host-side activity recorder.
	sandboxedRunStepIndexEnv = "GH_AW_AWF_STEP_INDEX"
	// sandboxedRunStepEventArtifact is the metadata-only trace included in the agent artifact.
	sandboxedRunStepEventArtifact = constants.TmpGhAwDirSlash + "sandboxed-run-steps.jsonl"
)

// sandboxedRunStepShell is the custom shell shared by every sandboxed run step.
// It must not contain braces besides {0}, which the runner replaces with the
// script path.
//
// The script and config are staged in a fresh mktemp directory under
// RUNNER_TEMP, created with umask 077, so no other path is followed and
// nothing is visible to the agent sandbox, which mounts /tmp/gh-aw. The
// directory also holds the fresh home passed to AWF --home and Docker config.
// AWF is not exec'd so the EXIT trap removes the directory; bash keeps AWF's
// exit status.
// $GH_AW_AWF_MOUNTS is split into words with globbing disabled; the compiler
// only emits mounts without whitespace or glob characters.
func sandboxedRunStepShell() string {
	hostEnvToClear := append(slices.Clone(otlpSandboxExcludedEnvVarNames), sandboxedRunStepHostPolicyEnvVarNames...)
	hostEnvToClear = append(hostEnvToClear, sandboxedRunStepHostStartupEnvVarNames...)
	return fmt.Sprintf(`/bin/bash -c "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin; export PATH; unset %[1]s; umask 077; start=$(/usr/bin/date +%%s%%3N); d=; trap 'status=$?; end=$(/usr/bin/date +%%s%%3N); duration=$((end-start)); if [[ -d \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\" && ! -L \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\" ]]; then printf \"%%s\\t%%s\\n\" \"$status\" \"$duration\" > \"$RUNNER_TEMP/gh-aw-sandboxed-run-events/step-$%[7]s.tsv\"; fi; [ -z \"$d\" ] || rm -rf \"$d\"; exit \"$status\"' EXIT; d=$(mktemp -d \"$RUNNER_TEMP/gh-aw-sandboxed-run.XXXXXX\") && mkdir \"$d/home\" \"$d/docker\" && DOCKER_CONFIG=\"$d/docker\" && export DOCKER_CONFIG && cp \"$1\" \"$d/step\" && printf '%%s' \"$%[2]s\" > \"$d/config.json\" && set -f && \"%[3]s\" --config \"$d/config.json\" --home \"$d/home\" --mount \"$d/step:%[4]s:ro\" $%[5]s -- \"$%[6]s\"" awf {0}`,
		strings.Join(hostEnvToClear, " "), sandboxedRunStepConfigEnv, sandboxedRunStepAWFPath, sandboxedRunStepScript, sandboxedRunStepMountsEnv, sandboxedRunStepCommandEnv, sandboxedRunStepIndexEnv)
}

// buildSandboxedRunStepMountArgs returns the user mounts as sorted AWF --mount
// flags for $GH_AW_AWF_MOUNTS.
func buildSandboxedRunStepMountArgs(mounts []string) string {
	sorted := slices.Clone(mounts)
	slices.Sort(sorted)
	args := make([]string, 0, len(sorted))
	for _, mount := range sorted {
		args = append(args, "--mount "+mount)
	}
	return strings.Join(args, " ")
}

// sandboxedRunStepInnerShell maps the step's original shell to the command AWF
// runs on the copied script. Without a shell the runner default on Linux
// (bash -e {0}) is preserved.
func sandboxedRunStepInnerShell(shell string) (string, error) {
	template := strings.TrimSpace(shell)
	switch template {
	case "":
		template = "bash -e {0}"
	case "bash":
		template = "bash --noprofile --norc -eo pipefail {0}"
	case "sh":
		template = "sh -e {0}"
	case "python":
		template = "python {0}"
	case "pwsh", "powershell", "cmd":
		return "", NewValidationError("shell", shell, "sandboxed run steps only support Linux shells",
			"Use bash, sh, python, or a custom shell template containing {0}.")
	default:
		if !strings.Contains(template, "{0}") || strings.ContainsAny(template, "\n\r") {
			return "", NewValidationError("shell", shell, "custom shell for a sandboxed run step must be a single-line template containing {0}",
				"Use a template such as: shell: perl {0}")
		}
		// The template is emitted in an env value, which Actions evaluates
		// (unlike the step's shell field), and AWF runs it with bash -c.
		if strings.ContainsAny(strings.ReplaceAll(template, "{0}", ""), "{}$`") {
			return "", NewValidationError("shell", shell, "custom shell for a sandboxed run step must not contain expressions, '$', backticks or braces other than {0}",
				"Use a literal template such as: shell: perl {0}. Pass dynamic data to the script through env: instead.")
		}
	}
	return strings.ReplaceAll(template, "{0}", sandboxedRunStepScript), nil
}

// sandboxedRunStepWorkdirCommand returns the `cd` prefix that restores the
// step's working directory inside AWF (whose default working directory is HOME).
func sandboxedRunStepWorkdirCommand(workingDir string) (string, error) {
	if strings.ContainsAny(workingDir, "{}\"'`$\\\n\r") {
		return "", NewValidationError("working-directory", workingDir, "sandboxed run steps require a literal working-directory",
			"Use a literal path relative to the workspace (e.g., 'packages/app') without expressions or quotes.")
	}
	switch {
	case workingDir == "" || workingDir == ".":
		return `cd "$GITHUB_WORKSPACE"`, nil
	case strings.HasPrefix(workingDir, "/"):
		return `cd "` + workingDir + `"`, nil
	default:
		return `cd "$GITHUB_WORKSPACE/` + strings.TrimPrefix(workingDir, "./") + `"`, nil
	}
}

// buildSandboxedRunStepCommand returns the command AWF runs inside the sandbox.
func buildSandboxedRunStepCommand(innerShell, workingDir string) (string, error) {
	inner, err := sandboxedRunStepInnerShell(innerShell)
	if err != nil {
		return "", err
	}
	cd, err := sandboxedRunStepWorkdirCommand(workingDir)
	if err != nil {
		return "", err
	}
	return cd + " && exec " + inner, nil
}

// sandboxedRunStepExcludedEnvVarNames lists host variables that must not reach
// the sandboxed script: host-only temp paths, the compiler's own variables, the
// Actions OIDC request credentials, and OTLP endpoints/headers. It also excludes
// credential-bearing workflow and job env values unless the step explicitly
// rebinds that variable.
func sandboxedRunStepExcludedEnvVarNames(workflowData *WorkflowData, jobConfig map[string]any, step map[string]any) []string {
	names := append(slices.Clone(awfHostRuntimeTmpEnvVarNames),
		sandboxedRunStepConfigEnv, sandboxedRunStepCommandEnv, sandboxedRunStepMountsEnv, sandboxedRunStepIndexEnv,
		"ACTIONS_ID_TOKEN_REQUEST_URL", "ACTIONS_ID_TOKEN_REQUEST_TOKEN", "ACTIONS_RUNTIME_TOKEN", "DOCKER_CONFIG")
	names = append(names, sandboxedRunStepHostStartupEnvVarNames...)
	names = append(names, otlpSandboxExcludedEnvVarNames...)
	names = append(names, sandboxedRunStepHostPolicyEnvVarNames...)

	stepEnv, _ := step["env"].(map[string]any)
	inheritedEnv := make(map[string]any)
	if workflowData != nil {
		maps.Copy(inheritedEnv, parseEnvYAMLSection(workflowData.Env))
	}
	jobEnv, _ := jobConfig["env"].(map[string]any)
	for name, value := range jobEnv {
		if value != nil {
			inheritedEnv[name] = value
		}
	}
	strategy, _ := jobConfig["strategy"].(map[string]any)
	matrix, hasMatrix := strategy["matrix"]
	matrixSensitive := !hasMatrix || sandboxedRunStepMatrixSensitive(matrix)
	for name, value := range inheritedEnv {
		text := marshalEnvValue(value)
		if stepEnv[name] == nil && (sandboxedRunStepSensitiveValue(text) ||
			(matrixSensitive && sandboxedRunStepReferencesContext(text, "matrix"))) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func sandboxedRunStepReferencesContext(value, context string) bool {
	for _, path := range interpolationReferences(value) {
		if referenceHasPrefix(path, []string{context}) {
			return true
		}
	}
	return false
}

func sandboxedRunStepSensitiveValue(value string) bool {
	return valueUsesCredentialReference(value) || ContainsJobOutputExpr(value) ||
		sandboxedRunStepReferencesContext(value, "env")
}

func sandboxedRunStepMatrixSensitive(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		for _, item := range value {
			if sandboxedRunStepMatrixSensitive(item) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if sandboxedRunStepMatrixSensitive(item) {
				return true
			}
		}
	default:
		text := marshalEnvValue(value)
		return sandboxedRunStepSensitiveValue(text) || sandboxedRunStepReferencesContext(text, "matrix")
	}
	return false
}

// buildSandboxedRunStepAWFConfig builds the AWF config JSON for a sandboxed run
// step with the same types and helpers as the agent step config.
func buildSandboxedRunStepAWFConfig(cfg *sandboxedRunStepConfig, workflowData *WorkflowData, jobConfig map[string]any, step map[string]any) (string, error) {
	firewallConfig := getFirewallConfig(workflowData)

	allowed := GetAllowedDomains(&NetworkPermissions{Allowed: cfg.Allowed})
	if !cfg.HasNetwork {
		allowed = GetAllowedDomains(nil)
	}
	network := &AWFNetworkConfig{AllowDomains: buildAWFAllowDomains(allowed)}
	if blocked := GetBlockedDomains(&NetworkPermissions{Blocked: cfg.Blocked}); len(blocked) > 0 {
		network.BlockDomains = blocked
	}

	// Mounts are passed as --mount flags by the shell (see sandboxedRunStepShell).
	imageTag, images := resolveAWFContainerImages(workflowData, firewallConfig)
	container := &AWFContainerConfig{
		ImageTag:    imageTag,
		Images:      images,
		MemoryLimit: cfg.Memory,
	}

	// AWF --home (required above) postdates excludeEnv, so it is always supported.
	environment := &AWFEnvironmentConfig{EnvAll: true, ExcludeEnv: sandboxedRunStepExcludedEnvVarNames(workflowData, jobConfig, step)}

	awfConfig := &AWFConfigFile{
		Schema:      buildAWFConfigSchemaURL(firewallConfig),
		Network:     network,
		Container:   container,
		Environment: environment,
	}
	if cfg.LogLevel != "" {
		awfConfig.Logging = &AWFLoggingConfig{LogLevel: cfg.LogLevel}
	}
	return marshalAWFConfigJSON(awfConfig, workflowData)
}

// buildSandboxedRunStepEnv merges the AWF config, sandbox command and mount
// flags into the step's env without overriding user-defined variables. The
// mounts variable is always set, even when empty, so a job-level or GITHUB_ENV
// value cannot add mounts.
func buildSandboxedRunStepEnv(step map[string]any, configJSON, command, mounts string, stepIndex int) (map[string]any, error) {
	env := make(map[string]any)
	if raw, ok := step["env"]; ok && raw != nil {
		userEnv, ok := raw.(map[string]any)
		if !ok {
			return nil, NewValidationError("env", fmt.Sprintf("%v", raw), "step 'env' must be a mapping",
				"Use a YAML mapping, for example:\n  env:\n    NODE_ENV: test")
		}
		maps.Copy(env, userEnv)
	}
	reserved := append([]string{sandboxedRunStepConfigEnv, sandboxedRunStepCommandEnv, sandboxedRunStepMountsEnv, sandboxedRunStepIndexEnv}, sandboxedRunStepHostStartupEnvVarNames...)
	for _, name := range reserved {
		if _, exists := env[name]; exists {
			return nil, NewValidationError("env."+name, "", "this environment variable is reserved for sandboxed run steps",
				"Rename the variable; "+name+" is set by the compiler.")
		}
	}
	env[sandboxedRunStepConfigEnv] = configJSON
	env[sandboxedRunStepCommandEnv] = command
	env[sandboxedRunStepMountsEnv] = mounts
	env[sandboxedRunStepIndexEnv] = fmt.Sprintf("%06d", stepIndex)
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		env[name] = ""
	}
	return env, nil
}

// injectSandboxedRunAWFInstall prepends a private rootless AWF install step to
// the earliest step section (in execution order) that contains a sandboxed run
// step. The dedicated install is not shared with the agent's AWF executable.
func injectSandboxedRunAWFInstall(workflowData *WorkflowData) error {
	if len(workflowData.sandboxedRunStepSections) == 0 {
		return nil
	}
	install, err := sandboxedRunAWFInstallStep(workflowData)
	if err != nil {
		return err
	}
	for _, section := range sandboxedRunStepSectionOrder {
		if !workflowData.sandboxedRunStepSections[section] {
			continue
		}
		target := sandboxedRunStepSectionYAML(workflowData, section)
		if *target == "" {
			return fmt.Errorf("cannot inject private AWF install step into %s: sandboxed run steps from imported engine prerequisites are emitted in separate jobs", section)
		}
		header, body, found := strings.Cut(*target, "\n")
		if !found || !strings.HasSuffix(strings.TrimSpace(header), ":") {
			return fmt.Errorf("internal error: unexpected %s YAML layout for AWF install injection", section)
		}
		installLines := make([]string, len(install))
		for i, line := range install {
			installLines[i] = strings.TrimPrefix(line, "      ")
		}
		*target = header + "\n" + strings.Join(installLines, "\n") + "\n" + body
		sandboxedRunStepLog.Printf("Injected AWF install step into %s", section)
		return nil
	}
	return nil
}

// sandboxedRunAWFInstallStep returns the private AWF install step used only by
// sandboxed run steps in agent and custom jobs.
func sandboxedRunAWFInstallStep(workflowData *WorkflowData) (GitHubActionStep, error) {
	firewallConfig := getFirewallConfig(workflowData)
	version := ""
	if firewallConfig != nil {
		version = firewallConfig.Version
	}
	installCfg := &AgentSandboxConfig{Runtime: AgentRuntimeDocker}
	if agentConfig := getAgentConfig(workflowData); agentConfig != nil {
		installCfg.ChecksumsSHA256 = agentConfig.ChecksumsSHA256
	}
	install := generateSandboxedRunAWFInstallationStep(version, installCfg)
	return install, nil
}

func sandboxedRunStepSectionYAML(workflowData *WorkflowData, section string) *string {
	switch section {
	case "pre-steps":
		return &workflowData.PreSteps
	case "steps":
		return &workflowData.CustomSteps
	case "pre-agent-steps":
		return &workflowData.PreAgentSteps
	default:
		return &workflowData.PostSteps
	}
}
