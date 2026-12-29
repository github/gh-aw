package sandbox

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/validationerror"
)

const (
	minPort = 1
	maxPort = 65535

	mcpGatewayReservedEnvPrefix = "GH_AW_MCP_GATEWAY_"
)

var (
	// memoryLimitPattern matches positive integer memory limits with a b/k/m/g
	// suffix and no leading zeros (e.g. "512m", "4g", "1024k").
	memoryLimitPattern = regexp.MustCompile(`^[1-9][0-9]*[bkmgBKMG]$`)
	// MCPGatewayEnvNamePattern matches valid user-supplied MCP gateway env var names.
	MCPGatewayEnvNamePattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	guestPathPattern         = regexp.MustCompile(`^/[a-zA-Z0-9_./-]+$`)
	guestDigestPattern       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	guestRepoPattern         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_.-]+$`)
	guestWorkflowPattern     = regexp.MustCompile(`^[a-zA-Z0-9_.-]+\.ya?ml$`)
)

func (g GuestConfig) validate(runtime AgentRuntime) error {
	if runtime != AgentRuntimeCloudHypervisor {
		return errors.New("sandbox.agent.guest requires sandbox.agent.runtime: cloud-hypervisor")
	}
	if !guestPathPattern.MatchString(g.Rootfs) || path.Clean(g.Rootfs) != g.Rootfs {
		return errors.New("sandbox.agent.guest.rootfs must be a literal absolute runner file path without traversal")
	}
	if !guestDigestPattern.MatchString(g.SHA256) {
		return errors.New("sandbox.agent.guest.sha256 must be a literal lowercase 64-hex SHA-256 digest")
	}
	if !guestRepoPattern.MatchString(g.Repo) || path.Clean(g.Repo) != g.Repo {
		return errors.New("sandbox.agent.guest.repo must be a literal owner/repo")
	}
	filename, ok := strings.CutPrefix(g.SignerWorkflow, g.Repo+"/.github/workflows/")
	if !ok || !guestWorkflowPattern.MatchString(filename) {
		return errors.New("sandbox.agent.guest.signer-workflow must name a literal .yml or .yaml workflow in sandbox.agent.guest.repo under .github/workflows/")
	}
	return nil
}

// DangerousHostPorts mirrors AWF's DANGEROUS_PORTS list (gh-aw-firewall
// src/squid/policy-manifest.ts) as of the pinned AWF release. These ports are
// never allowed via --allow-host-ports, even with --enable-host-access.
var DangerousHostPorts = map[int]string{
	22:    "SSH",
	23:    "Telnet",
	25:    "SMTP",
	110:   "POP3",
	143:   "IMAP",
	445:   "SMB",
	1433:  "MS SQL Server",
	1521:  "Oracle DB",
	3306:  "MySQL",
	3389:  "RDP",
	5432:  "PostgreSQL",
	5984:  "CouchDB",
	6379:  "Redis",
	6984:  "CouchDB (SSL)",
	8086:  "InfluxDB HTTP API",
	8088:  "InfluxDB RPC",
	9200:  "Elasticsearch HTTP API",
	9300:  "Elasticsearch transport",
	27017: "MongoDB",
	27018: "MongoDB sharding",
	28017: "MongoDB web interface",
}

// ValidationError is a structured sandbox field validation error implementing
// validationerror.ValidationError.
type ValidationError struct {
	validationerror.FieldError
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{FieldError: validationerror.NewFieldError(field, value, reason, suggestion)}
}

// ConfigError represents a sandbox configuration error (for example deprecated
// sandbox.config).
type ConfigError struct {
	ConfigKey  string
	Value      string
	Reason     string
	Suggestion string
}

func (e *ConfigError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Configuration error in '%s'", e.ConfigKey)
	if e.Value != "" {
		fmt.Fprintf(&b, "\n\nValue: %s", e.Value)
	}
	fmt.Fprintf(&b, "\nReason: %s", e.Reason)
	if e.Suggestion != "" {
		fmt.Fprintf(&b, "\nSuggestion: %s", e.Suggestion)
	}
	return b.String()
}

func internalFieldError(fieldPath string) error {
	return fmt.Errorf(
		"strict mode: '%s' is not allowed because it is an internal implementation detail. "+
			"Remove '%s' or set 'strict: false' to disable strict mode. "+
			"See: https://github.github.com/gh-aw/reference/sandbox/",
		fieldPath, fieldPath,
	)
}

// ValidateStrictDisabled rejects sandbox.agent: false in strict mode.
func (c Config) ValidateStrictDisabled() error {
	if c.AgentDisabled() {
		return errors.New("strict mode: 'sandbox.agent: false' is not allowed because it disables the agent sandbox firewall. This removes important security protections. Remove 'sandbox.agent: false' or set 'strict: false' to disable strict mode. See: https://github.github.com/gh-aw/reference/sandbox/")
	}
	return nil
}

// ValidateStrictCustomization rejects internal AWF and MCP gateway override
// fields in strict mode.
func (c Config) ValidateStrictCustomization() error {
	if agent := c.Agent; agent != nil {
		if agent.Command != "" {
			return internalFieldError("sandbox.agent.command")
		}
		if len(agent.Args) > 0 {
			return internalFieldError("sandbox.agent.args")
		}
		if len(agent.Env) > 0 {
			return internalFieldError("sandbox.agent.env")
		}
	}
	if mcp := c.MCP; mcp != nil {
		if mcp.Container != "" {
			return internalFieldError("sandbox.mcp.container")
		}
		if mcp.Version != "" {
			return internalFieldError("sandbox.mcp.version")
		}
		if mcp.Entrypoint != "" {
			return internalFieldError("sandbox.mcp.entrypoint")
		}
		if len(mcp.Args) > 0 {
			return internalFieldError("sandbox.mcp.args")
		}
		if len(mcp.EntrypointArgs) > 0 {
			return internalFieldError("sandbox.mcp.entrypoint-args")
		}
	}
	return nil
}

// ValidateStrict enforces all strict-mode sandbox rules (both disabled agent
// refusal and internal field restrictions).
func (c Config) ValidateStrict() error {
	if err := c.ValidateStrictDisabled(); err != nil {
		return err
	}
	return c.ValidateStrictCustomization()
}

// Validate checks self-contained sandbox rules that depend only on sandbox
// settings (mounts, memory, allow-host-ports, runtime profile support,
// deprecated sandbox.config, and MCP gateway port and env names).
func (c Config) Validate() error {
	if !c.Configured() {
		return nil
	}

	if agent := c.Agent; agent != nil {
		if len(agent.Mounts) > 0 {
			if err := ValidateMounts(agent.Mounts); err != nil {
				return err
			}
		}
		if agent.Memory != "" {
			if err := ValidateMemoryLimit(agent.Memory); err != nil {
				return err
			}
		}
		if len(agent.AllowHostPorts) > 0 {
			if err := ValidateAllowHostPorts(agent.AllowHostPorts); err != nil {
				return err
			}
		}
		if !agent.Disabled {
			if err := ValidateAgentRuntime(agent.Runtime, agent.AllowHostPorts); err != nil {
				return err
			}
		}
	}

	if err := ValidateDeprecatedConfig(c.Config); err != nil {
		return err
	}

	if c.MCP != nil {
		if err := ValidateMCPPort(c.MCP.Port); err != nil {
			return err
		}
		if err := ValidateMCPGatewayEnv(c.MCP.Env); err != nil {
			return err
		}
	}

	return nil
}

// ValidateDeprecatedConfig rejects the removed legacy sandbox.config block.
func ValidateDeprecatedConfig(cfg *RuntimeConfig) error {
	if cfg == nil {
		return nil
	}
	return &ConfigError{
		ConfigKey:  "sandbox.config",
		Value:      "deprecated",
		Reason:     "custom sandbox config is deprecated (was only for Sandbox Runtime which has been removed)",
		Suggestion: "Remove sandbox.config from your workflow. AWF (Agent Workflow Firewall) is the only supported sandbox and does not use this configuration.",
	}
}

// ValidateMounts checks that every mount entry follows "source:destination:mode"
// with non-empty source/destination and mode "ro" or "rw".
func ValidateMounts(mounts []string) error {
	for i, mount := range mounts {
		parts := strings.Split(mount, ":")
		if len(parts) != 3 {
			return newValidationError(
				fmt.Sprintf("sandbox.mounts[%d]", i),
				mount,
				"mount syntax must follow 'source:destination:mode' format with exactly 3 colon-separated parts",
				fmt.Sprintf("Use the format 'source:destination:mode'.\n\nExample:\nsandbox:\n  mounts:\n    - \"/host/path:/container/path:ro\"\n\nSee: %s", constants.DocsSandboxURL),
			)
		}
		source, dest, mode := parts[0], parts[1], parts[2]
		if mode != "ro" && mode != "rw" {
			return newValidationError(
				fmt.Sprintf("sandbox.mounts[%d].mode", i),
				mode,
				"mount mode must be 'ro' (read-only) or 'rw' (read-write)",
				fmt.Sprintf("Change the mount mode to either 'ro' or 'rw'.\n\nExample:\nsandbox:\n  mounts:\n    - \"/host/path:/container/path:ro\"  # read-only\n    - \"/host/path:/container/path:rw\"  # read-write\n\nSee: %s", constants.DocsSandboxURL),
			)
		}
		if source == "" {
			return newValidationError(
				fmt.Sprintf("sandbox.mounts[%d].source", i),
				mount,
				"source path cannot be empty",
				fmt.Sprintf("Provide a valid source path.\n\nExample:\nsandbox:\n  mounts:\n    - \"/host/path:/container/path:ro\"\n\nSee: %s", constants.DocsSandboxURL),
			)
		}
		if dest == "" {
			return newValidationError(
				fmt.Sprintf("sandbox.mounts[%d].destination", i),
				mount,
				"destination path cannot be empty",
				fmt.Sprintf("Provide a valid destination path.\n\nExample:\nsandbox:\n  mounts:\n    - \"/host/path:/container/path:ro\"\n\nSee: %s", constants.DocsSandboxURL),
			)
		}
	}
	return nil
}

// ValidateMemoryLimit checks that memory is a positive integer without leading
// zeros followed by b, k, m, or g (case-insensitive).
func ValidateMemoryLimit(memory string) error {
	if !memoryLimitPattern.MatchString(memory) {
		return newValidationError(
			"sandbox.agent.memory",
			memory,
			"memory value is not a valid limit. Expected a positive integer without leading zeros followed by a unit: b, k, m, or g (e.g. \"4g\", \"512m\")",
			fmt.Sprintf("Use a valid memory limit format:\n\nsandbox:\n  agent:\n    memory: 4g  # examples: 512m, 4g, 8g\n\nSee: %s", constants.DocsSandboxURL),
		)
	}
	return nil
}

// ValidateAllowHostPorts checks TCP port bounds and rejects AWF dangerous ports.
func ValidateAllowHostPorts(ports []int) error {
	for _, port := range ports {
		if port < minPort || port > maxPort {
			return newValidationError(
				"sandbox.agent.allow-host-ports",
				strconv.Itoa(port),
				"allow-host-ports value "+strconv.Itoa(port)+" is out of range",
				"Expected a TCP port between 1 and 65535.\n\nExample: allow-host-ports: [9000]",
			)
		}
		if service, dangerous := DangerousHostPorts[port]; dangerous {
			return newValidationError(
				"sandbox.agent.allow-host-ports",
				strconv.Itoa(port),
				"allow-host-ports value "+strconv.Itoa(port)+" maps to blocked service "+service,
				fmt.Sprintf("Blocked service ports remain unreachable under allow-host-ports even with the %s runtime; expose the service via GitHub Actions services: with sandbox.agent.runtime: %s instead.\n\nExample:\n# Do not list blocked service ports under allow-host-ports\nsandbox:\n  agent:\n    runtime: %s\nservices:\n  db:\n    image: postgres\n    ports: [\"5432:5432\"]", AgentRuntimeDockerSudoIptables, AgentRuntimeDockerSudoIptables, AgentRuntimeDockerSudoIptables),
			)
		}
	}
	return nil
}

// ValidateMCPGatewayEnv checks that custom MCP gateway environment variable
// names match the safe shell identifier pattern and avoid the reserved prefix.
func ValidateMCPGatewayEnv(env map[string]string) error {
	for _, name := range sliceutil.SortedKeys(env) {
		if strings.HasPrefix(name, mcpGatewayReservedEnvPrefix) {
			return newValidationError(
				"sandbox.mcp.env."+name,
				name,
				"environment variable names in the GH_AW_MCP_GATEWAY_ namespace are reserved for internal transport",
				"Choose a different name that does not start with GH_AW_MCP_GATEWAY_. Example:\n\nsandbox:\n  mcp:\n    env:\n      API_TOKEN: value",
			)
		}
		if !MCPGatewayEnvNamePattern.MatchString(name) {
			return newValidationError(
				"sandbox.mcp.env."+name,
				name,
				fmt.Sprintf("environment variable names should match %s", MCPGatewayEnvNamePattern),
				"Use uppercase letters, digits, and underscores, starting with a letter or underscore. Example:\n\nsandbox:\n  mcp:\n    env:\n      API_TOKEN: value",
			)
		}
	}
	return nil
}

// ValidateAgentRuntime checks that runtime is a supported profile and that
// allow-host-ports is only used with docker-sudo-iptables.
func ValidateAgentRuntime(runtime AgentRuntime, allowHostPorts []int) error {
	if !IsSupportedRuntime(runtime) {
		return newValidationError(
			"sandbox.agent.runtime",
			string(runtime),
			"unsupported sandbox runtime: must be one of "+strings.Join(SupportedRuntimeNames(), ", "),
			fmt.Sprintf("Choose one of the supported runtime profiles:\n\nsandbox:\n  agent:\n    runtime: %s\n\nSee: %s", AgentRuntimeDocker, constants.DocsSandboxURL),
		)
	}
	if len(allowHostPorts) > 0 && runtime != AgentRuntimeDockerSudoIptables {
		effectiveRuntime := runtime
		if effectiveRuntime == "" {
			effectiveRuntime = AgentRuntimeDocker
		}
		return newValidationError(
			"sandbox.agent.allow-host-ports",
			joinPorts(allowHostPorts),
			fmt.Sprintf("sandbox.agent.allow-host-ports requires sandbox.agent.runtime: %s (current runtime: %s)", AgentRuntimeDockerSudoIptables, effectiveRuntime),
			fmt.Sprintf("Host access is only available in the %s runtime profile:\n\nsandbox:\n  agent:\n    runtime: %s\n    allow-host-ports: [9000]\n\nSee: %s", AgentRuntimeDockerSudoIptables, AgentRuntimeDockerSudoIptables, constants.DocsSandboxURL),
		)
	}
	return nil
}

// ValidateMCPPort checks that an explicitly configured MCP gateway port falls
// within the valid TCP range.
func ValidateMCPPort(port int) error {
	if port == 0 {
		return nil
	}
	if port < constants.MinNetworkPort || port > constants.MaxNetworkPort {
		return fmt.Errorf("sandbox.mcp.port must be between %d and %d, got %d. Expected an integer in this inclusive range. Example:\nsandbox:\n  mcp:\n    port: %d",
			constants.MinNetworkPort, constants.MaxNetworkPort, port, constants.MinNetworkPort)
	}
	return nil
}

func joinPorts(ports []int) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, ", ")
}
