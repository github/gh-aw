// Package plugins owns decoding, validation, import ordering, credential and
// version merging, and engine-support checks for the experimental top-level
// plugins workflow setting.
package plugins

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

var log = logger.New("workflow:plugins")

// FieldName is the top-level frontmatter key for Agent Plugins.
const FieldName = "plugins"

var (
	repoPathRegexp = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*$`)
	refCharsRegexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./-]*$`)
)

// GitHubTokenExpressionPattern matches the GitHub Actions expressions permitted
// in plugins[].github-token: secrets (including || fallbacks), env, needs.*.outputs.*,
// and steps.*.outputs.*.
var GitHubTokenExpressionPattern = actionslanguageservice.CredentialExpressionPattern(true, true, true)

// Reference describes a single plugins[] entry in workflow frontmatter.
// It supports both string-only entries and object entries with per-plugin auth.
type Reference struct {
	Plugin      string            `json:"plugin,omitempty"`
	GitHubToken string            `json:"github-token,omitempty"`
	GitHubApp   *githubapp.Config `json:"github-app,omitempty"`
}

// HasAuth reports whether r declares a per-plugin github-token or github-app credential.
func (r Reference) HasAuth() bool {
	return r.GitHubToken != "" || r.GitHubApp != nil
}

// Clone returns a deep copy of r so callers cannot mutate shared GitHubApp configs.
func (r Reference) Clone() Reference {
	r.GitHubApp = r.GitHubApp.Clone()
	return r
}

// Config holds decoded or resolved plugin entries for a workflow.
// Its zero value means no plugins are configured.
type Config struct {
	References []Reference

	// isObject mirrors References when populated by Decode so Resolve preserves
	// the legacy three-group ordering across imports (main workflow entries,
	// then all imported string entries, then all imported object entries).
	isObject []bool
}

// Enabled reports whether at least one plugin is configured.
func (c Config) Enabled() bool {
	return len(c.References) > 0
}

// CloneReferences returns a deep copy of c.References.
func (c Config) CloneReferences() []Reference {
	if len(c.References) == 0 {
		return nil
	}
	cloned := make([]Reference, len(c.References))
	for i, ref := range c.References {
		cloned[i] = ref.Clone()
	}
	return cloned
}

// Strings returns the plain plugin spec strings from c.References in order.
func (c Config) Strings() []string {
	if len(c.References) == 0 {
		return nil
	}
	specs := make([]string, len(c.References))
	for i, ref := range c.References {
		specs[i] = ref.Plugin
	}
	return specs
}

func (c Config) entryIsObject(index int) bool {
	if index < len(c.isObject) {
		return c.isObject[index]
	}
	return c.References[index].HasAuth()
}

// Options supplies compiler-owned external facts needed to resolve plugins.
type Options struct {
	EngineID       string
	EngineSupports bool
}

// ParsedRef holds the parsed components of a remote plugin reference
// (owner/repository[/path]@ref).
type ParsedRef struct {
	Trimmed   string
	RepoPath  string
	Ref       string
	IsRemote  bool
	IsFullSHA bool
}

// ParseRef classifies a plugin spec into its repository path and ref.
func ParseRef(spec string) ParsedRef {
	parsed := ParsedRef{Trimmed: strings.TrimSpace(spec)}
	if parsed.Trimmed == "" || strings.Contains(parsed.Trimmed, "${{") || !strings.Contains(parsed.Trimmed, "@") {
		return parsed
	}
	repoPath, ref, hasAt := strings.Cut(parsed.Trimmed, "@")
	if hasAt && repoPathRegexp.MatchString(repoPath) {
		parsed.RepoPath = repoPath
		parsed.Ref = ref
		parsed.IsRemote = true
		parsed.IsFullSHA = gitutil.IsValidFullSHA(ref)
	}
	return parsed
}

// DecodeImport reads one import before any cross-workflow merging or resolution.
func DecodeImport(frontmatter map[string]any, relaxed bool) (Config, error) {
	if relaxed {
		return DecodeRelaxed(frontmatter[FieldName])
	}
	return Decode(frontmatter[FieldName])
}

// Decode decodes and validates a single workflow's plugins frontmatter section.
// Absent, nil, or empty sections return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	rawPlugins, ok := section.([]any)
	if !ok {
		return Config{}, errors.New("plugins must be an array of plugin references. Example: plugins: [\"owner/repo@sha\"]")
	}
	if len(rawPlugins) == 0 {
		return Config{}, nil
	}

	log.Printf("Decode: decoding %d plugin entr(ies)", len(rawPlugins))
	refs := make([]Reference, 0, len(rawPlugins))
	isObject := make([]bool, 0, len(rawPlugins))

	for i, rawPlugin := range rawPlugins {
		switch typed := rawPlugin.(type) {
		case string:
			pluginSpec := strings.TrimSpace(typed)
			if err := validatePluginSpec(i, pluginSpec); err != nil {
				return Config{}, err
			}
			refs = append(refs, Reference{Plugin: pluginSpec})
			isObject = append(isObject, false)
		case map[string]any:
			ref, err := decodePluginObject(i, typed)
			if err != nil {
				return Config{}, err
			}
			refs = append(refs, ref)
			isObject = append(isObject, true)
		default:
			return Config{}, fmt.Errorf("plugins[%d] must be a string or object. Example: plugins[%d]: \"owner/repo@sha\" or {plugin: \"owner/repo@sha\"}", i, i)
		}
	}

	return Config{References: refs, isObject: isObject}, nil
}

// DecodeRelaxed decodes plugins from a non-workflow Markdown import whose
// frontmatter uses relaxed validation. Unrelated metadata is ignored while
// entries declaring a plugin reference are validated strictly.
func DecodeRelaxed(section any) (Config, error) {
	rawPlugins, ok := section.([]any)
	if !ok || len(rawPlugins) == 0 {
		return Config{}, nil
	}

	refs := make([]Reference, 0, len(rawPlugins))
	isObject := make([]bool, 0, len(rawPlugins))
	for i, rawPlugin := range rawPlugins {
		switch typed := rawPlugin.(type) {
		case string:
			if typed == "" {
				continue
			}
			pluginSpec := strings.TrimSpace(typed)
			if err := validatePluginSpec(i, pluginSpec); err != nil {
				return Config{}, err
			}
			refs = append(refs, Reference{Plugin: pluginSpec})
			isObject = append(isObject, false)
		case map[string]any:
			plugin, ok := typed["plugin"].(string)
			if !ok || strings.TrimSpace(plugin) == "" {
				continue
			}
			ref, err := decodePluginObject(i, typed)
			if err != nil {
				return Config{}, err
			}
			refs = append(refs, ref)
			isObject = append(isObject, true)
		}
	}
	if len(refs) == 0 {
		return Config{}, nil
	}
	return Config{References: refs, isObject: isObject}, nil
}

func decodePluginObject(i int, typed map[string]any) (Reference, error) {
	if len(typed) == 0 {
		return Reference{}, fmt.Errorf("plugins[%d] must include a non-empty plugin field. Example: plugins[%d]: {plugin: \"owner/repo@sha\"}", i, i)
	}
	pluginValue, hasPlugin := typed["plugin"]
	if !hasPlugin {
		return Reference{}, fmt.Errorf("plugins[%d].plugin is required. Example: plugins[%d].plugin: \"owner/repo@sha\"", i, i)
	}
	pluginSpec, ok := pluginValue.(string)
	if !ok {
		return Reference{}, fmt.Errorf("plugins[%d].plugin must be a string. Example: plugins[%d].plugin: \"owner/repo@sha\"", i, i)
	}
	pluginSpec = strings.TrimSpace(pluginSpec)
	if pluginSpec == "" {
		return Reference{}, fmt.Errorf("plugins[%d].plugin must be a non-empty string. Example: plugins[%d].plugin: \"owner/repo@sha\"", i, i)
	}
	for _, key := range slices.Sorted(maps.Keys(typed)) {
		switch key {
		case "plugin", "github-token", "github-app":
			// allowed
		default:
			return Reference{}, fmt.Errorf("plugins[%d].%s is not supported; allowed fields are plugin, github-token, github-app", i, key)
		}
	}
	_, hasToken := typed["github-token"]
	_, hasApp := typed["github-app"]
	if hasToken && hasApp {
		return Reference{}, fmt.Errorf("plugins[%d]: github-token and github-app are mutually exclusive; use one or the other", i)
	}

	ref := Reference{Plugin: pluginSpec}
	if tokenValue, exists := typed["github-token"]; exists {
		token, ok := tokenValue.(string)
		if !ok {
			return Reference{}, fmt.Errorf("plugins[%d].github-token must be a string. Example: plugins[%d].github-token: \"${{ secrets.MY_TOKEN }}\"", i, i)
		}
		if !GitHubTokenExpressionPattern.MatchString(token) {
			return Reference{}, fmt.Errorf(
				"plugins[%d].github-token must be a valid GitHub token expression. Example: plugins[%d].github-token: \"${{ secrets.NAME }}\", \"${{ needs.auth.outputs.token }}\", \"${{ steps.auth.outputs.token }}\", or \"${{ env.GH_TOKEN }}\"",
				i,
				i,
			)
		}
		ref.GitHubToken = token
	}
	if appValue, exists := typed["github-app"]; exists {
		appMap, ok := appValue.(map[string]any)
		if !ok {
			return Reference{}, fmt.Errorf("plugins[%d].github-app must be an object. Example: plugins[%d].github-app: {client-id: \"Iv1.abc\", private-key: \"...\"}", i, i)
		}
		parsed := githubapp.Parse(appMap)
		if !parsed.HasRequiredCredentials() {
			return Reference{}, fmt.Errorf("plugins[%d].github-app must include non-empty client-id/app-id and private-key. Example: plugins[%d].github-app: {client-id: \"Iv1.abc\", private-key: \"...\"}", i, i)
		}
		ref.GitHubApp = parsed
	}
	if err := validatePluginSpec(i, pluginSpec); err != nil {
		return Reference{}, err
	}
	return ref, nil
}

// Resolve merges main and ordered imported plugin configurations, deduplicating
// overlapping plugin paths (selecting the highest compatible semantic version
// and merging per-repository credentials) and checking engine support.
//
// Entries are combined in three groups before deduplication to preserve legacy
// compiler ordering: main workflow entries in declaration order, then all
// imported string entries in import order, then all imported object entries in
// import order.
func Resolve(main Config, imports []Config, opts Options) (Config, error) {
	ordered := make([]Reference, 0, len(main.References))
	for _, ref := range main.References {
		ordered = append(ordered, ref.Clone())
	}
	for _, imp := range imports {
		for i, ref := range imp.References {
			if !imp.entryIsObject(i) {
				ordered = append(ordered, ref.Clone())
			}
		}
	}
	for _, imp := range imports {
		for i, ref := range imp.References {
			if imp.entryIsObject(i) {
				ordered = append(ordered, ref.Clone())
			}
		}
	}

	if len(ordered) == 0 {
		return Config{}, nil
	}

	for i, ref := range ordered {
		if err := validatePluginSpec(i, ref.Plugin); err != nil {
			return Config{}, err
		}
	}

	merged, err := mergeValidatedRefs(ordered)
	if err != nil {
		return Config{}, err
	}

	if !opts.EngineSupports {
		return Config{}, fmt.Errorf("plugins are not supported by engine %q; remove the plugins field or use an engine with Agent Plugins support. See: %s", opts.EngineID, constants.DocsEnginesURL)
	}

	log.Printf("Resolve: resolved %d plugin reference(s)", len(merged))
	return Config{References: merged}, nil
}

func validatePluginSpec(i int, plugin string) error {
	parsed := ParseRef(plugin)
	if !parsed.IsRemote || parsed.Ref == "" {
		return fmt.Errorf("plugins[%d]: invalid plugin reference %q; expected owner/repository[/path]@ref, for example github/awesome-copilot/plugins/example@v1", i, plugin)
	}
	if hasPathTraversalSegment(parsed.RepoPath) {
		return fmt.Errorf("plugins[%d]: repository path %q must not contain '.' or '..' segments; expected a plain repository-relative path", i, parsed.RepoPath)
	}
	if !parsed.IsFullSHA && len(parsed.Ref) == 40 && gitutil.IsValidFullSHACaseInsensitive(parsed.Ref) {
		return fmt.Errorf("plugins[%d]: ref %q looks like a commit SHA but must be lowercase hexadecimal; expected all-lowercase hex characters, for example a1b2c3", i, parsed.Ref)
	}
	if looksLikeAmbiguousSHA(parsed.Ref) {
		return fmt.Errorf("plugins[%d]: ref %q looks like a truncated or malformed commit SHA; use the full 40-character lowercase SHA or a branch/tag name", i, parsed.Ref)
	}
	if !parsed.IsFullSHA && (!refCharsRegexp.MatchString(parsed.Ref) || strings.Contains(parsed.Ref, "..")) {
		return fmt.Errorf("plugins[%d]: ref %q contains unsupported characters; expected letters, digits, '.', '_', '-', and '/', starting with a letter or digit and not containing '..', for example v1.2.3", i, parsed.Ref)
	}
	return nil
}

// hasPathTraversalSegment prevents plugin checkout subpaths from escaping
// their dedicated .gh-aw-plugins/plugin-N directory.
func hasPathTraversalSegment(repoPath string) bool {
	for segment := range strings.SplitSeq(repoPath, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

// looksLikeAmbiguousSHA rejects 7-to-40 character hex refs that are not a full
// canonical lowercase 40-char SHA to avoid truncated-SHA confusion.
func looksLikeAmbiguousSHA(ref string) bool {
	return len(ref) >= 7 && len(ref) <= 40 && gitutil.IsHexString(ref) && !gitutil.IsValidFullSHA(ref)
}

func refAuthEqual(a, b Reference) bool {
	if a.GitHubToken != b.GitHubToken {
		return false
	}
	return reflect.DeepEqual(a.GitHubApp, b.GitHubApp)
}

func mergeRefAuth(target *Reference, repoPath string, incoming Reference) error {
	if !incoming.HasAuth() {
		return nil
	}
	if !target.HasAuth() {
		target.GitHubToken = incoming.GitHubToken
		target.GitHubApp = incoming.GitHubApp.Clone()
		return nil
	}
	if !refAuthEqual(*target, incoming) {
		return fmt.Errorf("plugin %q is declared with conflicting github-token/github-app credentials; use the same credentials for every declaration", repoPath)
	}
	return nil
}

func mergeValidatedRefs(refs []Reference) ([]Reference, error) {
	merged := make([]Reference, 0, len(refs))
	indexByPath := make(map[string]int, len(refs))

	for _, ref := range refs {
		parsed := ParseRef(ref.Plugin)
		index, exists := indexByPath[parsed.RepoPath]
		if !exists {
			indexByPath[parsed.RepoPath] = len(merged)
			merged = append(merged, ref)
			continue
		}

		existing := ParseRef(merged[index].Plugin)
		if existing.Ref == parsed.Ref {
			if err := mergeRefAuth(&merged[index], parsed.RepoPath, ref); err != nil {
				return nil, err
			}
			continue
		}
		if !semverutil.IsValid(existing.Ref) || !semverutil.IsValid(parsed.Ref) {
			return nil, fmt.Errorf("plugin %q is declared with conflicting refs %q and %q; use the same ref for every declaration", parsed.RepoPath, existing.Ref, parsed.Ref)
		}
		if !semverutil.IsCompatible(existing.Ref, parsed.Ref) {
			return nil, fmt.Errorf("plugin %q is declared with incompatible semantic versions %q and %q", parsed.RepoPath, existing.Ref, parsed.Ref)
		}
		if err := mergeRefAuth(&merged[index], parsed.RepoPath, ref); err != nil {
			return nil, err
		}
		if semverutil.Compare(parsed.Ref, existing.Ref) > 0 {
			merged[index].Plugin = ref.Plugin
		}
	}

	return merged, nil
}
