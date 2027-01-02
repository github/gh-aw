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
// environment, plus a GitHub Actions custom shell that runs the script
// inside AWF:
//
//	- run: npm ci
//	    shell: bash -pc "umask 077 && d=$(mktemp -d ...) && trap 'rm -rf \"$d\"' EXIT && ... awf --config ... --home \"$d/home\" --mount ... -- \"$GH_AW_AWF_RUN\"" awf {0}
//	  env:
//	    GH_AW_AWF_CONFIG: '{"$schema":"...","network":{"allowDomains":[...]},...}'
//	    GH_AW_AWF_MOUNTS: ""
//	    GH_AW_AWF_RUN: ... && cd "$GITHUB_WORKSPACE" && exec bash -e /tmp/gh-aw-sandboxed-run/step
//
// AWF only reads its config from a file (--config), so the shell writes the
// environment value to a file first. Each step stages its script and config in
// a private directory created with mktemp under RUNNER_TEMP, which is not
// mounted into any AWF sandbox, and removes it when AWF exits. The script and
// explicitly selected environment entries are mounted read-only. Because a
// --mount flag replaces config mounts, user mounts use --mount flags too. AWF runs with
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

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
)

var sandboxedRunStepLog = logger.New("workflow:sandboxed_run_step")

// sandboxedRunStepSectionOrder lists step sections in agent job execution order.
var sandboxedRunStepSectionOrder = []string{"pre-steps", "steps", "pre-agent-steps", "post-steps"}

func hasSandboxedRunSteps(workflowData *WorkflowData) bool {
	if workflowData != nil && workflowData.SandboxedAgentStepCount > 0 {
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

type sandboxedStepExpansion struct {
	count    int
	sections map[string]bool
}

// Imported post-steps are numbered before local steps but emitted after them.
// Image selection also precedes default model routing. Keep those decisions,
// not the partially resolved workflow, until build time.
type pendingSandbox struct {
	config  *sandboxedRunStepConfig
	index   int
	sidecar bool
}

func bindSandboxedSteps(steps stepList, run *EngineRun, cache *actioncache.ActionCache) (stepList, error) {
	var result stepList
	for i, step := range steps {
		pending, ok := step["sandbox"].(pendingSandbox)
		if !ok {
			continue
		}
		if result == nil {
			result = slices.Clone(steps)
		}
		expanded, err := pending.lower(step, run, cache)
		if err != nil {
			return nil, fmt.Errorf("sandboxed run step %d: %w", pending.index, err)
		}
		result[i] = expanded
	}
	if result == nil {
		return steps, nil
	}
	return result, nil
}

// sandboxedRunStepUnsafeChars are characters that cannot be embedded safely in a
// custom shell template (format placeholders, quoting, expansion, separators).
// Domains additionally allow the leading '*' wildcard.
const sandboxedRunStepUnsafeChars = "{}\"'`$\\ \t\n\r,;&|<>()?"

var sandboxedRunStepMemoryPattern = regexp.MustCompile(`^[0-9]+[bkmgBKMG]?$`)

// These variables must be overridden in the step environment before the
// runner starts Bash.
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
func (s *sandboxedStepExpansion) expandSandboxedRunSteps(steps []any, sectionName string, workflowData *EngineRun, actionCache *actioncache.ActionCache) ([]any, error) {
	result, pending, err := s.prepareSandboxedSteps(steps, sectionName, workflowData, actionCache)
	if err != nil {
		return nil, err
	}
	for i, raw := range result {
		if sandbox, ok := pending[i]; ok {
			step, ok := raw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s[%d]: expected a sandboxed run step mapping, got %T", sectionName, i, raw)
			}
			result[i], err = sandbox.lower(step, workflowData, actionCache)
			if err != nil {
				return nil, fmt.Errorf("%s[%d]: %w", sectionName, i, err)
			}
		}
	}
	return result, nil
}

func (s *sandboxedStepExpansion) prepareSandboxedSteps(steps []any, sectionName string, workflowData *EngineRun, actionCache *actioncache.ActionCache) ([]any, map[int]pendingSandbox, error) {
	var pending map[int]pendingSandbox
	result := slices.Clone(steps)
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if ok && containsSandboxedRunStep(step["parallel"]) {
			return nil, nil, fmt.Errorf("%s[%d]: %w", sectionName, i, NewValidationError("parallel", "", "sandboxed run steps cannot run inside a 'parallel' group",
				"AWF runs one sandbox at a time, so sandboxed run steps must run sequentially. Move the step with 'network'/'sandbox' out of the 'parallel' group."))
		}
		if !ok || !isSandboxedRunStep(step) {
			continue
		}
		s.count++
		cfg, err := expandSandboxedRunStep(step, workflowData)
		if err != nil {
			return nil, nil, fmt.Errorf("%s[%d]: %w", sectionName, i, err)
		}
		// Even explicit background: false triggers raw Actions field validation.
		// Keep compiler-only fields separate until the Actions step is pinned.
		if pending == nil {
			pending = make(map[int]pendingSandbox)
		}
		sidecar := hasAWFRouterSidecarWithCache(workflowData, actionCache)
		expanded := maps.Clone(step)
		delete(expanded, "network")
		delete(expanded, "sandbox")
		pending[i] = pendingSandbox{config: cfg, index: s.count, sidecar: sidecar}
		if s.sections == nil {
			s.sections = make(map[string]bool)
		}
		s.sections[sectionName] = true
		sandboxedRunStepLog.Printf("Prepared sandboxed run step %d in %s", i, sectionName)
		result[i] = expanded
	}
	return result, pending, nil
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

func expandSandboxedRunStep(step map[string]any, workflowData *EngineRun) (*sandboxedRunStepConfig, error) {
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
		return nil, NewValidationError("runner.topology", string(runner.TopologyArcDind), "sandboxed run steps are not supported on ARC/DinD runners",
			"AWF --home, which isolates sandboxed run steps from the runner home directory, requires a Compose agent without ARC/DinD. Remove 'network'/'sandbox' from the run step or use a non-ARC runner.")
	}
	if _, ok := step["run"].(string); !ok {
		return nil, NewValidationError("run", "", "a step with 'network' or 'sandbox' must define a 'run' script",
			"Add a 'run:' script to the step, for example:\n  - run: npm ci\n    network:\n      allowed: [node]")
	}
	return parseSandboxedRunStepConfig(step)
}

// Preserve authored step fields while lowering sandbox limits into the runner environment.
func (pending pendingSandbox) lower(step map[string]any, workflowData *EngineRun, cache *actioncache.ActionCache) (map[string]any, error) {
	cfg := pending.config
	innerShell, _ := step["shell"].(string)
	workingDir, _ := step["working-directory"].(string)
	command, err := buildSandboxedRunStepCommand(innerShell, workingDir)
	if err != nil {
		return nil, err
	}
	configJSON, err := buildSandboxedRunStepAWFConfig(cfg, workflowData, cache, pending.sidecar)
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
	env, names, err := buildSandboxedRunStepEnv(step, configJSON, command, mounts, pending.index)
	if err != nil {
		return nil, err
	}
	expanded := make(map[string]any, len(step)+1)
	for k, v := range step {
		if k != "network" && k != "sandbox" && k != "working-directory" {
			expanded[k] = v
		}
	}
	expanded["shell"] = sandboxedRunStepShell(names...)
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
	sandboxedRunStepHostPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	// sandboxedRunStepContainerDir is the sandbox directory where the step
	// script is mounted read-only.
	sandboxedRunStepContainerDir = "/tmp/gh-aw-sandboxed-run"
	// sandboxedRunStepAWFPath is the runner-side AWF binary installed outside
	// paths mounted into the sandbox.
	sandboxedRunStepAWFPath = "$RUNNER_TEMP/gh-aw-sandboxed-run-awf/bin/awf"
	// sandboxedRunStepScript is the step script path inside AWF.
	sandboxedRunStepScript = sandboxedRunStepContainerDir + "/step"
	// sandboxedRunStepEnvFile contains NUL-delimited NAME=value entries inside AWF.
	sandboxedRunStepEnvFile = sandboxedRunStepContainerDir + "/env"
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

// sandboxedRunStepShell builds the custom shell for a sandboxed run step.
// It must not contain braces besides {0}, which the runner replaces with the
// script path.
//
// The script and config are staged in a fresh mktemp directory under
// RUNNER_TEMP, created with umask 077, so no other path is followed and
// nothing is visible to the agent sandbox, which mounts /tmp/gh-aw. The
// directory also holds the fresh home passed to AWF --home and Docker config.
// AWF reads some network policy inputs directly from its host environment, so
// launch it with only the paths it needs. Transfer step variables through the
// private read-only mount to preserve multiline values and keep them off argv.
// AWF is not exec'd so the EXIT trap can clean up and preserve its exit status.
// $GH_AW_AWF_MOUNTS is split into words with globbing disabled; the compiler
// only emits mounts without whitespace or glob characters.
func sandboxedRunStepShell(names ...string) string {
	var entries strings.Builder
	for _, name := range append([]string{"GITHUB_WORKSPACE"}, names...) {
		fmt.Fprintf(&entries, ` \"%s=$%s\"`, name, name)
	}
	return fmt.Sprintf(`/bin/bash -pc "set -- \"$1\"%[2]s; PATH=`+sandboxedRunStepHostPath+`; export PATH; umask 077; start=$(date +%%s%%3N); d=; trap 'status=$?; if [[ -d \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\" && ! -L \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\" ]]; then end=$(date +%%s%%3N); if [[ $start =~ ^[0-9]+$ && $end =~ ^[0-9]+$ ]]; then printf \"%%s\\t%%s\\n\" \"$status\" \"$((end-start))\" > \"$RUNNER_TEMP/gh-aw-sandboxed-run-events/step-$%[1]s.tsv\"; else echo \"::warning::Could not record sandboxed run step timing\" >&2; fi; fi; [ -z \"$d\" ] || rm -rf \"$d\"; exit \"$status\"' EXIT; d=$(mktemp -d \"$RUNNER_TEMP/gh-aw-sandboxed-run.XXXXXX\") && mkdir \"$d/home\" \"$d/docker\" \"$d/input\" \"$d/tmp\" && cp \"$1\" \"$d/input/step\" && shift && printf '%%s\000' \"$@\" > \"$d/input/env\" && printf '%%s' \"$%[3]s\" > \"$d/config.json\" && set -f && /usr/bin/env -i \"PATH=$PATH\" \"HOME=$HOME\" \"GITHUB_WORKSPACE=$GITHUB_WORKSPACE\" \"RUNNER_TEMP=$RUNNER_TEMP\" \"TMPDIR=$d/tmp\" \"DOCKER_CONFIG=$d/docker\" \"%[4]s\" --config \"$d/config.json\" --home \"$d/home\" --mount \"$d/input:%[5]s:ro\" $%[6]s -- \"$%[7]s\"" awf {0}`,
		sandboxedRunStepIndexEnv, entries.String(), sandboxedRunStepConfigEnv, sandboxedRunStepAWFPath, sandboxedRunStepContainerDir, sandboxedRunStepMountsEnv, sandboxedRunStepCommandEnv)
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

// AWF executes the command with Bash, so custom templates only accept literal words.
var sandboxedRunStepLiteralShellPattern = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./+-]*(?:[ \t]+[A-Za-z0-9_./+=:@%,-]+)*$`)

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
		if !strings.Contains(template, "{0}") || strings.ContainsAny(shell, "\n\r") {
			return "", NewValidationError("shell", shell, "custom shell for a sandboxed run step must be a single-line template containing {0}",
				"Use a template such as: shell: perl {0}")
		}
		command := strings.ReplaceAll(template, "{0}", sandboxedRunStepScript)
		if !sandboxedRunStepLiteralShellPattern.MatchString(command) {
			return "", NewValidationError("shell", shell, "custom shell for a sandboxed run step must use a literal executable and unquoted arguments, not shell syntax or expressions",
				"Use a literal template such as: shell: perl {0}. Pass dynamic data to the script through env: instead.")
		}
		return command, nil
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
	// Defense in depth: escape the literal path even though the check above
	// already rejects characters that could break out of the double quotes.
	escape := func(path string) string {
		return strings.ReplaceAll(strings.ReplaceAll(path, `\`, `\\`), `"`, `\"`)
	}
	switch {
	case workingDir == "" || workingDir == ".":
		return `cd "$GITHUB_WORKSPACE"`, nil
	case strings.HasPrefix(workingDir, "/"):
		return `cd "` + escape(workingDir) + `"`, nil
	default:
		return `cd "$GITHUB_WORKSPACE/` + escape(strings.TrimPrefix(workingDir, "./")) + `"`, nil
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
	return `while IFS= read -r -d '' GH_AW_AWF_ENV_ENTRY; do export "$GH_AW_AWF_ENV_ENTRY" || exit; done < ` + sandboxedRunStepEnvFile + " && " + cd + " && exec " + inner, nil
}

// buildSandboxedRunStepAWFConfig builds the AWF config JSON for a sandboxed run
// step with the same types and helpers as the agent step config.
func buildSandboxedRunStepAWFConfig(cfg *sandboxedRunStepConfig, workflowData *EngineRun, cache *actioncache.ActionCache, sidecar bool) (string, error) {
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
	imageTag, images := resolveAWFContainerImages(workflowData, firewallConfig, sidecar, cache)
	container := &AWFContainerConfig{
		ImageTag:    imageTag,
		Images:      images,
		MemoryLimit: cfg.Memory,
	}

	awfConfig := &AWFConfigFile{
		Schema:      buildAWFConfigSchemaURL(firewallConfig),
		Network:     network,
		Container:   container,
		Environment: &AWFEnvironmentConfig{EnvAll: false},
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
func buildSandboxedRunStepEnv(step map[string]any, configJSON, command, mounts string, stepIndex int) (map[string]any, []string, error) {
	env := make(map[string]any)
	if raw, ok := step["env"]; ok && raw != nil {
		userEnv, ok := raw.(map[string]any)
		if !ok {
			return nil, nil, NewValidationError("env", fmt.Sprintf("%v", raw), "step 'env' must be a mapping",
				"Use a YAML mapping, for example:\n  env:\n    NODE_ENV: test")
		}
		maps.Copy(env, userEnv)
	}
	var names []string
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if !sandboxedRunStepEnvNamePattern.MatchString(name) {
			return nil, nil, NewValidationError("env."+name, "", "sandboxed run step environment names must be shell identifiers",
				"Use a name containing only letters, digits, and underscores, starting with a letter or underscore.")
		}
		if isSandboxedRunStepReservedEnv(name) {
			return nil, nil, NewValidationError("env."+name, "", "this environment variable is reserved for sandboxed run steps",
				"Remove the reserved variable from the step's env.")
		}
		if env[name] != nil {
			names = append(names, name)
		}
	}
	env[sandboxedRunStepConfigEnv] = configJSON
	env[sandboxedRunStepCommandEnv] = command
	env[sandboxedRunStepMountsEnv] = mounts
	env[sandboxedRunStepIndexEnv] = fmt.Sprintf("%06d", stepIndex)
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		env[name] = ""
	}
	return env, names, nil
}

var sandboxedRunStepEnvNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func isSandboxedRunStepReservedEnv(name string) bool {
	switch name {
	case sandboxedRunStepConfigEnv, sandboxedRunStepCommandEnv, sandboxedRunStepMountsEnv, sandboxedRunStepIndexEnv,
		"GH_AW_AWF_ENV_ENTRY", "GITHUB_WORKSPACE", "RUNNER_TEMP", "HOME", "PATH", "DOCKER_CONFIG", "BASHOPTS", "SHELLOPTS", "ENV",
		"ACTIONS_RUNTIME_TOKEN", "ACTIONS_RESULTS_URL", "ACTIONS_ID_TOKEN_REQUEST_URL", "ACTIONS_ID_TOKEN_REQUEST_TOKEN",
		"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy":
		return true
	}
	return slices.Contains(sandboxedRunStepHostStartupEnvVarNames, name) ||
		slices.Contains(awfHostRuntimeTmpEnvVarNames, name) ||
		slices.Contains(otlpSandboxExcludedEnvVarNames, name) ||
		slices.Contains(sandboxedRunStepHostPolicyEnvVarNames, name)
}

func (s *sandboxedStepExpansion) firstSandboxedSection() string {
	for _, name := range sandboxedRunStepSectionOrder {
		if s.sections[name] {
			return name
		}
	}
	return ""
}

// sandboxedRunAWFInstallStep returns the private AWF install step used only by
// sandboxed run steps in agent and custom jobs.
func sandboxedRunAWFInstallStep(workflowData *WorkflowData) actions.RunStep {
	firewallConfig := effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network)
	version := ""
	if firewallConfig != nil {
		version = firewallConfig.Version
	}
	return generateSandboxedRunAWFInstallationStep(version, workflowData.Sandbox.Agent)
}
