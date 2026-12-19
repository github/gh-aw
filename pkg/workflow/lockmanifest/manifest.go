// Package lockmanifest reads and writes the inventory embedded in compiled workflow headers.
package lockmanifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeUpdateManifestLog = logger.New("workflow:safe_update_manifest")

// ghawManifestPattern matches a "# gh-aw-manifest: {...}" line in a lock file header.
var ghawManifestPattern = regexp.MustCompile(`#\s*gh-aw-manifest:\s*(\{.+\})`)

// Version is the current schema version for the GHAW manifest header.
const Version = 1

// Action represents a single GitHub Action referenced in a compiled workflow.
type Action struct {
	Repo    string `json:"repo"`
	SHA     string `json:"sha"`
	Version string `json:"version,omitempty"`
}

// Container represents a Docker container image referenced in a compiled workflow.
// It records the original mutable tag, the resolved SHA-256 digest (when available),
// and the full pinned reference that combines both.
type Container struct {
	Image       string `json:"image"`                  // Original tag, e.g. "node:lts-alpine"
	Digest      string `json:"digest,omitempty"`       // SHA-256 digest, e.g. "sha256:abc123..."
	PinnedImage string `json:"pinned_image,omitempty"` // Full ref, e.g. "node:lts-alpine@sha256:abc123..."
}

// ResolutionFailure represents an action-ref pinning failure captured
// during compilation. These failures are embedded for lock-file auditing.
type ResolutionFailure struct {
	Repo      string `json:"repo"`
	Ref       string `json:"ref"`
	ErrorType string `json:"error_type"`
}

// MemoryValidationScript represents a custom memory validation
// script without storing its potentially sensitive source in the lock file.
type MemoryValidationScript struct {
	Memory            string `json:"memory"`
	SHA256            string `json:"sha256,omitempty"`
	JSONSchemasSHA256 string `json:"json_schemas_sha256,omitempty"`
}

// MCPServer represents an MCP server exposed to the agent and the
// tool names recorded at compile time for that server.
type MCPServer struct {
	Name        string   `json:"name"`
	Tools       []string `json:"tools,omitempty"`
	ToolsSource string   `json:"tools_source,omitempty"`
}

// DetectionPolicy records the effective compiler policy independently
// of the jobs, so deleting a detection job cannot masquerade as a disabled policy.
type DetectionPolicy struct {
	Mode      string `json:"mode"`
	Condition string `json:"condition,omitempty"`
}

// WorkQueue records compiler-derived work-queue worker metadata.
type WorkQueue struct {
	Worker bool `json:"worker"`
}

// ConnectorConfig records parsed trigger configuration for CAO.
type ConnectorConfig struct {
	Alias   string         `json:"alias"`
	Trigger string         `json:"trigger"`
	Config  map[string]any `json:"config"`
}

// Manifest is the single-line JSON payload embedded as a "# gh-aw-manifest: ..."
// comment in generated lock files. It records the secrets, external actions, and
// container images that were detected at the time the lock file was last compiled
// so that subsequent compilations can detect newly introduced secrets when safe
// update mode is enabled. Webhook subscriptions and connector configs provide
// discovery metadata for CAO.
type Manifest struct {
	Version                     int                                `json:"version"`
	Secrets                     []string                           `json:"secrets"`
	DynamicSecretReferences     []string                           `json:"dynamic_secret_references,omitempty"`
	Actions                     []Action                           `json:"actions"`
	Skills                      []string                           `json:"skills,omitempty"`                    // frontmatter skill specs (owner/repo@sha or owner/repo/skill/path@sha), sorted
	Plugins                     []string                           `json:"plugins,omitempty"`                   // frontmatter plugin specs (owner/repository[/path]@sha), sorted
	ResolutionFailures          []ResolutionFailure                `json:"resolution_failures,omitempty"`       // unresolved action-ref pinning failures
	Containers                  []Container                        `json:"containers,omitempty"`                // container images used, with digest when available
	Redirect                    string                             `json:"redirect,omitempty"`                  // frontmatter redirect target for moved workflows
	HasPullRequest              bool                               `json:"has_pull_request,omitempty"`          // whether on: includes pull_request
	HasPullRequestTarget        bool                               `json:"has_pull_request_target,omitempty"`   // whether on: includes pull_request_target
	MemoryValidationScripts     []MemoryValidationScript           `json:"memory_validation_scripts,omitempty"` // custom repo/cache memory validation scripts, hashed
	MCPServers                  []MCPServer                        `json:"mcp_servers"`                         // MCP servers/tools exposed to the agent, independent of engine-specific allowlist syntax
	ThreatDetectionSuppressions []model.ThreatDetectionSuppression `json:"threat_detection_suppressions,omitempty"`
	ThreatDetection             *DetectionPolicy                   `json:"threat_detection,omitempty"`
	Admission                   bool                               `json:"admission"`
	SafeOutputAuthorization     map[string]string                  `json:"safe_output_authorization,omitempty"`
	WebhookSubscriptions        []model.WebhookSubscription        `json:"webhook_subscriptions,omitempty"`
	WorkQueue                   *WorkQueue                         `json:"work_queue,omitempty"`
	ConnectorConfigs            []ConnectorConfig                  `json:"connector_configs,omitempty"`

	AgentMetadata  map[string]json.RawMessage   `json:"agent_metadata"`
	MetadataRefs   map[string]map[string]string `json:"metadata_refs,omitempty"`
	MetadataErrors map[string]string            `json:"metadata_errors,omitempty"`
}

// New builds a Manifest from the raw secret names, action reference
// strings, container image references, and skill specs produced at compile time.
//
// secretNames entries may include or omit the "secrets." prefix; the prefix is always
// stripped before storage so the manifest contains plain names (e.g. "GITHUB_TOKEN").
// actionRefs entries follow the format produced by CollectActionReferences, e.g.
//
//	"actions/checkout@abc1234 # v4"
//
// containers is the list of container image entries with full digest info (when available).
// skillSpecs is the list of skill references from the workflow frontmatter.
func New(secretNames []string, actionRefs []string, failures []ResolutionFailure, containers []Container, redirect string, skillSpecs []string, pluginSpecs []string, hasPR, hasPRTarget bool) *Manifest {
	safeUpdateManifestLog.Printf("Building gh-aw-manifest: raw_secrets=%d, raw_actions=%d, containers=%d, skills=%d, plugins=%d", len(secretNames), len(actionRefs), len(containers), len(skillSpecs), len(pluginSpecs))

	// Normalize secret names to plain names and deduplicate.
	seen := make(map[string]struct {
	})
	secrets := make([]string, 0, len(secretNames))
	for _, name := range secretNames {
		full := NormalizeSecretName(name)
		if !setutil.Contains(seen, full) {
			seen[full] = struct {
			}{}
			secrets = append(secrets, full)
		}
	}
	slices.Sort(secrets)

	actions := ParseActionRefs(actionRefs)
	resolutionFailures := normalizeResolutionFailures(failures)

	sortedContainers := normalizeManifestContainers(containers)

	safeUpdateManifestLog.Printf("Manifest built: version=%d, secrets=%d, actions=%d, containers=%d, skills=%d",
		Version, len(secrets), len(actions), len(sortedContainers), len(skillSpecs))

	sortedSkills := normalizeManifestSpecs(skillSpecs)
	sortedPlugins := normalizeManifestSpecs(pluginSpecs)

	return &Manifest{
		Version:              Version,
		Secrets:              secrets,
		Actions:              actions,
		Skills:               sortedSkills,
		Plugins:              sortedPlugins,
		ResolutionFailures:   resolutionFailures,
		Containers:           sortedContainers,
		Redirect:             strings.TrimSpace(redirect),
		HasPullRequest:       hasPR,
		HasPullRequestTarget: hasPRTarget,
		AgentMetadata:        map[string]json.RawMessage{},
	}
}

func NormalizeDynamicSecretReferences(references []string) []string {
	hashed := make([]string, 0, len(references))
	for _, reference := range references {
		reference = strings.TrimSpace(reference)
		if reference == "" {
			continue
		}
		hash := sha256.Sum256([]byte(reference))
		hashed = append(hashed, "sha256:"+hex.EncodeToString(hash[:]))
	}
	return normalizeManifestSpecs(hashed)
}

func normalizeManifestSpecs(specs []string) []string {
	seen := make(map[string]struct{}, len(specs))
	var sorted []string
	for _, spec := range specs {
		if spec != "" && !setutil.Contains(seen, spec) {
			seen[spec] = struct{}{}
			sorted = append(sorted, spec)
		}
	}
	slices.Sort(sorted)
	return sorted
}

func normalizeManifestContainers(containers []Container) []Container {
	seen := make(map[string]struct{}, len(containers))
	sorted := make([]Container, 0, len(containers))
	for _, container := range containers {
		if container.Image != "" && !setutil.Contains(seen, container.Image) {
			seen[container.Image] = struct{}{}
			sorted = append(sorted, container)
		}
	}
	slices.SortFunc(sorted, func(a, b Container) int {
		switch {
		case a.Image < b.Image:
			return -1
		case a.Image > b.Image:
			return 1
		default:
			return 0
		}
	})
	return sorted
}

// NormalizeSecretName ensures a secret identifier is stored as a plain name
// without the "secrets." prefix (e.g. "GITHUB_TOKEN" not "secrets.GITHUB_TOKEN").
// If the input already carries the "secrets." prefix it is stripped; otherwise
// the name is returned unchanged.
func NormalizeSecretName(name string) string {
	return strings.TrimPrefix(name, "secrets.")
}

// ParseActionRefs converts the action reference strings returned by
// CollectActionReferences into structured Action values.
//
// Accepted formats (produced by actionReferencePattern):
//
//	"actions/checkout@abc1234 # v4"   → repo=actions/checkout, sha=abc1234, version=v4
//	"actions/checkout@v4"             → repo=actions/checkout, sha=v4, version=v4
func ParseActionRefs(refs []string) []Action {
	seen := make(map[string]struct {
	})
	actions := make([]Action, 0, len(refs))

	for _, raw := range refs {
		ref := raw

		// Extract optional inline comment (e.g. "# v4") for the human-readable version tag.
		comment := ""
		if idx := strings.Index(ref, " # "); idx >= 0 {
			comment = strings.TrimSpace(ref[idx+3:])
			ref = strings.TrimSpace(ref[:idx])
		}

		// Split on the last "@" to separate repo from sha/version.
		at := strings.LastIndex(ref, "@")
		if at < 0 {
			continue
		}
		repo := ref[:at]
		sha := ref[at+1:]
		version := comment
		if version == "" {
			version = sha
		}

		key := repo + "@" + sha
		if setutil.Contains(seen, key) {
			continue
		}
		seen[key] = struct {
		}{}

		actions = append(actions, Action{
			Repo:    repo,
			SHA:     sha,
			Version: version,
		})
	}

	// Sort for deterministic output.
	slices.SortFunc(actions, func(a, b Action) int {
		if a.Repo != b.Repo {
			if a.Repo < b.Repo {
				return -1
			}
			return 1
		}
		switch {
		case a.SHA < b.SHA:
			return -1
		case a.SHA > b.SHA:
			return 1
		default:
			return 0
		}
	})

	return actions
}

func normalizeResolutionFailures(failures []ResolutionFailure) []ResolutionFailure {
	type failureKey struct {
		Repo      string
		Ref       string
		ErrorType string
	}
	seen := make(map[failureKey]bool)
	normalized := make([]ResolutionFailure, 0, len(failures))
	for _, f := range failures {
		repo := strings.TrimSpace(f.Repo)
		ref := strings.TrimSpace(f.Ref)
		errorType := strings.TrimSpace(f.ErrorType)
		if repo == "" || ref == "" || errorType == "" {
			continue
		}
		key := failureKey{Repo: repo, Ref: ref, ErrorType: errorType}
		if seen[key] {
			continue
		}
		seen[key] = true
		normalized = append(normalized, ResolutionFailure{
			Repo:      repo,
			Ref:       ref,
			ErrorType: errorType,
		})
	}
	slices.SortFunc(normalized, CompareResolutionFailures)
	return normalized
}

func CompareResolutionFailures(a, b ResolutionFailure) int {
	if order := strings.Compare(a.Repo, b.Repo); order != 0 {
		return order
	}
	if order := strings.Compare(a.Ref, b.Ref); order != 0 {
		return order
	}
	return strings.Compare(a.ErrorType, b.ErrorType)
}

// ToJSON serialises the manifest to a compact, single-line JSON string suitable
// for embedding in a YAML comment header.
func (m *Manifest) ToJSON() (string, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("gh-aw-manifest could not be serialized to JSON, expected fields that marshal cleanly: %w", err)
	}
	return string(data), nil
}

// Extract parses the gh-aw-manifest from a lock file's
// comment header. Returns nil (with no error) when no manifest line is present,
// which is the normal state for lock files generated before this feature was
// introduced.
func Extract(content string) (*Manifest, error) {
	match := ghawManifestPattern.FindString(content)
	if _, payload, found := strings.Cut(match, ":"); found {
		var m Manifest
		decoder := json.NewDecoder(strings.NewReader(payload))
		decoder.UseNumber()
		if err := decoder.Decode(&m); err != nil {
			return nil, fmt.Errorf("gh-aw-manifest JSON is not recognized, expected the JSON emitted by ToJSON in the lock file header: %w", err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			if err == nil {
				return nil, errors.New("gh-aw-manifest JSON is not recognized, expected the JSON emitted by ToJSON in the lock file header: unexpected trailing JSON value")
			}
			return nil, fmt.Errorf("gh-aw-manifest JSON is not recognized, expected the JSON emitted by ToJSON in the lock file header: %w", err)
		}
		safeUpdateManifestLog.Printf("Extracted gh-aw-manifest: version=%d secrets=%d actions=%d",
			m.Version, len(m.Secrets), len(m.Actions))
		return &m, nil
	}
	return nil, nil
}
