// Package skills owns decoding and validation for top-level skills settings.
package skills

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

// FieldName is the top-level frontmatter key owned by this slice.
const FieldName = "skills"

var log = logger.New("workflow:skills")

// repoPathRegexp matches the repository (and optional skill sub-path) portion
// of a remote skill spec, e.g. "owner/repo" or "owner/repo/skill/path".
var repoPathRegexp = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*$`)

// refCharsRegexp restricts non-SHA refs (branch/tag names) to a safe character
// set. This is deliberately more permissive than a SHA (branch names may contain "/"
// for hierarchical names such as "release/1.0") while still preventing shell/argument
// injection when the ref is later passed to "gh" subprocesses.
var refCharsRegexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./-]*$`)

var localPathRegexp = regexp.MustCompile(`^(?:\./)?(?:\.[A-Za-z0-9_-][A-Za-z0-9_.-]*|[A-Za-z0-9_-][A-Za-z0-9_.-]*)(?:/(?:\.[A-Za-z0-9_-][A-Za-z0-9_.-]*|[A-Za-z0-9_-][A-Za-z0-9_.-]*))*$`)

var githubTokenExpressionPattern = actionslanguageservice.CredentialExpressionPattern(true, false, false)

// Reference describes a single skills[] entry in workflow frontmatter.
// It supports both string-only entries and object entries with per-skill auth.
type Reference struct {
	Skill       string            `json:"skill,omitempty"`
	Enabled     *Condition        `json:"enabled,omitempty"`
	GitHubToken string            `json:"github-token,omitempty"`
	GitHubApp   *githubapp.Config `json:"github-app,omitempty"`
}

// Config holds decoded frontmatter skills entries.
// Its zero value means no skills are configured.
type Config struct {
	References []Reference
}

// Enabled reports whether any skills are configured.
func (c Config) Enabled() bool {
	return len(c.References) > 0
}

// Specs returns the plain skill spec strings in declaration order, or nil when empty.
func (c Config) Specs() []string {
	if len(c.References) == 0 {
		return nil
	}
	specs := make([]string, 0, len(c.References))
	for _, ref := range c.References {
		if ref.Skill == "" {
			continue
		}
		specs = append(specs, ref.Skill)
	}
	if len(specs) == 0 {
		return nil
	}
	return specs
}

// ParsedSpec classifies a skill reference for validation and resolution.
type ParsedSpec struct {
	Trimmed      string
	RepoPath     string
	Ref          string
	IsLocal      bool
	IsExpression bool
	IsRemote     bool
	IsFullSHA    bool
}

// ParseSpec classifies local paths, expressions, and valid remote skill
// references. It does not validate local paths or non-SHA remote refs; callers
// apply their respective validation or resolution behavior to the result.
func ParseSpec(spec string) ParsedSpec {
	parsed := ParsedSpec{Trimmed: strings.TrimSpace(spec)}
	if parsed.Trimmed == "" {
		return parsed
	}
	if strings.Contains(parsed.Trimmed, "${{") {
		parsed.IsExpression = true
		return parsed
	}
	if !strings.Contains(parsed.Trimmed, "@") {
		parsed.IsLocal = true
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

// LooksLikeAmbiguousSHA reports whether ref is composed entirely of hex characters
// with a length between 7 and 40 (inclusive) but is not itself a valid, canonical
// (lowercase, 40-char) full SHA. Such values are rejected as skill refs because they
// could be mistaken for (or silently truncate to) a real commit SHA, which is a
// well-known ref-confusion/collision risk; authors should use the full 40-character
// lowercase SHA or a clearly non-SHA branch/tag name instead.
func LooksLikeAmbiguousSHA(ref string) bool {
	return len(ref) >= 7 && len(ref) <= 40 && gitutil.IsHexString(ref) && !gitutil.IsValidFullSHA(ref)
}

// IsValidNonSHARef reports whether ref is a safe non-SHA branch/tag ref.
func IsValidNonSHARef(ref string) bool {
	return refCharsRegexp.MatchString(ref) && !strings.Contains(ref, "..")
}

// IsValidGitHubTokenExpression reports whether token matches the allowed
// per-skill github-token expression policy (secrets or needs outputs).
func IsValidGitHubTokenExpression(token string) bool {
	return githubTokenExpressionPattern.MatchString(token)
}

// Decode decodes and validates a top-level skills frontmatter section.
// A nil or empty list returns the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	rawSkills, ok := section.([]any)
	if !ok {
		return Config{}, errors.New("skills must be an array of skill references. Example: skills: [\"owner/repo@sha\"]")
	}

	log.Printf("Decode: decoding %d skill entr(ies)", len(rawSkills))
	if len(rawSkills) == 0 {
		return Config{}, nil
	}

	refs := make([]Reference, 0, len(rawSkills))
	for i, rawSkill := range rawSkills {
		switch typed := rawSkill.(type) {
		case string:
			if err := validateSpecValue(typed, i); err != nil {
				return Config{}, err
			}
			refs = append(refs, Reference{Skill: strings.TrimSpace(typed)})
		case map[string]any:
			ref, err := decodeObjectEntry(typed, i)
			if err != nil {
				return Config{}, err
			}
			refs = append(refs, ref)
		default:
			return Config{}, fmt.Errorf("skills[%d] must be a string or object. Example: skills[%d]: \"owner/repo@sha\" or {skill: \"owner/repo@sha\"}", i, i)
		}
	}

	log.Printf("Decode: decoded %d skill reference(s)", len(refs))
	return Config{References: refs}, nil
}

func decodeObjectEntry(entry map[string]any, idx int) (Reference, error) {
	if len(entry) == 0 {
		return Reference{}, fmt.Errorf("skills[%d] must include a non-empty skill field. Example: skills[%d]: {skill: \"owner/repo@sha\"}", idx, idx)
	}
	skillValue, hasSkill := entry["skill"]
	if !hasSkill {
		return Reference{}, fmt.Errorf("skills[%d].skill is required. Example: skills[%d].skill: \"owner/repo@sha\"", idx, idx)
	}
	skillSpec, ok := skillValue.(string)
	if !ok {
		return Reference{}, fmt.Errorf("skills[%d].skill must be a string. Example: skills[%d].skill: \"owner/repo@sha\"", idx, idx)
	}
	if strings.TrimSpace(skillSpec) == "" {
		return Reference{}, fmt.Errorf("skills[%d].skill must be a non-empty string. Example: skills[%d].skill: \"owner/repo@sha\"", idx, idx)
	}
	if err := validateSpecValue(skillSpec, idx); err != nil {
		return Reference{}, err
	}

	for _, key := range slices.Sorted(maps.Keys(entry)) {
		switch key {
		case "skill", "github-token", "github-app", "enabled":
			// allowed
		default:
			return Reference{}, fmt.Errorf("skills[%d].%s is not supported; allowed fields are skill, github-token, github-app, enabled", idx, key)
		}
	}

	_, hasToken := entry["github-token"]
	_, hasApp := entry["github-app"]
	if hasToken && hasApp {
		return Reference{}, fmt.Errorf("skills[%d]: github-token and github-app are mutually exclusive; use one or the other", idx)
	}

	ref := Reference{Skill: strings.TrimSpace(skillSpec)}
	if value, ok := entry["enabled"]; ok {
		condition, err := decodeCondition(value)
		if err != nil {
			return Reference{}, fmt.Errorf("skills[%d].enabled: %w", idx, err)
		}
		ref.Enabled = condition
	}
	if tokenValue, hasToken := entry["github-token"]; hasToken {
		token, ok := tokenValue.(string)
		if !ok {
			return Reference{}, fmt.Errorf("skills[%d].github-token must be a string. Example: skills[%d].github-token: \"${{ secrets.MY_TOKEN }}\"", idx, idx)
		}
		if !IsValidGitHubTokenExpression(token) {
			return Reference{}, fmt.Errorf(
				"skills[%d].github-token must be a valid GitHub token expression. Example: skills[%d].github-token: \"${{ secrets.NAME }}\" or \"${{ needs.auth.outputs.token }}\"",
				idx,
				idx,
			)
		}
		ref.GitHubToken = token
	}
	if app, hasApp := entry["github-app"]; hasApp {
		appMap, ok := app.(map[string]any)
		if !ok || appMap == nil {
			return Reference{}, fmt.Errorf("skills[%d].github-app must be an object. Example: skills[%d].github-app: {client-id: \"Iv1.abc\", private-key: \"...\"}", idx, idx)
		}
		parsed := githubapp.Parse(appMap)
		if !parsed.HasRequiredCredentials() {
			return Reference{}, fmt.Errorf("skills[%d].github-app must include non-empty client-id/app-id and private-key. Example: skills[%d].github-app: {client-id: \"Iv1.abc\", private-key: \"...\"}", idx, idx)
		}
		ref.GitHubApp = parsed
	}
	return ref, nil
}

func validateSpecValue(skillSpec string, idx int) error {
	parsed := ParseSpec(skillSpec)
	if parsed.Trimmed == "" {
		return fmt.Errorf("skills[%d] must be a non-empty string. Example: skills[%d]: \"owner/repo@abc1234...\"", idx, idx)
	}
	// Local path references (no "@" and not an expression) are allowed; they
	// are installed with --from-local at runtime and rewritten to a remote
	// repospec by "gh aw add".
	if parsed.IsLocal {
		if !localPathRegexp.MatchString(parsed.Trimmed) {
			return fmt.Errorf(
				"skills[%d] local paths must be repository-relative without '..' traversal segments (got %q). Example: skills[%d]: \"./skills/my-skill\"",
				idx,
				skillSpec,
				idx,
			)
		}
		return nil
	}

	// GitHub Actions expressions are not supported as skill refs: they cannot be
	// syntax-validated or resolved to a SHA at compile time.
	if parsed.IsExpression {
		return fmt.Errorf(
			"skills[%d] must use owner/repo@<ref> or owner/repo/skill/path@<ref> and does not support expressions (got %q). Example: skills[%d]: \"owner/repo@main\" or skills[%d]: \"owner/repo@abcdef1234567890abcdef1234567890abcdef12\"",
			idx,
			skillSpec,
			idx,
			idx,
		)
	}

	if !parsed.IsRemote {
		return fmt.Errorf(
			"skills[%d] must use owner/repo@<ref> or owner/repo/skill/path@<ref> (got %q). Example: skills[%d]: \"owner/repo@main\" or skills[%d]: \"owner/repo@abcdef1234567890abcdef1234567890abcdef12\"",
			idx,
			skillSpec,
			idx,
			idx,
		)
	}

	// An empty ref ("owner/repo@") explicitly opts out of pinning: the skill is
	// installed from the repository's default branch.
	if parsed.Ref == "" || parsed.IsFullSHA {
		return nil
	}

	if LooksLikeAmbiguousSHA(parsed.Ref) {
		return fmt.Errorf(
			"skills[%d] ref %q looks like a truncated or malformed commit SHA (got %q); use the full 40-character lowercase SHA or a branch/tag name",
			idx,
			parsed.Ref,
			skillSpec,
		)
	}

	if !IsValidNonSHARef(parsed.Ref) {
		return fmt.Errorf(
			"skills[%d] ref %q contains unsupported characters; refs may only contain letters, digits, '.', '_', '-', and '/', must start with a letter or digit, and must not contain '..' (got %q)",
			idx,
			parsed.Ref,
			skillSpec,
		)
	}

	return nil
}
