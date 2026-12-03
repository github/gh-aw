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
//	  shell: bash -c "mkdir -p /tmp/gh-aw && rm -rf /tmp/gh-aw/sandboxed-run && mkdir ... && exec awf --config ... -- \"$GH_AW_AWF_RUN\"" awf {0}
//	  env:
//	    GH_AW_AWF_CONFIG: '{"$schema":"...","network":{"allowDomains":[...]},...}'
//	    GH_AW_AWF_RUN: cd "$GITHUB_WORKSPACE" && exec bash -e /tmp/gh-aw/sandboxed-run/step
//
// AWF only reads its config from a file (--config), so the shell writes the
// environment value to a file first. The runner writes the step script under
// RUNNER_TEMP, whose path is only known at runtime; the shell copies it to a
// fixed directory that the config mounts read-only, so every mount stays in
// the config (AWF replaces config mounts entirely when --mount is passed).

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
	"github.com/goccy/go-yaml"
)

var sandboxedRunStepLog = logger.New("workflow:sandboxed_run_step")

// sandboxedRunStepSectionOrder lists step sections in agent job execution order.
var sandboxedRunStepSectionOrder = []string{"pre-steps", "steps", "pre-agent-steps", "post-steps"}

// sandboxedRunStepUnsafeChars are characters that cannot be embedded safely in a
// custom shell template (format placeholders, quoting, expansion, separators).
// Domains additionally allow the leading '*' wildcard.
const sandboxedRunStepUnsafeChars = "{}\"'`$\\ \t\n\r,;&|<>()?"

var sandboxedRunStepMemoryPattern = regexp.MustCompile(`^[0-9]+[bkmgBKMG]?$`)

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
	result := make([]any, 0, len(steps))
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if ok && containsSandboxedRunStep(step["parallel"]) {
			return nil, fmt.Errorf("%s[%d]: %w", sectionName, i, NewValidationError("parallel", "", "sandboxed run steps cannot run inside a 'parallel' group",
				"Sandboxed run steps share a fixed AWF staging directory and must run sequentially. Move the step with 'network'/'sandbox' out of the 'parallel' group."))
		}
		if !ok || !isSandboxedRunStep(step) {
			result = append(result, raw)
			continue
		}
		expanded, err := expandSandboxedRunStep(step, workflowData)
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

func expandSandboxedRunStep(step map[string]any, workflowData *WorkflowData) (map[string]any, error) {
	if _, hasUses := step["uses"]; hasUses {
		return nil, NewValidationError("network", "uses", "step-level 'network' and 'sandbox' are only supported on 'run' steps",
			"Remove 'network'/'sandbox' from the 'uses' step, or replace it with a 'run' step.")
	}
	// Concurrent sandboxed steps would race on the shared staging directory,
	// letting one step's script run under another step's AWF config.
	if background, hasBackground := step["background"]; hasBackground && background != false {
		return nil, NewValidationError("background", fmt.Sprint(background), "sandboxed run steps cannot run in the background",
			"Sandboxed run steps share a fixed AWF staging directory and must run sequentially. Remove 'background' from the step with 'network'/'sandbox'.")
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
	command, err := buildSandboxedRunStepCommand(innerShell, workingDir, workflowData)
	if err != nil {
		return nil, err
	}
	configJSON, err := buildSandboxedRunStepAWFConfig(cfg, workflowData)
	if err != nil {
		return nil, err
	}
	// Both values are emitted as env values, which Actions evaluates before
	// AWF runs the command with bash -c, so an expression here would be
	// interpolated into a shell command.
	for name, value := range map[string]string{sandboxedRunStepCommandEnv: command, sandboxedRunStepConfigEnv: configJSON} {
		if strings.Contains(value, "${{") {
			return nil, NewValidationError("env."+name, value, "sandboxed run step settings must not contain GitHub Actions expressions",
				"Use literal values for shell, working-directory, network and sandbox settings. Pass dynamic data to the script through env: and read it as $VAR.")
		}
	}
	env, err := buildSandboxedRunStepEnv(step, configJSON, command)
	if err != nil {
		return nil, err
	}
	expanded := make(map[string]any, len(step)+1)
	for k, v := range step {
		if k != "network" && k != "sandbox" {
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
	if mountPathsOverlap(source, sandboxedRunStepDir) || mountPathsOverlap(target, sandboxedRunStepDir) {
		return NewValidationError(field, mount, "mount overlaps "+sandboxedRunStepDir+", which is reserved for the sandboxed step script and AWF config",
			"Use host and container paths outside "+sandboxedRunStepDir+".")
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
	// sandboxedRunStepDir holds the copied step script and the AWF config file.
	sandboxedRunStepDir = constants.TmpGhAwDir + "/sandboxed-run"
	// sandboxedRunStepScript is the step script path on the host and inside AWF.
	sandboxedRunStepScript = sandboxedRunStepDir + "/step"
	// sandboxedRunStepConfigEnv carries the AWF config JSON to the custom shell.
	sandboxedRunStepConfigEnv = "GH_AW_AWF_CONFIG"
	// sandboxedRunStepCommandEnv carries the command AWF runs inside the sandbox.
	sandboxedRunStepCommandEnv = "GH_AW_AWF_RUN"
)

// sandboxedRunStepShell is the custom shell shared by every sandboxed run step.
// It must not contain braces besides {0}, which the runner replaces with the
// script path.
//
// /tmp/gh-aw is writable from inside AWF, so the directory is removed and
// recreated before each step: a leftover symlink at the directory, script or
// config path is never followed, and mkdir fails closed if the path is
// recreated concurrently.
func sandboxedRunStepShell() string {
	return fmt.Sprintf(`bash -c "mkdir -p %[6]s && rm -rf %[1]s && mkdir %[1]s && cp \"$1\" %[2]s && printf '%%s' \"$%[3]s\" > %[1]s/config.json && exec %[4]s --config %[1]s/config.json -- \"$%[5]s\"" %[4]s {0}`,
		sandboxedRunStepDir, sandboxedRunStepScript, sandboxedRunStepConfigEnv, constants.AWFDefaultCommand, sandboxedRunStepCommandEnv, constants.TmpGhAwDir)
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
// AWF versions without excludeEnv support forward the whole environment, so
// the excluded variables are unset before the script runs.
func buildSandboxedRunStepCommand(innerShell, workingDir string, workflowData *WorkflowData) (string, error) {
	inner, err := sandboxedRunStepInnerShell(innerShell)
	if err != nil {
		return "", err
	}
	cd, err := sandboxedRunStepWorkdirCommand(workingDir)
	if err != nil {
		return "", err
	}
	command := cd + " && exec " + inner
	if !awfSupportsExcludeEnv(getFirewallConfig(workflowData)) {
		command = "unset " + strings.Join(sandboxedRunStepExcludedEnvVarNames(), " ") + "; " + command
	}
	return command, nil
}

// sandboxedRunStepExcludedEnvVarNames lists host variables that must not reach
// the sandboxed script: host-only temp paths, the compiler's own variables, the
// Actions OIDC request credentials, and OTLP endpoints/headers, matching what
// the agent step excludes. OTLP variables are always excluded because the
// workflow's OTLP env is injected after steps are expanded.
func sandboxedRunStepExcludedEnvVarNames() []string {
	names := append(slices.Clone(awfHostRuntimeTmpEnvVarNames),
		sandboxedRunStepConfigEnv, sandboxedRunStepCommandEnv,
		"ACTIONS_ID_TOKEN_REQUEST_URL", "ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	return append(names, otlpSandboxExcludedEnvVarNames...)
}

// buildSandboxedRunStepAWFConfig builds the AWF config JSON for a sandboxed run
// step with the same types and helpers as the agent step config.
func buildSandboxedRunStepAWFConfig(cfg *sandboxedRunStepConfig, workflowData *WorkflowData) (string, error) {
	firewallConfig := getFirewallConfig(workflowData)

	allowed := GetAllowedDomains(&NetworkPermissions{Allowed: cfg.Allowed})
	if !cfg.HasNetwork {
		allowed = GetAllowedDomains(nil)
	}
	network := &AWFNetworkConfig{AllowDomains: buildAWFAllowDomains(allowed)}
	if blocked := GetBlockedDomains(&NetworkPermissions{Blocked: cfg.Blocked}); len(blocked) > 0 {
		network.BlockDomains = blocked
	}

	imageTag, images := resolveAWFContainerImages(workflowData, firewallConfig)
	userMounts := slices.Clone(cfg.Mounts)
	slices.Sort(userMounts)
	container := &AWFContainerConfig{
		ImageTag:    imageTag,
		Images:      images,
		Mounts:      append([]string{sandboxedRunStepDir + ":" + sandboxedRunStepDir + ":ro"}, userMounts...),
		MemoryLimit: cfg.Memory,
	}

	environment := &AWFEnvironmentConfig{EnvAll: true}
	if awfSupportsExcludeEnv(firewallConfig) {
		environment.ExcludeEnv = sandboxedRunStepExcludedEnvVarNames()
	}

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

// buildSandboxedRunStepEnv merges the AWF config and sandbox command into the
// step's env without overriding user-defined variables.
func buildSandboxedRunStepEnv(step map[string]any, configJSON, command string) (map[string]any, error) {
	env := make(map[string]any)
	if raw, ok := step["env"]; ok && raw != nil {
		userEnv, ok := raw.(map[string]any)
		if !ok {
			return nil, NewValidationError("env", fmt.Sprintf("%v", raw), "step 'env' must be a mapping",
				"Use a YAML mapping, for example:\n  env:\n    NODE_ENV: test")
		}
		maps.Copy(env, userEnv)
	}
	for _, name := range []string{sandboxedRunStepConfigEnv, sandboxedRunStepCommandEnv} {
		if _, exists := env[name]; exists {
			return nil, NewValidationError("env."+name, "", "this environment variable is reserved for sandboxed run steps",
				"Rename the variable; "+name+" is set by the compiler.")
		}
	}
	env[sandboxedRunStepConfigEnv] = configJSON
	env[sandboxedRunStepCommandEnv] = command
	return env, nil
}

// injectSandboxedRunAWFInstall prepends a rootless AWF install step to the
// earliest step section (in execution order) that contains a sandboxed run step.
// When that section runs before the engine installation, the engine skips an
// identical AWF install step.
func injectSandboxedRunAWFInstall(workflowData *WorkflowData) error {
	if len(workflowData.sandboxedRunStepSections) == 0 {
		return nil
	}
	install, err := sandboxedRunAWFInstallStep(workflowData)
	if err != nil {
		return err
	}
	stepYAML, err := yaml.Marshal([]any{map[string]any{
		"name": strings.TrimPrefix(strings.TrimSpace(install[0]), "- name: "),
		"run":  strings.TrimPrefix(strings.TrimSpace(install[1]), "run: "),
	}})
	if err != nil {
		return fmt.Errorf("failed to marshal AWF install step for sandboxed run steps: %w", err)
	}
	for _, section := range sandboxedRunStepSectionOrder {
		if !workflowData.sandboxedRunStepSections[section] {
			continue
		}
		target := sandboxedRunStepSectionYAML(workflowData, section)
		if *target == "" {
			// Sandboxed steps from imported engine prerequisites are emitted elsewhere.
			continue
		}
		header, body, found := strings.Cut(*target, "\n")
		if !found || !strings.HasSuffix(strings.TrimSpace(header), ":") {
			return fmt.Errorf("internal error: unexpected %s YAML layout for AWF install injection", section)
		}
		*target = header + "\n" + string(stepYAML) + body
		if section == "pre-steps" || section == "steps" {
			workflowData.sandboxedRunAWFInstallStep = install
		}
		sandboxedRunStepLog.Printf("Injected AWF install step into %s", section)
		return nil
	}
	return nil
}

// sandboxedRunAWFInstallStep returns the AWF install step shared by the agent
// job and custom jobs that contain sandboxed run steps.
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
	install := generateAWFInstallationStep(version, installCfg)
	if len(install) != 2 {
		return nil, fmt.Errorf("internal error: unexpected AWF install step shape (%d lines)", len(install))
	}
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

// isSandboxedRunAWFInstallStep reports whether step duplicates the AWF install
// already injected before the engine installation for sandboxed run steps.
func isSandboxedRunAWFInstallStep(workflowData *WorkflowData, step GitHubActionStep) bool {
	return workflowData != nil && len(workflowData.sandboxedRunAWFInstallStep) > 0 &&
		slices.Equal(workflowData.sandboxedRunAWFInstallStep, step)
}
