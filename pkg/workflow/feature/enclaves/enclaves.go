// Package enclaves owns decoding, validation, and pure configuration queries
// for the top-level enclaves workflow setting.
package enclaves

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// FieldName is the top-level frontmatter key for enclave executors.
	FieldName = "enclaves"

	// RuntimeDocker is the default Docker enclave executor runtime.
	RuntimeDocker = "docker"
	// RuntimeCloudHypervisor selects the experimental Cloud Hypervisor microVM enclave runtime.
	RuntimeCloudHypervisor = "cloud-hypervisor"

	// GitHubIssuesProfile is the deprecated CLI profile name for static GitHub issues access.
	GitHubIssuesProfile = "issues-read-v1"
	// DynamicGitHubPolicy is the supported policy version for dynamic repository enclaves.
	DynamicGitHubPolicy = "github-repository-read-v1"
	// MaxDynamicTimeoutSeconds bounds enclaves[].timeout for dynamic enclaves.
	// It matches gh-aw-firewall's MAX_ENCLAVE_TIMEOUT_SECONDS preflight limit
	// and the awf-config schema, so gh-aw and AWF cannot disagree about what compiles.
	MaxDynamicTimeoutSeconds = 4740
)

var (
	repoPattern            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
	dynamicSelectorPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38})/[a-z0-9._-]{1,100}$`)
	dynamicOwnerPattern    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38})$`)
	auditLabelPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

	agentGitHubDefaultTools = []string{"list_issues", "issue_read"}

	agentGitHubSupportedTools = map[string]struct{}{
		"list_issues": {},
		"issue_read":  {},
	}

	agentGitHubValidIntegrityLevels = map[string]struct{}{
		"none":       {},
		"unapproved": {},
		"approved":   {},
		"merged":     {},
	}
)

// DefaultAgentGitHubTools returns a fresh copy of the default GitHub tools
// exposed to enclave agents.
func DefaultAgentGitHubTools() []string {
	return append([]string(nil), agentGitHubDefaultTools...)
}

// Config holds decoded enclave executor configurations from workflow
// frontmatter, together with the narrow parse-time workflow_dispatch-only
// trigger fact supplied by the compiler adapter for acceptance validation.
// Its zero value means no enclaves are configured.
type Config struct {
	Entries              []*Entry
	WorkflowDispatchOnly bool
}

// Repository declares a static repository and its disclosure sensitivity level.
type Repository struct {
	Repo        string `json:"repo"`
	Sensitivity string `json:"sensitivity"`
}

// Entry configures one AWF repository executor or a standalone HTTP server.
type Entry struct {
	Script         *ScriptConfig  `json:"script,omitempty"`
	Agent          *AgentConfig   `json:"agent,omitempty"`
	Server         *ServerConfig  `json:"server,omitempty"`
	Repos          []*Repository  `json:"repos,omitempty"`
	Dynamic        *DynamicPolicy `json:"dynamic,omitempty"`
	Runtime        string         `json:"runtime,omitempty"`
	Image          string         `json:"image,omitempty"`
	Timeout        int            `json:"timeout,omitempty"`
	MemoryLimit    string         `json:"memory-limit,omitempty"`
	CPULimit       string         `json:"cpu-limit,omitempty"`
	PIDsLimit      int            `json:"pids-limit,omitempty"`
	TmpfsLimit     string         `json:"tmpfs-limit,omitempty"`
	MaxOutputBytes int            `json:"max-output-bytes,omitempty"`
	MaxInvocations int            `json:"max-invocations,omitempty"`
}

// ScriptConfig configures a script enclave executor.
type ScriptConfig struct {
	MaxScriptBytes int `json:"max-script-bytes,omitempty"`
}

// AgentConfig configures an agent enclave executor.
type AgentConfig struct {
	Engine           string             `json:"engine,omitempty"`
	Profile          string             `json:"profile,omitempty"`
	Model            string             `json:"model,omitempty"`
	MaxTaskBytes     int                `json:"max-task-bytes,omitempty"`
	MaxModelRequests int                `json:"max-model-requests,omitempty"`
	MaxModelTokens   int                `json:"max-model-tokens,omitempty"`
	GitHub           *AgentGitHubConfig `json:"github,omitempty"`
	Tools            *AgentToolsConfig  `json:"tools,omitempty"`
}

// AgentGitHubConfig configures the deprecated agent.github.cli profile.
type AgentGitHubConfig struct {
	CLI string `json:"cli"`
}

// AgentToolsConfig configures tools exposed inside an agent enclave.
type AgentToolsConfig struct {
	GitHub *AgentGitHubToolConfig `json:"github,omitempty"`
}

// AgentGitHubToolConfig configures GitHub MCP tool access inside an agent enclave.
type AgentGitHubToolConfig struct {
	Allowed      []string `json:"allowed,omitempty"`
	AllowedRepos []string `json:"allowed-repos,omitempty"`
	MinIntegrity string   `json:"min-integrity,omitempty"`
}

// DynamicPolicy configures bounded runtime repository discovery for an agent enclave.
type DynamicPolicy struct {
	AllowedOwners       []string       `json:"allowed-owners,omitempty"`
	AllowedRepositories []string       `json:"allowed-repositories,omitempty"`
	Sensitivity         string         `json:"sensitivity"`
	GitHubPolicy        string         `json:"github-policy"`
	MaxRepositories     int            `json:"max-repositories"`
	Quotas              *DynamicQuotas `json:"quotas,omitempty"`
	AuditLabels         []string       `json:"audit-labels,omitempty"`
	ExpiresAt           string         `json:"expires-at"`
}

// DynamicQuotas configures aggregate runtime quotas for a dynamic repository enclave.
type DynamicQuotas struct {
	MaxInvocations      int `json:"max-invocations"`
	MaxOutputBytes      int `json:"max-output-bytes"`
	MaxExecutionSeconds int `json:"max-execution-seconds"`
}

// UnmarshalJSON preserves the explicit null marker produced by YAML `script:`.
func (e *Entry) UnmarshalJSON(data []byte) error {
	type entryAlias Entry
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var decoded entryAlias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if _, ok := raw["server"]; ok || decoded.Server != nil {
		if err := checkServerFields(raw); err != nil {
			return err
		}
	}
	*e = Entry(decoded)
	if script, ok := raw["script"]; ok && string(script) == "null" {
		e.Script = &ScriptConfig{}
	}
	return nil
}

// Decode decodes the workflow's enclaves section into a typed Config.
// Absent, null, or empty sections return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	data, err := json.Marshal(section)
	if err != nil {
		return Config{}, fmt.Errorf("invalid enclaves configuration: %w", err)
	}
	var entries []*Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return Config{}, fmt.Errorf("invalid enclaves configuration: %w", err)
	}
	if len(entries) == 0 {
		return Config{}, nil
	}
	return Config{Entries: entries}, nil
}

// Enabled reports whether at least one enclave entry is configured.
func (c Config) Enabled() bool {
	return len(c.Entries) > 0
}

// Server returns the configured HTTP server, or nil for repository executors.
func (c Config) Server() *ServerConfig {
	for _, entry := range c.Entries {
		if entry != nil && entry.Server != nil {
			return entry.Server
		}
	}
	return nil
}

// IsCloudHypervisor includes the server runtime default, unlike repository executors.
func (e *Entry) IsCloudHypervisor() bool {
	if e == nil {
		return false
	}
	if e.Server != nil {
		return e.Server.Runtime == "" || e.Server.Runtime == RuntimeCloudHypervisor
	}
	return e.Runtime == RuntimeCloudHypervisor
}

// HasCloudHypervisor reports whether any enclave entry selects the cloud-hypervisor runtime.
func (c Config) HasCloudHypervisor() bool {
	for _, entry := range c.Entries {
		if entry.IsCloudHypervisor() {
			return true
		}
	}
	return false
}

// StaticGitHubAgent returns the first static agent enclave configured with GitHub access.
func (c Config) StaticGitHubAgent() *Entry {
	for _, entry := range c.Entries {
		if entry == nil || entry.Agent == nil || entry.Dynamic != nil {
			continue
		}
		if entry.Agent.GitHub != nil && entry.Agent.GitHub.CLI == GitHubIssuesProfile {
			return entry
		}
		if entry.GitHubTools() != nil {
			return entry
		}
	}
	return nil
}

// GitHubIssuesEnabled reports whether a static GitHub agent enclave is configured.
func (c Config) GitHubIssuesEnabled() bool {
	return c.StaticGitHubAgent() != nil
}

// DynamicPolicyEntry returns the first agent enclave configured with a dynamic repository policy.
func (c Config) DynamicPolicyEntry() *Entry {
	for _, entry := range c.Entries {
		if entry == nil || entry.Agent == nil {
			continue
		}
		if entry.Dynamic != nil {
			return entry
		}
	}
	return nil
}

// DynamicPolicyEnabled reports whether a dynamic repository enclave is configured.
func (c Config) DynamicPolicyEnabled() bool {
	return c.DynamicPolicyEntry() != nil
}

// GitHubDelegationEnabled reports whether static or dynamic GitHub delegation is needed.
func (c Config) GitHubDelegationEnabled() bool {
	return c.GitHubIssuesEnabled() || c.DynamicPolicyEnabled()
}

// EnabledTools returns the enclave MCP tool names enabled by the configured entries.
func (c Config) EnabledTools() []string {
	var tools []string
	agentEnabled := false
	for _, entry := range c.Entries {
		if entry == nil {
			continue
		}
		if entry.Script != nil {
			tools = append(tools, "enclave_run_script")
		}
		if entry.Agent != nil && !agentEnabled {
			tools = append(tools, "enclave_run_agent")
			agentEnabled = true
		}
		if entry.Server != nil {
			tools = append(tools, "enclave_http_request")
		}
	}
	return tools
}

// HasTrustedSensitivity reports whether any static repository declares sensitivity "trusted".
func (c Config) HasTrustedSensitivity() bool {
	for _, entry := range c.Entries {
		if entry == nil {
			continue
		}
		for _, repo := range entry.Repos {
			if repo != nil && repo.Sensitivity == "trusted" {
				return true
			}
		}
	}
	return false
}

// AgentRepositories collects static repositories declared on agent enclave entries.
func (c Config) AgentRepositories() []*Repository {
	var repos []*Repository
	for _, entry := range c.Entries {
		if entry != nil && entry.Agent != nil {
			repos = append(repos, entry.Repos...)
		}
	}
	return repos
}

// Executor returns the entry's executor kind if unambiguous.
func (e *Entry) Executor() (string, bool) {
	if e == nil {
		return "", false
	}
	if e.Server != nil {
		if e.Script != nil || e.Agent != nil {
			return "", false
		}
		return "server", true
	}
	if e.Script != nil && e.Agent == nil {
		return "script", true
	}
	if e.Agent != nil && e.Script == nil {
		return "agent", true
	}
	return "", false
}

// GitHubTools returns the entry's agent.tools.github config, or nil if unset.
func (e *Entry) GitHubTools() *AgentGitHubToolConfig {
	if e == nil || e.Agent == nil || e.Agent.Tools == nil {
		return nil
	}
	return e.Agent.Tools.GitHub
}

// GitHubAllowedRepos returns the effective GitHub repository allowlist for the entry.
func (e *Entry) GitHubAllowedRepos() []string {
	if e == nil {
		return []string{}
	}
	github := e.GitHubTools()
	if github != nil && len(github.AllowedRepos) > 0 {
		return append([]string(nil), github.AllowedRepos...)
	}
	repos := make([]string, 0, len(e.Repos))
	for _, repo := range e.Repos {
		if repo != nil {
			repos = append(repos, repo.Repo)
		}
	}
	return repos
}

// MatchesDynamicSelectorPattern reports whether repo matches the lowercase
// owner/repo syntax pattern used by enclave diagnostics and dynamic selectors.
func MatchesDynamicSelectorPattern(repo string) bool {
	return dynamicSelectorPattern.MatchString(repo)
}

// IsCanonicalDynamicSelector reports whether repo is a canonical lowercase
// owner/repo selector with no path traversal segments.
func IsCanonicalDynamicSelector(repo string) bool {
	if !dynamicSelectorPattern.MatchString(repo) {
		return false
	}
	parts := strings.SplitN(repo, "/", 2)
	return len(parts) == 2 && parts[1] != "." && parts[1] != ".." && !strings.Contains(parts[1], "..")
}

// Validate checks all self-contained enclave entry, repository, sensitivity,
// GitHub tool, and dynamic policy rules.
func (c Config) Validate() error {
	if !c.Enabled() {
		return nil
	}
	if len(c.Entries) > 1 && c.Server() != nil {
		return errors.New("enclaves: a server must be the only entry; remove other executors")
	}
	seenTypes := make(map[string]struct{}, len(c.Entries))
	repositorySensitivities := make(map[string]string)
	for i, entry := range c.Entries {
		if err := validateEntry(i, entry, seenTypes, repositorySensitivities); err != nil {
			return err
		}
	}
	return nil
}

func validateEntry(index int, enclave *Entry, seenTypes map[string]struct{}, repositorySensitivities map[string]string) error {
	if enclave == nil {
		return fmt.Errorf("enclaves[%d] must be an object. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index)
	}
	enclaveType, ok := enclave.Executor()
	if !ok {
		return fmt.Errorf("enclaves[%d] must contain exactly one of script or agent or server. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index)
	}
	if enclaveType == "server" {
		return validateServer(index, enclave)
	}
	if _, ok := seenTypes[enclaveType]; ok {
		return fmt.Errorf("enclaves contains duplicate executor type %q; each type may appear at most once. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential\n  - agent:\n      model: gpt-5\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", enclaveType)
	}
	seenTypes[enclaveType] = struct{}{}
	if enclaveType == "agent" && enclave.Agent.Model == "" {
		return fmt.Errorf("enclaves[%d].agent.model is required. Example:\n\nenclaves:\n  - agent:\n      model: gpt-5\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index)
	}
	if enclaveType == "agent" && enclave.Agent.GitHub != nil && enclave.GitHubTools() != nil {
		return fmt.Errorf("enclaves[%d].agent.github and enclaves[%d].agent.tools.github cannot both be set. Use only one enclave GitHub configuration shape. Example:\n\nenclaves:\n  - agent:\n      model: gpt-5\n      tools:\n        github:\n          allowed: [list_issues]\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, index)
	}
	if enclaveType == "agent" && enclave.Agent.GitHub != nil && enclave.Agent.GitHub.CLI != "" && enclave.Agent.GitHub.CLI != GitHubIssuesProfile {
		return fmt.Errorf("enclaves[%d].agent.github.cli must be %q. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, GitHubIssuesProfile)
	}
	if enclaveType == "script" && enclave.Dynamic != nil {
		return fmt.Errorf("enclaves[%d].dynamic is only supported for agent entries; script enclaves must declare static repos. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if len(enclave.Repos) > 0 && enclave.Dynamic != nil {
		return fmt.Errorf("enclaves[%d] must declare either static repos or dynamic, not both. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if len(enclave.Repos) == 0 && enclave.Dynamic == nil {
		return fmt.Errorf("enclaves[%d] must declare either non-empty static repos or a dynamic repository policy. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	nonPublicRepositories := 0
	var err error
	if enclave.Dynamic != nil {
		if err := validateDynamicPolicy(index, enclave); err != nil {
			return err
		}
	} else {
		nonPublicRepositories, err = validateRepositories(index, enclave, repositorySensitivities)
	}
	if err != nil {
		return err
	}
	if enclaveType == "agent" && enclave.GitHubTools() != nil {
		if err := validateGitHubTools(index, enclave); err != nil {
			return err
		}
	}
	if enclaveType == "agent" && enclave.Agent.GitHub != nil && enclave.Agent.GitHub.CLI == GitHubIssuesProfile && nonPublicRepositories > 1 {
		return fmt.Errorf("enclaves[%d].agent.github.cli %q supports at most one non-public repository, but %d were configured", index, GitHubIssuesProfile, nonPublicRepositories)
	}
	return nil
}

func validateDynamicPolicy(index int, enclave *Entry) error {
	policy := enclave.Dynamic
	if policy == nil {
		return nil
	}
	if len(policy.AllowedOwners) == 0 && len(policy.AllowedRepositories) == 0 {
		return fmt.Errorf("enclaves[%d].dynamic must declare allowed-owners or allowed-repositories. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	for ownerIndex, owner := range policy.AllowedOwners {
		if !dynamicOwnerPattern.MatchString(owner) {
			return fmt.Errorf("enclaves[%d].dynamic.allowed-owners[%d] must be a canonical lowercase ASCII owner matching ^[a-z0-9](?:[a-z0-9-]{0,38})$. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, ownerIndex)
		}
	}
	for repoIndex, repo := range policy.AllowedRepositories {
		if !IsCanonicalDynamicSelector(repo) {
			return fmt.Errorf("enclaves[%d].dynamic.allowed-repositories[%d] must use canonical dynamic selector form ^[a-z0-9](?:[a-z0-9-]{0,38})/(?!\\.\\.?$)(?!.*\\.\\.)[a-z0-9._-]{1,100}$. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, repoIndex)
		}
	}
	switch policy.Sensitivity {
	case "public", "trusted", "internal", "confidential", "sealed":
	default:
		return fmt.Errorf("enclaves[%d].dynamic.sensitivity must be public, trusted, internal, confidential, or sealed. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if policy.GitHubPolicy != DynamicGitHubPolicy {
		return fmt.Errorf("enclaves[%d].dynamic.github-policy must be %q. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, DynamicGitHubPolicy)
	}
	if policy.MaxRepositories <= 0 {
		return fmt.Errorf("enclaves[%d].dynamic.max-repositories must be a positive finite integer. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if policy.Quotas == nil || policy.Quotas.MaxInvocations <= 0 || policy.Quotas.MaxOutputBytes <= 0 || policy.Quotas.MaxExecutionSeconds <= 0 {
		return fmt.Errorf("enclaves[%d].dynamic.quotas must declare positive max-invocations, max-output-bytes, and max-execution-seconds. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if len(policy.AuditLabels) == 0 {
		return fmt.Errorf("enclaves[%d].dynamic.audit-labels must contain at least one audit label. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	for labelIndex, label := range policy.AuditLabels {
		if !auditLabelPattern.MatchString(label) {
			return fmt.Errorf("enclaves[%d].dynamic.audit-labels[%d] must match [A-Za-z0-9][A-Za-z0-9_.:-]{0,127}. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, labelIndex)
		}
	}
	if err := validateDynamicBounds(index, enclave, policy); err != nil {
		return err
	}
	if github := enclave.GitHubTools(); github != nil {
		if len(github.AllowedRepos) > 0 || github.MinIntegrity != "" {
			return fmt.Errorf("enclaves[%d].agent.tools.github cannot set allowed-repos or min-integrity with dynamic repository policy. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
		}
		if len(github.Allowed) > 0 && !sameStringSet(github.Allowed, agentGitHubDefaultTools) {
			return fmt.Errorf("enclaves[%d].agent.tools.github.allowed must match %s when dynamic.github-policy is %q. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, strings.Join(agentGitHubDefaultTools, ", "), DynamicGitHubPolicy)
		}
	}
	return nil
}

func validateDynamicBounds(index int, enclave *Entry, policy *DynamicPolicy) error {
	if _, err := time.Parse(time.RFC3339, policy.ExpiresAt); err != nil {
		return fmt.Errorf("enclaves[%d].dynamic.expires-at must be an absolute RFC3339 timestamp: %w", index, err)
	}
	// expires-at is an upper bound only; runtime clamps the effective envelope
	// expiry to min(expires-at, job-start + workflow timeout), so checked-in
	// timestamps are not compared against compile-time time.Now().
	cpuLimit, err := strconv.ParseFloat(enclave.CPULimit, 64)
	if err != nil || cpuLimit <= 0 {
		return fmt.Errorf("enclaves[%d].cpu-limit must be a positive finite value. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if enclave.Timeout <= 0 || enclave.MemoryLimit == "" || enclave.PIDsLimit <= 0 || enclave.TmpfsLimit == "" || enclave.MaxOutputBytes <= 0 || enclave.MaxInvocations <= 0 {
		return fmt.Errorf("enclaves[%d] dynamic agent entries must declare finite timeout, memory-limit, cpu-limit, pids-limit, tmpfs-limit, max-output-bytes, and max-invocations. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	if enclave.Timeout > MaxDynamicTimeoutSeconds {
		return fmt.Errorf("enclaves[%d].timeout must be at most %d seconds for dynamic enclaves, got %d. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index, MaxDynamicTimeoutSeconds, enclave.Timeout)
	}
	if enclave.Agent.MaxTaskBytes <= 0 || enclave.Agent.MaxModelRequests <= 0 || enclave.Agent.MaxModelTokens <= 0 {
		return fmt.Errorf("enclaves[%d].agent dynamic entries must declare finite max-task-bytes, max-model-requests, and max-model-tokens. Example: enclaves: [{repos: [\"owner/repo\"]}] or enclaves: [{dynamic: {allowed-owners: [\"owner\"]}}]", index)
	}
	return nil
}

func validateGitHubTools(index int, enclave *Entry) error {
	github := enclave.GitHubTools()
	if github == nil {
		return nil
	}
	if len(github.Allowed) == 0 {
		return fmt.Errorf("enclaves[%d].agent.tools.github.allowed must contain at least one supported tool. Supported values: list_issues, issue_read. Example:\n\nenclaves:\n  - agent:\n      model: gpt-5\n      tools:\n        github:\n          allowed: [list_issues]\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index)
	}
	for _, tool := range github.Allowed {
		if _, ok := agentGitHubSupportedTools[tool]; !ok {
			return fmt.Errorf("enclaves[%d].agent.tools.github.allowed contains unsupported tool %q. Supported values: list_issues, issue_read. Example:\n\nenclaves:\n  - agent:\n      model: gpt-5\n      tools:\n        github:\n          allowed: [list_issues, issue_read]\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, tool)
		}
	}
	if github.MinIntegrity != "" {
		if _, ok := agentGitHubValidIntegrityLevels[github.MinIntegrity]; !ok {
			return fmt.Errorf("enclaves[%d].agent.tools.github.min-integrity must be one of: none, unapproved, approved, merged. Example:\n\nenclaves:\n  - agent:\n      model: gpt-5\n      tools:\n        github:\n          allowed: [list_issues]\n          min-integrity: approved\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index)
		}
	}
	if len(github.AllowedRepos) == 0 {
		return nil
	}
	allowedRepos := make(map[string]struct{}, len(enclave.Repos))
	for _, repo := range enclave.Repos {
		if repo != nil {
			allowedRepos[strings.ToLower(repo.Repo)] = struct{}{}
		}
	}
	for _, repo := range github.AllowedRepos {
		if _, ok := allowedRepos[strings.ToLower(repo)]; !ok {
			return fmt.Errorf("enclaves[%d].agent.tools.github.allowed-repos entry %q must be declared in enclaves[%d].repos. Example:\n\nenclaves:\n  - agent:\n      model: gpt-5\n      tools:\n        github:\n          allowed: [list_issues]\n          allowed-repos: [org/my-repo]\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, repo, index)
		}
	}
	return nil
}

func validateRepositories(index int, enclave *Entry, repositorySensitivities map[string]string) (int, error) {
	if len(enclave.Repos) == 0 {
		return 0, fmt.Errorf("enclaves[%d].repos must contain at least one repository. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index)
	}
	seenInEnclave := make(map[string]struct{}, len(enclave.Repos))
	nonPublicRepositories := 0
	for repoIndex, repo := range enclave.Repos {
		if repo == nil {
			return 0, fmt.Errorf("enclaves[%d].repos[%d] must be an object. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, repoIndex)
		}
		parts := strings.SplitN(repo.Repo, "/", 2)
		if !repoPattern.MatchString(repo.Repo) || len(parts) != 2 || parts[1] == "." || parts[1] == ".." || strings.Contains(parts[1], "..") {
			return 0, fmt.Errorf("enclaves[%d].repos[%d].repo must be a bare owner/repository slug (e.g. org/my-repo). Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, repoIndex)
		}
		key := strings.ToLower(repo.Repo)
		if _, ok := seenInEnclave[key]; ok {
			return 0, fmt.Errorf("enclaves[%d].repos contains duplicate repository %q; each repository may appear at most once per enclave entry. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, repo.Repo)
		}
		seenInEnclave[key] = struct{}{}
		switch repo.Sensitivity {
		case "public", "trusted", "internal", "confidential", "sealed":
		default:
			return 0, fmt.Errorf("enclaves[%d].repos[%d].sensitivity must be public, trusted, internal, confidential, or sealed. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", index, repoIndex)
		}
		if repo.Sensitivity != "public" && repo.Sensitivity != "trusted" {
			nonPublicRepositories++
		}
		if sensitivity, ok := repositorySensitivities[key]; ok && sensitivity != repo.Sensitivity {
			return 0, fmt.Errorf("repository %q must use the same sensitivity across enclave types; all enclave entries for a given repository must declare the same sensitivity. Example:\n\nenclaves:\n  - script:\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential\n  - agent:\n      model: gpt-5\n    repos:\n      - repo: org/my-repo\n        sensitivity: confidential", repo.Repo)
		}
		repositorySensitivities[key] = repo.Sensitivity
	}
	return nonPublicRepositories, nil
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, value := range a {
		seen[value]++
	}
	for _, value := range b {
		seen[value]--
		if seen[value] < 0 {
			return false
		}
	}
	return true
}
