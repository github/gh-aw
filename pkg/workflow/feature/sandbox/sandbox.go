// Package sandbox owns decoding, import mount merging, defaults, validation,
// and immutable write-path helpers for the sandbox and Docker image pull settings.
package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

var log = logger.New("workflow:sandbox")

// FieldName is the top-level frontmatter key for sandbox configuration.
const FieldName = "sandbox"

// DockerImagePullPolicy controls how pre-start Docker images are pulled or
// validated in agent and detection jobs. The zero value uses the default policy.
type DockerImagePullPolicy string

const (
	DockerImagePullPolicyDefault DockerImagePullPolicy = ""
	DockerImagePullPolicyAlways  DockerImagePullPolicy = "always"
	DockerImagePullPolicyNever   DockerImagePullPolicy = "never"
)

func DecodeDockerImagePullPolicy(raw any) (DockerImagePullPolicy, error) {
	if raw == nil {
		return DockerImagePullPolicyDefault, nil
	}
	policy, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("docker-image-pull-policy must be a string, got %T", raw)
	}
	switch DockerImagePullPolicy(policy) {
	case DockerImagePullPolicyDefault, DockerImagePullPolicyAlways, DockerImagePullPolicyNever:
		return DockerImagePullPolicy(policy), nil
	default:
		return "", fmt.Errorf("docker-image-pull-policy must be %q or %q, got %q", DockerImagePullPolicyAlways, DockerImagePullPolicyNever, policy)
	}
}

// Type represents the type of sandbox to use.
type Type string

const (
	TypeAWF     Type = "awf"     // Uses AWF (Agent Workflow Firewall)
	TypeDefault Type = "default" // Alias for AWF (backward compat)
)

// AgentRuntime represents the container runtime to use for the agent container.
type AgentRuntime string

const (
	// AgentRuntimeDocker is the default runtime: Docker with a rootless AWF and
	// network isolation. It is also the profile used when runtime is omitted.
	AgentRuntimeDocker AgentRuntime = "docker"

	// AgentRuntimeDockerSudoIptables runs Docker with a privileged AWF, legacy
	// iptables networking, and host/service access. It is the only profile where
	// sandbox.agent.allow-host-ports and GitHub Actions services: connectivity apply.
	AgentRuntimeDockerSudoIptables AgentRuntime = "docker-sudo-iptables"

	// AgentRuntimeCloudHypervisor runs the agent inside a Cloud Hypervisor microVM
	// using AWF's preview cloud-hypervisor runtime mode.
	AgentRuntimeCloudHypervisor AgentRuntime = "cloud-hypervisor"

	// AgentRuntimeNVX runs the agent inside AWF's preview one-shot NVX microVM.
	AgentRuntimeNVX AgentRuntime = "nvx"
)

// Default Cloud Hypervisor write paths seeded for compiler-managed outputs.
const (
	DefaultAgentWorkspaceWritePath    = "/tmp/gh-aw/agent"
	DefaultAgentLogsWritePath         = "/tmp/gh-aw/sandbox/agent/logs"
	CloudHypervisorWorkspaceWritePath = "/workspace"
	CloudHypervisorAWFHomeWritePath   = "/workspace/.awf-home"
)

var supportedAgentRuntimes = []AgentRuntime{
	AgentRuntimeDocker,
	AgentRuntimeDockerSudoIptables,
	AgentRuntimeCloudHypervisor,
	AgentRuntimeNVX,
}

// Config holds the decoded or resolved top-level sandbox configuration.
// Its zero value means no sandbox configuration was declared.
type Config struct {
	DockerImagePullPolicy DockerImagePullPolicy `yaml:"-"` // Top-level key, not nested under sandbox.

	// Current format: { agent: ..., mcp: ... }
	Agent *AgentConfig `yaml:"agent,omitempty"`
	MCP   *MCPConfig   `yaml:"mcp,omitempty"`

	// Legacy format: "default" | "awf" or { type, config }
	Type   Type           `yaml:"type,omitempty"`
	Config *RuntimeConfig `yaml:"config,omitempty"`
}

// GuestConfig pins the image and signing identity for the primary microVM.
type GuestConfig struct {
	Rootfs         string `yaml:"rootfs"`
	SHA256         string `yaml:"sha256"`
	Repo           string `yaml:"repo"`
	SignerWorkflow string `yaml:"signer-workflow"`
}

// AgentConfig holds the sandbox.agent configuration.
type AgentConfig struct {
	ID                 string                                `yaml:"id,omitempty"`
	Type               Type                                  `yaml:"type,omitempty"`
	Version            string                                `yaml:"version,omitempty"`
	ChecksumsSHA256    string                                `yaml:"checksums-sha256,omitempty"`
	EnclaveDebugPublic *bool                                 `yaml:"enclave-debug-public,omitempty"`
	HostGitHubToken    string                                `yaml:"host-github-token,omitempty"`
	Platform           string                                `yaml:"platform,omitempty"`
	Runtime            AgentRuntime                          `yaml:"runtime,omitempty"`
	Guest              *GuestConfig                          `yaml:"guest,omitempty"`
	NVX                *AgentNVXConfig                       `yaml:"nvx,omitempty"`
	AllowHostPorts     []int                                 `yaml:"-"`
	Disabled           bool                                  `yaml:"-"`
	Config             *RuntimeConfig                        `yaml:"config,omitempty"`
	Command            string                                `yaml:"command,omitempty"`
	Args               []string                              `yaml:"args,omitempty"`
	Env                map[string]string                     `yaml:"env,omitempty"`
	Mounts             []string                              `yaml:"mounts,omitempty"`
	Memory             string                                `yaml:"memory,omitempty"`
	ModelFallback      *string                               `yaml:"model-fallback,omitempty"`
	TokenSteering      *bool                                 `yaml:"token-steering,omitempty"`
	Targets            map[string]*AgentAPIProxyTargetConfig `yaml:"targets,omitempty"`
	Images             map[string]string                     `yaml:"images,omitempty"`
	CACert             string                                `yaml:"ca-cert,omitempty"`
}

// MCPConfig holds the frontmatter-configurable sandbox.mcp gateway fields.
type MCPConfig struct {
	Container            string            `yaml:"container,omitempty"`
	Version              string            `yaml:"version,omitempty"`
	Entrypoint           string            `yaml:"entrypoint,omitempty"`
	Args                 []string          `yaml:"args,omitempty"`
	EntrypointArgs       []string          `yaml:"entrypointArgs,omitempty"`
	Env                  map[string]string `yaml:"env,omitempty"`
	Port                 int               `yaml:"port,omitempty"`
	AgentID              string            `yaml:"agent-id,omitempty"`
	Domain               string            `yaml:"domain,omitempty"`
	Mounts               []string          `yaml:"mounts,omitempty"`
	PayloadDir           string            `yaml:"payload-dir,omitempty"`
	PayloadPathPrefix    string            `yaml:"payload-path-prefix,omitempty"`
	PayloadSizeThreshold int               `yaml:"payload-size-threshold,omitempty"`
	TrustedBots          []string          `yaml:"trusted-bots,omitempty"`
	KeepaliveInterval    int               `yaml:"keepalive-interval,omitempty"`
}

// AgentNVXConfig contains optional overrides for AWF's NVX preview runtime defaults.
type AgentNVXConfig struct {
	PreviewEnabled             bool   `yaml:"preview,omitempty" json:"preview,omitempty"`
	NetworkIsolation           bool   `yaml:"network-isolation,omitempty" json:"network-isolation,omitempty"`
	APIProxy                   bool   `yaml:"api-proxy,omitempty" json:"api-proxy,omitempty"`
	MountPolicy                string `yaml:"mount-policy,omitempty" json:"mount-policy,omitempty"`
	LayerPath                  string `yaml:"layer-path,omitempty" json:"layer-path,omitempty"`
	OpenVMMPath                string `yaml:"openvmm-path,omitempty" json:"openvmm-path,omitempty"`
	KernelPath                 string `yaml:"kernel-path,omitempty" json:"kernel-path,omitempty"`
	InitramfsPath              string `yaml:"initramfs-path,omitempty" json:"initramfs-path,omitempty"`
	ArtifactManifestPath       string `yaml:"artifact-manifest-path,omitempty" json:"artifact-manifest-path,omitempty"`
	ArtifactManifestBundlePath string `yaml:"artifact-manifest-bundle-path,omitempty" json:"artifact-manifest-bundle-path,omitempty"`
	SignerWorkflow             string `yaml:"signer-workflow,omitempty" json:"signer-workflow,omitempty"`
	MemoryMiB                  int    `yaml:"memory-mib,omitempty" json:"memory-mib,omitempty"`
	MemoryMaxBytes             int64  `yaml:"memory-max-bytes,omitempty" json:"memory-max-bytes,omitempty"`
	PidsMax                    int    `yaml:"pids-max,omitempty" json:"pids-max,omitempty"`
	ScratchBytes               int64  `yaml:"scratch-bytes,omitempty" json:"scratch-bytes,omitempty"`
	ContainerWorkDir           string `yaml:"container-workdir,omitempty" json:"container-workdir,omitempty"`
}

// AgentAPIProxyTargetConfig configures a single LLM provider's API proxy target.
type AgentAPIProxyTargetConfig struct {
	AuthHeader      string            `yaml:"auth-header,omitempty"`
	AuthScheme      string            `yaml:"auth-scheme,omitempty"`
	ExtraHeaders    map[string]string `yaml:"extra-headers,omitempty"`
	ExtraBodyFields map[string]string `yaml:"extra-body-fields,omitempty"`
	SessionId       string            `yaml:"session-id,omitempty"`
}

// RuntimeConfig represents the legacy Sandbox Runtime configuration shape.
type RuntimeConfig struct {
	Network                   *SRTNetworkConfig    `yaml:"-" json:"network,omitempty"`
	Filesystem                *SRTFilesystemConfig `yaml:"filesystem,omitempty" json:"filesystem,omitempty"`
	IgnoreViolations          map[string][]string  `yaml:"ignore-violations,omitempty" json:"ignoreViolations,omitempty"`
	EnableWeakerNestedSandbox bool                 `yaml:"enable-weaker-nested-sandbox" json:"enableWeakerNestedSandbox"`
}

// SRTNetworkConfig represents network configuration for SRT.
type SRTNetworkConfig struct {
	AllowedDomains      []string `yaml:"allowed-domains,omitempty" json:"allowedDomains,omitempty"`
	BlockedDomains      []string `yaml:"blocked-domains,omitempty" json:"blockedDomains"`
	AllowUnixSockets    []string `yaml:"allow-unix-sockets,omitempty" json:"allowUnixSockets,omitempty"`
	AllowLocalBinding   bool     `yaml:"allow-local-binding" json:"allowLocalBinding"`
	AllowAllUnixSockets bool     `yaml:"allow-all-unix-sockets" json:"allowAllUnixSockets"`
}

// SRTFilesystemConfig represents filesystem configuration for SRT.
type SRTFilesystemConfig struct {
	DenyRead   []string `yaml:"deny-read" json:"denyRead"`
	AllowWrite []string `yaml:"allow-write,omitempty" json:"allowWrite,omitempty"`
	DenyWrite  []string `yaml:"deny-write" json:"denyWrite"`
}

// Configured reports whether any sandbox setting is populated.
func (c Config) Configured() bool {
	return c.Agent != nil || c.MCP != nil || c.Type != "" || c.Config != nil
}

// AgentDisabled reports whether sandbox.agent was explicitly set to false.
func (c Config) AgentDisabled() bool {
	return c.Agent != nil && c.Agent.Disabled
}

// EffectiveType returns the effective agent sandbox type, preferring ID over Type.
func (a *AgentConfig) EffectiveType() Type {
	if a == nil {
		return ""
	}
	if a.ID != "" {
		return Type(a.ID)
	}
	return a.Type
}

// IsSupportedType reports whether sandboxType is a supported sandbox type.
func IsSupportedType(sandboxType Type) bool {
	return sandboxType == TypeAWF || sandboxType == TypeDefault
}

// IsSupportedRuntime reports whether runtime is empty (default docker) or one
// of the supported sandbox runtime profiles.
func IsSupportedRuntime(runtime AgentRuntime) bool {
	if runtime == "" {
		return true
	}
	return slices.Contains(supportedAgentRuntimes, runtime)
}

// SupportedRuntimeNames returns the supported runtime values in documentation order.
func SupportedRuntimeNames() []string {
	return sliceutil.Map(supportedAgentRuntimes, func(runtime AgentRuntime) string {
		return string(runtime)
	})
}

// ImageRoleFromFrontmatter converts a hyphenated frontmatter image role key to
// the camel-cased role name required by the AWF config schema.
func ImageRoleFromFrontmatter(role string) string {
	switch role {
	case "api-proxy":
		return "apiProxy"
	case "cli-proxy":
		return "cliProxy"
	case "build-tools":
		return "buildTools"
	case "doh-proxy":
		return "dohProxy"
	case "enclave-script":
		return "enclaveScript"
	case "enclave-agent":
		return "enclaveAgent"
	case "enclave-mcp-server":
		return "enclaveMcpServer"
	case "dind-staging":
		return "dindStaging"
	default:
		return role
	}
}

// Decode decodes a workflow's top-level sandbox section.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	if v, ok := section.(bool); ok {
		return Config{}, fmt.Errorf("sandbox: boolean value %v is not supported; expected \"awf\", \"default\", or an object (use sandbox.agent: false to disable the agent sandbox)", v)
	}

	if sandboxStr, ok := section.(string); ok {
		sandboxType := Type(sandboxStr)
		if !IsSupportedType(sandboxType) {
			return Config{}, fmt.Errorf("sandbox: unsupported sandbox type %q; expected \"awf\" or \"default\"", sandboxStr)
		}
		log.Printf("Decoded sandbox shorthand: type=%s", sandboxType)
		return Config{Type: sandboxType}, nil
	}

	sandboxObj, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("sandbox must be a string or object, got %T", section)
	}

	var cfg Config
	if agentVal, hasAgent := sandboxObj["agent"]; hasAgent {
		agent, err := decodeAgentConfig(agentVal)
		if err != nil {
			return Config{}, err
		}
		cfg.Agent = agent
	}

	if mcpVal, hasMCP := sandboxObj["mcp"]; hasMCP {
		mcpCfg, err := decodeMCPConfig(mcpVal)
		if err != nil {
			return Config{}, err
		}
		cfg.MCP = mcpCfg
	}

	// Agent and MCP select the current sandbox format.
	if cfg.Agent != nil || cfg.MCP != nil {
		return cfg, nil
	}

	// Legacy object format: { type: "...", config: {...} }.
	if typeVal, hasType := sandboxObj["type"]; hasType {
		if typeStr, ok := typeVal.(string); ok {
			cfg.Type = Type(typeStr)
		}
	}
	if configVal, hasConfig := sandboxObj["config"]; hasConfig {
		cfg.Config = decodeSRTConfig(configVal)
	}
	return cfg, nil
}

// DecodeImport permissively extracts sandbox.agent.mounts from an imported
// Markdown document's sandbox frontmatter section. Non-workflow Markdown
// imports (outside .github/workflows) may carry unrelated metadata under the
// sandbox key (for example sandbox: true), so non-matching shapes are ignored
// rather than failing compilation.
func DecodeImport(section any) Config {
	sandboxObj, ok := section.(map[string]any)
	if !ok {
		return Config{}
	}
	agentObj, ok := sandboxObj["agent"].(map[string]any)
	if !ok {
		return Config{}
	}
	mounts := extractStringList(agentObj["mounts"])
	if len(mounts) == 0 {
		return Config{}
	}
	return Config{
		Agent: &AgentConfig{Mounts: mounts},
	}
}

// Resolve merges imported sandbox.agent.mounts into main without mutating any
// input. Imported mounts are unioned and deduplicated in encounter order ahead
// of main's mounts. When main explicitly disables the agent sandbox
// (sandbox.agent: false), imported mounts are not applied.
func Resolve(main Config, imports []Config) Config {
	resolved := main.Clone()

	var importedMounts []string
	seen := make(map[string]struct{})
	for _, imp := range imports {
		if imp.Agent == nil || len(imp.Agent.Mounts) == 0 {
			continue
		}
		for _, mount := range imp.Agent.Mounts {
			_, duplicate := seen[mount]
			if mount == "" || duplicate {
				continue
			}
			seen[mount] = struct{}{}
			importedMounts = append(importedMounts, mount)
		}
	}

	if len(importedMounts) == 0 {
		return resolved
	}
	if resolved.Agent != nil && resolved.Agent.Disabled {
		return resolved
	}
	if resolved.Agent == nil {
		resolved.Agent = &AgentConfig{}
	}
	resolved.Agent.Mounts = sliceutil.MergeUnique(importedMounts, resolved.Agent.Mounts...)
	return resolved
}

// WithStrictAgentDefault returns a copy of c where a non-disabled sandbox.agent
// object without a supported id/type is explicitly defaulted to AWF.
func (c Config) WithStrictAgentDefault() Config {
	out := c.Clone()
	if out.Agent != nil && !out.Agent.Disabled && !IsSupportedType(out.Agent.EffectiveType()) {
		out.Agent.Type = TypeAWF
	}
	return out
}

// WithDefaults returns a copy of c with SRT references migrated to AWF, the
// default AWF agent applied unless disabled or using a legacy top-level type,
// and Cloud Hypervisor default write paths seeded for engineID.
func (c Config) WithDefaults(engineID string) Config {
	out := c.Clone()
	migrateSRTToAWF(&out)

	if out.Agent != nil && out.Agent.Disabled {
		log.Print("Agent sandbox explicitly disabled with sandbox.agent: false, preserving disabled state")
		return out
	}

	if !out.Configured() {
		log.Print("No sandbox config found, creating default with agent: awf")
		out.Agent = &AgentConfig{Type: TypeAWF}
		return out.withDefaultAgentWritePaths(engineID)
	}

	if out.Type != "" {
		log.Printf("Sandbox config uses legacy Type field: %s, preserving it", out.Type)
		return out.withDefaultAgentWritePaths(engineID)
	}

	if out.Agent == nil {
		log.Print("Sandbox config exists without agent, setting default agent: awf")
		out.Agent = &AgentConfig{Type: TypeAWF}
		return out.withDefaultAgentWritePaths(engineID)
	}

	if !IsSupportedType(out.Agent.EffectiveType()) {
		log.Print("Sandbox agent has no type/ID configured, defaulting to awf")
		out.Agent.Type = TypeAWF
	}

	return out.withDefaultAgentWritePaths(engineID)
}

// WithAllowWritePaths returns a copy of c with paths appended to
// sandbox.agent.config.filesystem.allow-write for the Cloud Hypervisor runtime,
// deduplicating entries without mutating c. Non-Cloud Hypervisor runtimes are
// returned unchanged because narrowing Docker bind mounts breaks AWF init.
func (c Config) WithAllowWritePaths(paths ...string) Config {
	if len(paths) == 0 || c.Agent == nil || c.Agent.Runtime != AgentRuntimeCloudHypervisor {
		return c
	}
	out := c.Clone()
	if out.Agent.Config == nil {
		out.Agent.Config = &RuntimeConfig{}
	}
	if out.Agent.Config.Filesystem == nil {
		out.Agent.Config.Filesystem = &SRTFilesystemConfig{}
	}
	for _, p := range paths {
		if p == "" || slices.Contains(out.Agent.Config.Filesystem.AllowWrite, p) {
			continue
		}
		out.Agent.Config.Filesystem.AllowWrite = append(out.Agent.Config.Filesystem.AllowWrite, p)
	}
	return out
}

// WithAgentMounts returns a copy of c with any non-empty, not-yet-present
// mounts appended to sandbox.agent.mounts without mutating c.
func (c Config) WithAgentMounts(mounts ...string) Config {
	if len(mounts) == 0 {
		return c
	}
	out := c.Clone()
	if out.Agent == nil {
		out.Agent = &AgentConfig{}
	}
	for _, mount := range mounts {
		if mount == "" || slices.Contains(out.Agent.Mounts, mount) {
			continue
		}
		out.Agent.Mounts = append(out.Agent.Mounts, mount)
	}
	return out
}

// WithMCPDefaults returns a copy of c with missing MCP gateway fields populated
// from defaults and any non-empty extraMounts appended (deduplicated) without
// mutating c or defaults.
func (c Config) WithMCPDefaults(defaults MCPConfig, extraMounts ...string) Config {
	out := c.Clone()
	if out.MCP == nil {
		out.MCP = &MCPConfig{}
	}
	if out.MCP.Container == "" {
		out.MCP.Container = defaults.Container
	}
	if out.MCP.Version == "" {
		out.MCP.Version = defaults.Version
	}
	if out.MCP.Port == 0 {
		out.MCP.Port = defaults.Port
	}
	if len(out.MCP.Mounts) == 0 && len(defaults.Mounts) > 0 {
		out.MCP.Mounts = slices.Clone(defaults.Mounts)
	}
	for _, mount := range extraMounts {
		if mount == "" || slices.Contains(out.MCP.Mounts, mount) {
			continue
		}
		out.MCP.Mounts = append(out.MCP.Mounts, mount)
	}
	if out.MCP.PayloadDir == "" {
		out.MCP.PayloadDir = defaults.PayloadDir
	}
	return out
}

func (c Config) withDefaultAgentWritePaths(engineID string) Config {
	if c.Agent == nil || c.Agent.Runtime != AgentRuntimeCloudHypervisor {
		return c
	}
	paths := make([]string, 0, 4)
	paths = append(paths, DefaultAgentWorkspaceWritePath)
	switch engineID {
	case string(constants.CopilotEngine):
		paths = append(paths, DefaultAgentLogsWritePath)
	case string(constants.CodexEngine):
		// Codex writes runtime state under CODEX_HOME.
		paths = append(paths, constants.TmpMcpConfigDir)
	case string(constants.PiEngine):
		paths = append(paths, constants.TmpPiAgentDir)
	}
	paths = append(paths, CloudHypervisorWorkspaceWritePath, CloudHypervisorAWFHomeWritePath)
	return c.WithAllowWritePaths(paths...)
}

func migrateSRTToAWF(cfg *Config) {
	if cfg.Type == "srt" || cfg.Type == "sandbox-runtime" {
		log.Printf("Migrating legacy sandbox type from %s to awf", cfg.Type)
		cfg.Type = TypeAWF
	}
	if cfg.Agent != nil {
		if cfg.Agent.Type == "srt" || cfg.Agent.Type == "sandbox-runtime" {
			log.Printf("Migrating agent type from %s to awf", cfg.Agent.Type)
			cfg.Agent.Type = TypeAWF
		}
		if cfg.Agent.ID == "srt" || cfg.Agent.ID == "sandbox-runtime" {
			log.Printf("Migrating agent ID from %s to awf", cfg.Agent.ID)
			cfg.Agent.ID = string(TypeAWF)
		}
	}
}

// Clone returns a deep copy of c so callers can safely apply immutable updates.
func (c Config) Clone() Config {
	return Config{
		Agent:                 cloneAgentConfig(c.Agent),
		MCP:                   cloneMCPConfig(c.MCP),
		Type:                  c.Type,
		DockerImagePullPolicy: c.DockerImagePullPolicy,
		Config:                cloneRuntimeConfig(c.Config),
	}
}

func cloneAgentConfig(src *AgentConfig) *AgentConfig {
	if src == nil {
		return nil
	}
	dst := *src
	if src.Guest != nil {
		dst.Guest = new(*src.Guest)
	}
	if src.EnclaveDebugPublic != nil {
		v := *src.EnclaveDebugPublic
		dst.EnclaveDebugPublic = &v
	}
	if src.NVX != nil {
		nvx := *src.NVX
		dst.NVX = &nvx
	}
	dst.AllowHostPorts = slices.Clone(src.AllowHostPorts)
	dst.Config = cloneRuntimeConfig(src.Config)
	dst.Args = slices.Clone(src.Args)
	dst.Env = maps.Clone(src.Env)
	dst.Mounts = slices.Clone(src.Mounts)
	if src.ModelFallback != nil {
		v := *src.ModelFallback
		dst.ModelFallback = &v
	}
	if src.TokenSteering != nil {
		v := *src.TokenSteering
		dst.TokenSteering = &v
	}
	if src.Targets != nil {
		dst.Targets = make(map[string]*AgentAPIProxyTargetConfig, len(src.Targets))
		for provider, target := range src.Targets {
			if target == nil {
				dst.Targets[provider] = nil
				continue
			}
			copied := *target
			copied.ExtraHeaders = maps.Clone(target.ExtraHeaders)
			copied.ExtraBodyFields = maps.Clone(target.ExtraBodyFields)
			dst.Targets[provider] = &copied
		}
	}
	dst.Images = maps.Clone(src.Images)
	return &dst
}

func cloneMCPConfig(src *MCPConfig) *MCPConfig {
	if src == nil {
		return nil
	}
	dst := *src
	dst.Args = slices.Clone(src.Args)
	dst.EntrypointArgs = slices.Clone(src.EntrypointArgs)
	dst.Env = maps.Clone(src.Env)
	dst.Mounts = slices.Clone(src.Mounts)
	dst.TrustedBots = slices.Clone(src.TrustedBots)
	return &dst
}

func cloneRuntimeConfig(src *RuntimeConfig) *RuntimeConfig {
	if src == nil {
		return nil
	}
	dst := &RuntimeConfig{
		EnableWeakerNestedSandbox: src.EnableWeakerNestedSandbox,
	}
	if src.Network != nil {
		dst.Network = &SRTNetworkConfig{
			AllowedDomains:      slices.Clone(src.Network.AllowedDomains),
			BlockedDomains:      slices.Clone(src.Network.BlockedDomains),
			AllowUnixSockets:    slices.Clone(src.Network.AllowUnixSockets),
			AllowLocalBinding:   src.Network.AllowLocalBinding,
			AllowAllUnixSockets: src.Network.AllowAllUnixSockets,
		}
	}
	if src.Filesystem != nil {
		dst.Filesystem = &SRTFilesystemConfig{
			DenyRead:   slices.Clone(src.Filesystem.DenyRead),
			AllowWrite: slices.Clone(src.Filesystem.AllowWrite),
			DenyWrite:  slices.Clone(src.Filesystem.DenyWrite),
		}
	}
	if src.IgnoreViolations != nil {
		dst.IgnoreViolations = make(map[string][]string, len(src.IgnoreViolations))
		for k, v := range src.IgnoreViolations {
			dst.IgnoreViolations[k] = slices.Clone(v)
		}
	}
	return dst
}

func decodeAgentConfig(agentVal any) (*AgentConfig, error) {
	if agentVal == nil {
		return nil, nil
	}
	if agentBool, ok := agentVal.(bool); ok {
		if !agentBool {
			log.Print("Agent sandbox explicitly disabled with agent: false")
			return &AgentConfig{Disabled: true}, nil
		}
		return nil, errors.New("sandbox.agent: boolean true is not supported; omit sandbox.agent, use \"awf\", or set false to disable")
	}
	if agentStr, ok := agentVal.(string); ok {
		agentType := Type(agentStr)
		if IsSupportedType(agentType) || agentType == "srt" || agentType == "sandbox-runtime" {
			return &AgentConfig{Type: agentType}, nil
		}
		return nil, fmt.Errorf("sandbox.agent: unsupported sandbox type %q; expected \"awf\" or \"default\"", agentStr)
	}

	agentObj, ok := agentVal.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("sandbox.agent must be false, a string, or an object, got %T", agentVal)
	}

	cfg := &AgentConfig{}
	decodeAgentScalarFields(agentObj, cfg)
	if err := decodeAgentComplexFields(agentObj, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func decodeAgentScalarFields(agentObj map[string]any, cfg *AgentConfig) {
	if s, ok := agentObj["id"].(string); ok {
		cfg.ID = s
	}
	if s, ok := agentObj["type"].(string); ok {
		cfg.Type = Type(s)
	}
	if s, ok := agentObj["version"].(string); ok {
		cfg.Version = s
	}
	if s, ok := agentObj["checksums-sha256"].(string); ok {
		cfg.ChecksumsSHA256 = s
	}
	if s, ok := agentObj["platform"].(string); ok {
		cfg.Platform = s
	}
	if s, ok := agentObj["command"].(string); ok {
		cfg.Command = s
	}
	if s, ok := agentObj["memory"].(string); ok {
		cfg.Memory = s
	}
	if s, ok := agentObj["runtime"].(string); ok {
		cfg.Runtime = AgentRuntime(s)
	}
	if v, ok := agentObj["enclave-debug-public"].(bool); ok {
		cfg.EnclaveDebugPublic = &v
	}
	if s, ok := agentObj["host-github-token"].(string); ok {
		cfg.HostGitHubToken = s
	}
	if v, ok := agentObj["token-steering"].(bool); ok {
		cfg.TokenSteering = &v
	}
	if s, ok := agentObj["ca-cert"].(string); ok {
		cfg.CACert = strings.TrimSpace(s)
	}
	if mfVal, hasMF := agentObj["model-fallback"]; hasMF {
		switch v := mfVal.(type) {
		case bool:
			value := "false"
			if v {
				value = "true"
			}
			cfg.ModelFallback = &value
		case string:
			if actionslanguageservice.IsWholeExpression(v) {
				value := v
				cfg.ModelFallback = &value
			}
		}
	}
}

func decodeAgentComplexFields(agentObj map[string]any, cfg *AgentConfig) error {
	if value, ok := agentObj["guest"]; ok {
		fields, ok := value.(map[string]any)
		if !ok {
			return errors.New("sandbox.agent.guest must be an object")
		}
		guest := &GuestConfig{}
		for _, field := range []struct {
			name string
			dest *string
		}{
			{"rootfs", &guest.Rootfs},
			{"sha256", &guest.SHA256},
			{"repo", &guest.Repo},
			{"signer-workflow", &guest.SignerWorkflow},
		} {
			if value, exists := fields[field.name]; exists {
				text, ok := value.(string)
				if !ok {
					return fmt.Errorf("sandbox.agent.guest.%s must be a string", field.name)
				}
				*field.dest = text
			}
		}
		if err := guest.validate(cfg.Runtime); err != nil {
			return err
		}
		cfg.Guest = guest
	}
	if configVal, hasConfig := agentObj["config"]; hasConfig {
		cfg.Config = decodeSRTConfig(configVal)
	}
	cfg.Args = extractStringList(agentObj["args"])
	cfg.Env = extractStringMap(agentObj["env"])
	cfg.Mounts = extractStringList(agentObj["mounts"])
	cfg.AllowHostPorts = extractIntList(agentObj["allow-host-ports"])

	if nvxVal, hasNVX := agentObj["nvx"]; hasNVX && nvxVal != nil {
		encoded, err := json.Marshal(nvxVal)
		if err != nil {
			return fmt.Errorf("sandbox.agent.nvx: failed to encode configuration: %w", err)
		}
		var nvxConfig AgentNVXConfig
		if err := json.Unmarshal(encoded, &nvxConfig); err != nil {
			return fmt.Errorf("sandbox.agent.nvx: invalid configuration: %w", err)
		}
		cfg.NVX = &nvxConfig
	}

	if imagesObj, ok := agentObj["images"].(map[string]any); ok {
		cfg.Images = make(map[string]string, len(imagesObj))
		for role, value := range imagesObj {
			normalized := ImageRoleFromFrontmatter(role)
			if valueStr, ok := value.(string); ok {
				cfg.Images[normalized] = strings.TrimSpace(valueStr)
				continue
			}
			// Preserve non-string values so validation reports an actionable error.
			cfg.Images[normalized] = fmt.Sprintf("%v", value)
		}
	}

	if targetsObj, ok := agentObj["targets"].(map[string]any); ok {
		cfg.Targets = make(map[string]*AgentAPIProxyTargetConfig, len(targetsObj))
		for provider, targetAny := range targetsObj {
			targetObj, ok := targetAny.(map[string]any)
			if !ok {
				continue
			}
			target := &AgentAPIProxyTargetConfig{}
			if s, ok := targetObj["auth-header"].(string); ok {
				target.AuthHeader = s
			}
			if s, ok := targetObj["auth-scheme"].(string); ok {
				target.AuthScheme = s
			}
			target.ExtraHeaders = extractStringMap(targetObj["extra-headers"])
			target.ExtraBodyFields = extractStringMap(targetObj["extra-body-fields"])
			if s, ok := targetObj["session-id"].(string); ok {
				target.SessionId = s
			}
			cfg.Targets[provider] = target
		}
	}

	return nil
}

func decodeMCPConfig(mcpVal any) (*MCPConfig, error) {
	if mcpVal == nil {
		return nil, nil
	}
	if mcpBool, ok := mcpVal.(bool); ok {
		if !mcpBool {
			return nil, nil
		}
		return nil, errors.New("sandbox.mcp: boolean true is not supported; provide an object or omit sandbox.mcp")
	}

	mcpObj, ok := mcpVal.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("sandbox.mcp must be an object or false, got %T", mcpVal)
	}

	cfg := &MCPConfig{
		Args:           extractStringList(mcpObj["args"]),
		EntrypointArgs: extractStringList(mcpObj["entrypoint-args"]),
		Env:            extractStringMap(mcpObj["env"]),
		Mounts:         extractStringList(mcpObj["mounts"]),
		// Frontmatter uses trusted-bots; trustedBots is the generated gateway JSON field.
		TrustedBots: extractStringList(mcpObj["trusted-bots"]),
	}

	if s, ok := mcpObj["container"].(string); ok {
		cfg.Container = s
	}
	if s, ok := mcpObj["version"].(string); ok {
		cfg.Version = s
	}
	if s, ok := mcpObj["entrypoint"].(string); ok {
		cfg.Entrypoint = s
	}
	if port, ok := extractInt(mcpObj["port"]); ok {
		cfg.Port = port
	}
	if s, ok := mcpObj["agent-id"].(string); ok {
		cfg.AgentID = s
	}
	if s, ok := mcpObj["domain"].(string); ok {
		cfg.Domain = s
	}
	decodeMCPPayloadAndKeepalive(mcpObj, cfg)
	return cfg, nil
}

func decodeMCPPayloadAndKeepalive(mcpObj map[string]any, cfg *MCPConfig) {
	for _, key := range []string{"payloadDir", "payload-dir"} {
		if s, ok := mcpObj[key].(string); ok {
			cfg.PayloadDir = s
			break
		}
	}
	for _, key := range []string{"payloadPathPrefix", "payload-path-prefix"} {
		if s, ok := mcpObj[key].(string); ok {
			cfg.PayloadPathPrefix = s
			break
		}
	}
	for _, key := range []string{"payloadSizeThreshold", "payload-size-threshold"} {
		if n, ok := extractInt(mcpObj[key]); ok && n != 0 {
			cfg.PayloadSizeThreshold = n
			break
		}
	}
	for _, key := range []string{"keepaliveInterval", "keepalive-interval"} {
		if raw, exists := mcpObj[key]; exists {
			if n, ok := extractInt(raw); ok {
				cfg.KeepaliveInterval = n
			}
			// Break when the key exists (even if 0) to avoid picking up a second key variant.
			break
		}
	}
}

func decodeSRTConfig(configVal any) *RuntimeConfig {
	configObj, ok := configVal.(map[string]any)
	if !ok {
		return nil
	}

	srtConfig := &RuntimeConfig{}
	if networkObj, ok := configObj["network"].(map[string]any); ok {
		netCfg := &SRTNetworkConfig{
			AllowedDomains:   extractStringList(networkObj["allowed-domains"]),
			BlockedDomains:   extractStringList(networkObj["blocked-domains"]),
			AllowUnixSockets: extractStringList(networkObj["allow-unix-sockets"]),
		}
		if b, ok := networkObj["allow-local-binding"].(bool); ok {
			netCfg.AllowLocalBinding = b
		}
		if b, ok := networkObj["allow-all-unix-sockets"].(bool); ok {
			netCfg.AllowAllUnixSockets = b
		}
		srtConfig.Network = netCfg
	}

	if fsObj, ok := configObj["filesystem"].(map[string]any); ok {
		fsCfg := &SRTFilesystemConfig{}
		if list, present := extractStringListPreserveEmpty(fsObj["deny-read"]); present {
			fsCfg.DenyRead = list
		}
		if list, present := extractStringListPreserveEmpty(fsObj["allow-write"]); present {
			fsCfg.AllowWrite = list
		}
		if list, present := extractStringListPreserveEmpty(fsObj["deny-write"]); present {
			fsCfg.DenyWrite = list
		}
		srtConfig.Filesystem = fsCfg
	}

	if violationsObj, ok := configObj["ignore-violations"].(map[string]any); ok {
		violations := make(map[string][]string, len(violationsObj))
		for key, val := range violationsObj {
			if list := extractStringList(val); list != nil {
				violations[key] = list
			} else if _, isSlice := val.([]any); isSlice {
				violations[key] = nil
			}
		}
		srtConfig.IgnoreViolations = violations
	}

	if b, ok := configObj["enable-weaker-nested-sandbox"].(bool); ok {
		srtConfig.EnableWeakerNestedSandbox = b
	}
	return srtConfig
}

func extractStringList(raw any) []string {
	switch values := raw.(type) {
	case []string:
		if len(values) == 0 {
			return nil
		}
		return slices.Clone(values)
	case []any:
		var out []string
		for _, item := range values {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func extractStringListPreserveEmpty(raw any) ([]string, bool) {
	switch values := raw.(type) {
	case []string:
		out := make([]string, len(values))
		copy(out, values)
		return out, true
	case []any:
		out := make([]string, 0, len(values))
		for _, item := range values {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func extractStringMap(raw any) map[string]string {
	switch m := raw.(type) {
	case map[string]string:
		return maps.Clone(m)
	case map[string]any:
		out := make(map[string]string, len(m))
		for key, value := range m {
			if s, ok := value.(string); ok {
				out[key] = s
			}
		}
		return out
	default:
		return nil
	}
}

func extractInt(raw any) (int, bool) {
	switch v := raw.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case uint:
		return int(v), true
	case uint64:
		return int(v), true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

func extractIntList(raw any) []int {
	switch values := raw.(type) {
	case []int:
		return slices.Clone(values)
	case []any:
		var out []int
		for _, item := range values {
			switch v := item.(type) {
			case int:
				out = append(out, v)
			case int64:
				out = append(out, int(v))
			case uint:
				out = append(out, int(v))
			case uint64:
				out = append(out, int(v))
			case float64:
				if float64(int(v)) == v {
					out = append(out, int(v))
				}
			}
		}
		return out
	default:
		return nil
	}
}
