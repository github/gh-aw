package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/semverutil"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	yamlparser "github.com/goccy/go-yaml/parser"
)

var actionAdvisoryLog = logger.New("workflow:action_advisories")

var actionAdvisoryCommitPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// GitHubComTokenEnvVar names an optional github.com token used by gh-aw for
// requests that must reach public GitHub, such as action pin resolution and
// advisory lookups, when GH_TOKEN belongs to a GHE.com or GHES deployment.
const GitHubComTokenEnvVar = "GH_AW_GITHUB_COM_TOKEN"

// ActionAdvisoryUnavailableHint explains how to enable advisory lookups, which
// always query the github.com Advisory Database.
const ActionAdvisoryUnavailableHint = "Advisory lookups query github.com: run 'gh auth login --hostname github.com' or set " +
	GitHubComTokenEnvVar + " to a github.com token (needed on GHE.com and GHES, where GH_TOKEN and GITHUB_TOKEN are not sent to github.com), " +
	"and allow network access to api.github.com to enable known-vulnerable-actions"

// ActionAdvisoryFetcher returns the GitHub Security Advisories for the actions
// ecosystem that affect the given owner/repo.
type ActionAdvisoryFetcher func(ctx context.Context, repo string) ([]GitHubActionAdvisory, error)

// GitHubActionAdvisory is the subset of the GitHub global advisory API response
// used to match action versions.
type GitHubActionAdvisory struct {
	GHSAID          string                              `json:"ghsa_id"`
	Severity        string                              `json:"severity"`
	HTMLURL         string                              `json:"html_url"`
	WithdrawnAt     *string                             `json:"withdrawn_at"`
	Vulnerabilities []GitHubActionAdvisoryVulnerability `json:"vulnerabilities"`
}

// GitHubActionAdvisoryVulnerability describes one affected package range.
type GitHubActionAdvisoryVulnerability struct {
	Package struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
	} `json:"package"`
	VulnerableVersionRange string `json:"vulnerable_version_range"`
	FirstPatchedVersion    string `json:"first_patched_version"`
}

// ActionAdvisoryChecker resolves action references to GitHub Security
// Advisories. Results are cached per repository or package for the life of
// the checker so batch compilation queries each at most once. The first lookup
// failure (offline, air-gapped GHES, missing github.com auth, rate limit)
// disables further lookups so it is reported once and never retried per repo.
type ActionAdvisoryChecker struct {
	fetch ActionAdvisoryFetcher
	// Serialize cold requests across both APIs, but never wait for fetchGate
	// while holding mu: cached lookups must not wait for network I/O.
	fetchGate chan struct{}
	mu        sync.Mutex
	// batch, when set, prefetches many packages in one GraphQL request. GraphQL
	// requires authentication, so after its first failure it is disabled and
	// lookups fall back to fetch, whose REST endpoint also works anonymously.
	batch       ActionAdvisoryBatchFetcher
	results     map[string][]GitHubActionAdvisory
	packages    map[string][]GitHubActionAdvisory
	unavailable error
	// reported records whether unavailable has been returned to a caller, so
	// a connectivity failure found during prefetch is still warned about once.
	reported bool
}

// NewActionAdvisoryChecker creates a checker. A nil fetch uses the GitHub
// advisory APIs through the gh CLI and its authentication: batched GraphQL
// queries first, then per-repository REST calls if GraphQL fails.
func NewActionAdvisoryChecker(fetch ActionAdvisoryFetcher) *ActionAdvisoryChecker {
	var batch ActionAdvisoryBatchFetcher
	if fetch == nil {
		fetch = fetchGitHubActionAdvisories
		batch = fetchGitHubActionAdvisoriesBatch
	}
	return &ActionAdvisoryChecker{
		fetch:     fetch,
		fetchGate: make(chan struct{}, 1),
		batch:     batch,
		results:   make(map[string][]GitHubActionAdvisory),
		packages:  make(map[string][]GitHubActionAdvisory),
	}
}

// Prefetch batches advisory queries for every action pinned to a SHA or a
// precise version in contents, so later Index calls over the same workflows
// are served from memory. Failures are logged and left to Index, which falls
// back to per-repository lookups and reports them.
func (c *ActionAdvisoryChecker) Prefetch(ctx context.Context, contents ...string) {
	if c == nil {
		return
	}
	var actions []string
	for _, reference := range collectAdvisoryActionReferences(contents) {
		if actionAdvisoryCommitPattern.MatchString(reference.ref) || isPreciseAdvisoryVersion(reference.ref) {
			actions = append(actions, reference.action)
		}
	}
	c.prefetch(ctx, actions)
}

// prefetch fetches the base repository and full action path of each action
// that is not cached yet. Subpath actions need their own package query because
// GraphQL matches package names exactly, unlike REST affects=owner/repo.
func (c *ActionAdvisoryChecker) prefetch(ctx context.Context, actions []string) {
	if _, pending := c.pendingPackages(actions); len(pending) == 0 {
		return
	}
	c.fetchGate <- struct{}{}
	defer func() { <-c.fetchGate }()

	// Another workflow may have fetched part of this batch or disabled GraphQL.
	batch, pending := c.pendingPackages(actions)
	if len(pending) == 0 {
		return
	}
	start := time.Now()
	fetched, err := batch(ctx, pending)

	c.mu.Lock()
	defer c.mu.Unlock()
	maps.Copy(c.packages, fetched)
	actionAdvisoryLog.Printf("Batch-fetched advisories for %d/%d packages via GraphQL in %s", len(fetched), len(pending), time.Since(start))
	if err != nil {
		c.batch = nil
		if isActionAdvisoryConnectivityError(err) {
			// REST would hit the same network with a fresh timeout; stop here.
			actionAdvisoryLog.Printf("Disabling advisory lookups after batched GraphQL connectivity failure: %v", err)
			c.unavailable = err
			return
		}
		actionAdvisoryLog.Printf("Disabling batched advisory lookups and falling back to per-repository REST: %v", err)
	}
}

func (c *ActionAdvisoryChecker) pendingPackages(actions []string) (ActionAdvisoryBatchFetcher, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.batch == nil || c.unavailable != nil {
		return nil, nil
	}
	var pending []string
	queued := make(map[string]bool)
	for _, action := range actions {
		base := gitutil.ExtractBaseRepo(action)
		baseKey := strings.ToLower(base)
		if _, cached := c.results[baseKey]; cached {
			continue
		}
		for _, pkg := range []string{base, action} {
			key := strings.ToLower(pkg)
			if _, cached := c.packages[key]; cached || queued[key] {
				continue
			}
			queued[key] = true
			pending = append(pending, pkg)
		}
	}
	return c.batch, pending
}

// actionAdvisoryConnectivityMarkers identify gh failures that mean
// api.github.com is unreachable, as opposed to authentication or GraphQL
// errors that the anonymous REST endpoint may still serve.
var actionAdvisoryConnectivityMarkers = []string{
	"deadline exceeded", "i/o timeout", "timed out", "tls handshake timeout",
	"error connecting to", "could not resolve host", "no such host",
	"connection refused", "connection reset", "network is unreachable", "no route to host",
}

func isActionAdvisoryConnectivityError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	message := strings.ToLower(err.Error())
	return slices.ContainsFunc(actionAdvisoryConnectivityMarkers, func(marker string) bool {
		return strings.Contains(message, marker)
	})
}

// Index scans workflow content (compiled lock YAML or authored Markdown) and
// returns the advisories affecting each exact uses reference. SHA pins are
// mapped to versions through their version comment or the action cache;
// references without a precise semantic version are skipped. The returned
// error reports the first lookup failure of the checker's lifetime; later
// references are skipped and the index contains every successful lookup.
func (c *ActionAdvisoryChecker) Index(ctx context.Context, cache *ActionCache, contents ...string) (map[string][]workflowlint.ActionAdvisory, error) {
	index, err := c.index(ctx, cache, contents...)
	return index, c.reportOnce(err)
}

// A speculative lookup can stop further network requests, but only an
// accepted result or a direct caller may consume the warning.
func (c *ActionAdvisoryChecker) reportOnce(err error) error {
	if err == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reported {
		return nil
	}
	c.reported = true
	return err
}

func (c *ActionAdvisoryChecker) index(ctx context.Context, cache *ActionCache, contents ...string) (map[string][]workflowlint.ActionAdvisory, error) {
	if c == nil {
		return nil, nil
	}
	start := time.Now()
	references := collectAdvisoryActionReferences(contents)
	index := make(map[string][]workflowlint.ActionAdvisory)
	var firstFailure error
	skipped := 0
	versions := make([]string, len(references))
	var actions []string
	for i, reference := range references {
		uses := reference.action + "@" + reference.ref
		version, source := resolveAdvisoryActionVersion(reference.action, reference.ref, reference.comment, cache)
		if version == "" {
			skipped++
			actionAdvisoryLog.Printf("Skipping %s: no precise version available (%s)", uses, source)
			continue
		}
		actionAdvisoryLog.Printf("Resolved %s to %s from %s", uses, version, source)
		versions[i] = version
		actions = append(actions, reference.action)
	}
	c.prefetch(ctx, actions)
	for i, reference := range references {
		version := versions[i]
		if version == "" {
			continue
		}
		uses := reference.action + "@" + reference.ref
		advisories, err := c.lookup(ctx, reference.action)
		if err != nil {
			if firstFailure == nil {
				firstFailure = err
			}
			continue
		}
		if matched := matchActionAdvisories(reference.action, version, advisories); len(matched) > 0 {
			index[uses] = matched
		}
	}
	actionAdvisoryLog.Printf("Indexed %d action references in %s: %d skipped, %d vulnerable, lookup failure: %v",
		len(references), time.Since(start), skipped, len(index), firstFailure)
	return index, firstFailure
}

type advisoryActionReference struct {
	action, ref, comment string
}

var actionAdvisoryReferencePattern = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*)@([A-Za-z0-9_.+/-]+)$`)

// collectAdvisoryActionReferences reads only action references in execution
// nodes. A precise version comment on any occurrence applies to every
// occurrence of the same pin.
func collectAdvisoryActionReferences(contents []string) []advisoryActionReference {
	var references []advisoryActionReference
	positions := make(map[string]int)
	for _, content := range contents {
		for _, reference := range collectAdvisoryActionReferencesFromYAML(content) {
			uses := reference.action + "@" + reference.ref
			position, seen := positions[uses]
			if !seen {
				positions[uses] = len(references)
				references = append(references, reference)
				continue
			}
			if !isPreciseAdvisoryVersion(references[position].comment) && isPreciseAdvisoryVersion(reference.comment) {
				references[position].comment = reference.comment
			}
		}
	}
	return references
}

func collectAdvisoryActionReferencesFromYAML(content string) []advisoryActionReference {
	yamlContent := content
	isAW := false
	frontmatter, err := parser.ExtractFrontmatterFromContent(content)
	if err != nil {
		return nil
	}
	if frontmatter.FrontmatterStart > 0 {
		yamlContent = strings.Join(frontmatter.FrontmatterLines, "\n")
		isAW = true
	}
	file, err := yamlparser.ParseBytes([]byte(yamlContent), yamlparser.ParseComments)
	if err != nil {
		return nil
	}
	var root *ast.MappingNode
	for _, document := range file.Docs {
		if mapping, ok := document.Body.(*ast.MappingNode); ok {
			root = mapping
			break
		}
	}
	if root == nil {
		return nil
	}
	var references []advisoryActionReference
	if isAW || advisoryYAMLField(root, "jobs") == nil {
		collectAdvisoryAWReferences(root, &references)
	} else {
		collectAdvisoryActionsReferences(root, &references)
	}
	return references
}

func collectAdvisoryActionsReferences(root *ast.MappingNode, references *[]advisoryActionReference) {
	jobs := advisoryYAMLMappingValue(advisoryYAMLField(root, "jobs"))
	if jobs == nil {
		return
	}
	for _, entry := range jobs.Values {
		job := advisoryYAMLMappingValue(entry)
		if job == nil {
			continue
		}
		appendAdvisoryUse(advisoryYAMLField(job, "uses"), references)
		collectAdvisoryYAMLStepUses(advisoryYAMLField(job, "steps"), references)
	}
}

func collectAdvisoryAWReferences(root *ast.MappingNode, references *[]advisoryActionReference) {
	for _, section := range []string{"pre-steps", "steps", "pre-agent-steps", "post-steps"} {
		collectAdvisoryYAMLStepUses(advisoryYAMLField(root, section), references)
	}
	for _, section := range []string{"jobs", "safe-jobs"} {
		collectAdvisoryAWJobReferences(advisoryYAMLField(root, section), references, false)
	}
	safeOutputs := advisoryYAMLMappingValue(advisoryYAMLField(root, "safe-outputs"))
	if safeOutputs != nil {
		for _, section := range []string{"steps", "post-steps"} {
			collectAdvisoryYAMLStepUses(advisoryYAMLField(safeOutputs, section), references)
		}
		collectAdvisoryAWJobReferences(advisoryYAMLField(safeOutputs, "jobs"), references, true)
		if detection := advisoryYAMLMappingValue(advisoryYAMLField(safeOutputs, "threat-detection")); detection != nil {
			for _, section := range []string{"steps", "post-steps"} {
				collectAdvisoryYAMLStepUses(advisoryYAMLField(detection, section), references)
			}
		}
		if wrappers := advisoryYAMLMappingValue(advisoryYAMLField(safeOutputs, "actions")); wrappers != nil {
			for _, entry := range wrappers.Values {
				appendAdvisoryUse(advisoryYAMLField(advisoryYAMLMappingValue(entry), "uses"), references)
			}
		}
	}
	collectAdvisoryYAMLStepUses(advisoryYAMLField(advisoryYAMLMappingValue(advisoryYAMLField(root, "on")), "steps"), references)
	collectAdvisoryYAMLStepUses(advisoryYAMLField(advisoryYAMLMappingValue(advisoryYAMLField(root, "secret-masking")), "steps"), references)
}

func collectAdvisoryAWJobReferences(field *ast.MappingValueNode, references *[]advisoryActionReference, safe bool) {
	jobs := advisoryYAMLMappingValue(field)
	if jobs == nil {
		return
	}
	sections := []string{"setup-steps", "pre-steps", "steps", "post-steps"}
	if safe {
		sections = []string{"steps", "post-steps"}
	}
	for _, entry := range jobs.Values {
		job := advisoryYAMLMappingValue(entry)
		if job == nil {
			continue
		}
		appendAdvisoryUse(advisoryYAMLField(job, "uses"), references)
		for _, section := range sections {
			collectAdvisoryYAMLStepUses(advisoryYAMLField(job, section), references)
		}
	}
}

func collectAdvisoryYAMLStepUses(field *ast.MappingValueNode, references *[]advisoryActionReference) {
	if field == nil {
		return
	}
	sequence, ok := field.Value.(*ast.SequenceNode)
	if !ok {
		return
	}
	for _, rawStep := range sequence.Values {
		step, ok := rawStep.(*ast.MappingNode)
		if !ok {
			continue
		}
		appendAdvisoryUse(advisoryYAMLField(step, "uses"), references)
	}
}

func appendAdvisoryUse(field *ast.MappingValueNode, references *[]advisoryActionReference) {
	if field == nil {
		return
	}
	var uses string
	if err := yaml.NodeToValue(field.Value, &uses); err != nil {
		return
	}
	match := actionAdvisoryReferencePattern.FindStringSubmatch(strings.TrimSpace(uses))
	if match == nil {
		return
	}
	comment := ""
	if commentNode := field.GetComment(); commentNode != nil {
		comment = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(commentNode.String()), "#"))
	} else if commentNode := field.Value.GetComment(); commentNode != nil {
		comment = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(commentNode.String()), "#"))
	}
	if comment != "" {
		if fields := strings.Fields(comment); len(fields) > 0 {
			comment = fields[0]
		}
	}
	*references = append(*references, advisoryActionReference{action: match[1], ref: match[2], comment: comment})
}

func advisoryYAMLField(mapping *ast.MappingNode, name string) *ast.MappingValueNode {
	if mapping == nil {
		return nil
	}
	for _, field := range mapping.Values {
		var key string
		if err := yaml.NodeToValue(field.Key, &key); err == nil && key == name {
			return field
		}
	}
	return nil
}

func advisoryYAMLMappingValue(field *ast.MappingValueNode) *ast.MappingNode {
	if field == nil {
		return nil
	}
	mapping, _ := field.Value.(*ast.MappingNode)
	return mapping
}

// lookup returns the advisories for action, preferring batched package
// results and falling back to a per-repository fetch of its base repository.
func (c *ActionAdvisoryChecker) lookup(ctx context.Context, action string) ([]GitHubActionAdvisory, error) {
	repo := gitutil.ExtractBaseRepo(action)
	if advisories, done, err := c.cachedLookup(repo, action); done {
		return advisories, err
	}
	c.fetchGate <- struct{}{}
	defer func() { <-c.fetchGate }()
	if advisories, done, err := c.cachedLookup(repo, action); done {
		return advisories, err
	}
	start := time.Now()
	advisories, err := c.fetch(ctx, repo)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		actionAdvisoryLog.Printf("Advisory lookup failed for %s after %s: %v", repo, time.Since(start), err)
		c.unavailable = err
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	actionAdvisoryLog.Printf("Fetched %d advisories for %s in %s", len(advisories), repo, time.Since(start))
	c.results[strings.ToLower(repo)] = advisories
	return advisories, nil
}

// cachedLookup reports done for both cache hits and a tripped circuit breaker.
func (c *ActionAdvisoryChecker) cachedLookup(repo, action string) ([]GitHubActionAdvisory, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if advisories, cached := c.results[strings.ToLower(repo)]; cached {
		actionAdvisoryLog.Printf("Advisory cache hit for %s (%d advisories)", repo, len(advisories))
		return advisories, true, nil
	}
	if advisories, cached := c.batchedAdvisories(repo, action); cached {
		actionAdvisoryLog.Printf("Batched advisory cache hit for %s (%d advisories)", action, len(advisories))
		return advisories, true, nil
	}
	if c.unavailable != nil {
		actionAdvisoryLog.Printf("Skipping advisory lookup for %s: advisory API unavailable in this run", repo)
		if c.reported {
			// Avoid repeated network timeouts and warnings.
			return nil, true, nil
		}
		return nil, true, fmt.Errorf("%s: %w", repo, c.unavailable)
	}
	return nil, false, nil
}

// batchedAdvisories merges the batched results for the base repository and,
// for subpath actions, the full action path. It reports false unless every
// package was fetched. Callers must hold c.mu.
func (c *ActionAdvisoryChecker) batchedAdvisories(repo, action string) ([]GitHubActionAdvisory, bool) {
	advisories, cached := c.packages[strings.ToLower(repo)]
	if !cached {
		return nil, false
	}
	if strings.EqualFold(repo, action) {
		return advisories, true
	}
	subpath, cached := c.packages[strings.ToLower(action)]
	if !cached {
		return nil, false
	}
	merged := slices.Clone(advisories)
	positions := make(map[string]int, len(merged))
	for i, advisory := range merged {
		positions[advisory.GHSAID] = i
	}
	for _, advisory := range subpath {
		if position, seen := positions[advisory.GHSAID]; seen {
			merged[position].Vulnerabilities = append(slices.Clone(merged[position].Vulnerabilities), advisory.Vulnerabilities...)
			continue
		}
		positions[advisory.GHSAID] = len(merged)
		merged = append(merged, advisory)
	}
	return merged, true
}

// resolveAdvisoryActionVersion maps a uses ref to a precise version and
// reports where the version came from, or why none was found, for logging.
func resolveAdvisoryActionVersion(action, ref, comment string, cache *ActionCache) (version, source string) {
	if !actionAdvisoryCommitPattern.MatchString(ref) {
		if isPreciseAdvisoryVersion(ref) {
			return ref, "ref"
		}
		return "", "floating ref"
	}
	if cache == nil {
		if isPreciseAdvisoryVersion(comment) {
			return comment, "version comment"
		}
		return "", "imprecise version comment and no " + CacheFileName
	}
	entries := cache.findEntriesBySHA(action, ref)
	baseRepo := gitutil.ExtractBaseRepo(action)
	if !strings.EqualFold(action, baseRepo) {
		entries = append(entries, cache.findEntriesBySHA(baseRepo, ref)...)
	}
	var precise []ActionCacheEntry
	for _, entry := range entries {
		if isPreciseAdvisoryVersion(entry.Version) {
			precise = append(precise, entry)
		} else if strings.EqualFold(entry.Version, ref) {
			// GHES metadata is keyed by commit; the built-in pin verifies its version.
			if pin, ok := actionpins.ResolveGHESActionPin(strings.ToLower(baseRepo)); ok && strings.EqualFold(extractSHAFromPinnedRef(pin), ref) {
				_, entry.Version, _ = strings.Cut(pin, " # ")
				precise = append(precise, entry)
			}
		}
	}
	if isPreciseAdvisoryVersion(comment) {
		for _, entry := range precise {
			if strings.EqualFold(comment, entry.Version) {
				return comment, "verified version comment"
			}
		}
		if len(precise) > 0 {
			return precise[0].Version, CacheFileName + " entry for " + precise[0].Repo + " (conflicting version comment ignored)"
		}
		if len(entries) > 0 {
			return "", "version comment conflicts with imprecise " + CacheFileName + " entry"
		}
		return comment, "version comment"
	}
	if len(precise) > 0 {
		return precise[0].Version, CacheFileName + " entry for " + precise[0].Repo
	}
	if len(entries) > 0 {
		return "", "imprecise " + CacheFileName + " entries do not verify a version comment"
	}
	return "", "imprecise version comment and no precise " + CacheFileName + " entry"
}

// extractSHAFromPinnedRef parses the SHA from a pinned action reference string.
// The format produced by formatActionReference is "repo@sha # version".
// Returns the SHA string, or empty string if it cannot be parsed.
func extractSHAFromPinnedRef(pinned string) string {
	// Find the @ separator between repo and sha
	_, afterAt, found := strings.Cut(pinned, "@")
	if !found {
		return ""
	}
	// Strip the "# version" comment
	if commentIdx := strings.Index(afterAt, " #"); commentIdx >= 0 {
		afterAt = strings.TrimSpace(afterAt[:commentIdx])
	}
	// Validate it looks like a full SHA (40 hex chars)
	if gitutil.IsValidFullSHA(afterAt) {
		return afterAt
	}
	return ""
}

func isPreciseAdvisoryVersion(version string) bool {
	if version == "" {
		return false
	}
	parsed := semverutil.ParseVersion(version)
	return parsed != nil && parsed.IsPreciseVersion()
}

func matchActionAdvisories(action, version string, advisories []GitHubActionAdvisory) []workflowlint.ActionAdvisory {
	baseRepo := gitutil.ExtractBaseRepo(action)
	var matched []workflowlint.ActionAdvisory
	for _, advisory := range advisories {
		if advisory.WithdrawnAt != nil && *advisory.WithdrawnAt != "" {
			continue
		}
		for _, vulnerability := range advisory.Vulnerabilities {
			name := vulnerability.Package.Name
			if !strings.EqualFold(vulnerability.Package.Ecosystem, "actions") ||
				(!strings.EqualFold(name, action) && !strings.EqualFold(name, baseRepo)) {
				continue
			}
			affected, supported := advisoryRangeContainsDetailed(vulnerability.VulnerableVersionRange, version)
			if !supported {
				matched = append(matched, workflowlint.ActionAdvisory{
					ID: advisory.GHSAID, Severity: advisory.Severity, Package: name, Version: version,
					VulnerableRange: vulnerability.VulnerableVersionRange, URL: advisory.HTMLURL, RangeUnsupported: true,
				})
				break
			}
			if !affected {
				continue
			}
			matched = append(matched, workflowlint.ActionAdvisory{
				ID:              advisory.GHSAID,
				Severity:        advisory.Severity,
				Package:         name,
				Version:         version,
				VulnerableRange: vulnerability.VulnerableVersionRange,
				FixedVersion:    vulnerability.FirstPatchedVersion,
				URL:             advisory.HTMLURL,
			})
			break
		}
	}
	if len(matched) > 0 {
		recommended := safeActionAdvisoryVersion(action, version, advisories)
		for i := range matched {
			matched[i].RecommendedVersion = recommended
			matched[i].NoSafeVersion = recommended == ""
		}
	}
	return matched
}

// safeActionAdvisoryVersion returns the lowest first patched version above
// version that no active advisory range for action contains, so a
// recommendation never points at a release affected by another advisory.
// Unsupported ranges cannot be evaluated and do not disqualify a candidate.
func safeActionAdvisoryVersion(action, version string, advisories []GitHubActionAdvisory) string {
	baseRepo := gitutil.ExtractBaseRepo(action)
	var ranges, candidates []string
	for _, advisory := range advisories {
		if advisory.WithdrawnAt != nil && *advisory.WithdrawnAt != "" {
			continue
		}
		for _, vulnerability := range advisory.Vulnerabilities {
			name := vulnerability.Package.Name
			if !strings.EqualFold(vulnerability.Package.Ecosystem, "actions") ||
				(!strings.EqualFold(name, action) && !strings.EqualFold(name, baseRepo)) {
				continue
			}
			ranges = append(ranges, vulnerability.VulnerableVersionRange)
			if patched := vulnerability.FirstPatchedVersion; semverutil.IsValid(patched) && semverutil.Compare(patched, version) > 0 {
				candidates = append(candidates, patched)
			}
		}
	}
	slices.SortFunc(candidates, semverutil.Compare)
	for _, candidate := range candidates {
		if !slices.ContainsFunc(ranges, func(versionRange string) bool { return advisoryRangeContains(versionRange, candidate) }) {
			return candidate
		}
	}
	return ""
}

// advisoryRangeContains reports whether version satisfies every comma-separated
// GHSA constraint (">= 1.0.0, < 1.2.3"). Unparseable ranges never match.
func advisoryRangeContains(versionRange, version string) bool {
	matched, _ := advisoryRangeContainsDetailed(versionRange, version)
	return matched
}

func advisoryRangeContainsDetailed(versionRange, version string) (matched, supported bool) {
	if strings.TrimSpace(versionRange) == "" || !semverutil.IsValid(version) {
		return false, false
	}
	for constraint := range strings.SplitSeq(versionRange, ",") {
		constraint = strings.TrimSpace(constraint)
		operator := ""
		for _, candidate := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(constraint, candidate) {
				operator = candidate
				break
			}
		}
		if operator == "" {
			actionAdvisoryLog.Printf("Unsupported advisory range constraint %q", constraint)
			return false, false
		}
		bound := strings.TrimSpace(strings.TrimPrefix(constraint, operator))
		if !semverutil.IsValid(bound) {
			actionAdvisoryLog.Printf("Unparseable advisory range bound %q", bound)
			return false, false
		}
		if operator == "=" && !isPreciseAdvisoryVersion(bound) {
			actionAdvisoryLog.Printf("Imprecise equality advisory range bound %q", bound)
			return false, false
		}
		if !matchesVersionComparison(version, operator, bound) {
			return false, true
		}
	}
	return true, true
}

func matchesVersionComparison(version, operator, bound string) bool {
	comparison := semverutil.Compare(version, bound)
	switch operator {
	case ">=":
		return comparison >= 0
	case "<=":
		return comparison <= 0
	case ">":
		return comparison > 0
	case "<":
		return comparison < 0
	case "=", "":
		return comparison == 0
	}
	return false
}

func fetchGitHubActionAdvisories(ctx context.Context, repo string) ([]GitHubActionAdvisory, error) {
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := ExecGHContext(callCtx, "api", "--paginate", "--slurp", "-X", "GET", "/advisories",
		"-f", "ecosystem=actions", "-f", "affects="+repo, "-f", "per_page=100")
	forceGitHubComGHEnv(callCtx, cmd)
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if stderr := bytes.TrimSpace(exitErr.Stderr); len(stderr) > 0 {
				return nil, fmt.Errorf("query GitHub Security Advisories: %w: %s", err, stderr)
			}
		}
		return nil, fmt.Errorf("query GitHub Security Advisories: %w", err)
	}
	var pages [][]GitHubActionAdvisory
	if err := json.Unmarshal(output, &pages); err != nil {
		return nil, fmt.Errorf("parse advisory API response: %w", err)
	}
	var advisories []GitHubActionAdvisory
	for _, page := range pages {
		advisories = append(advisories, page...)
	}
	return advisories, nil
}
