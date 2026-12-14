package memory

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var commentLog = logger.New("workflow:comment_memory")

// CommentConfig holds decoded tools.comment-memory settings.
type CommentConfig struct {
	Max                      *string           `yaml:"max,omitempty"`
	GitHubToken              string            `yaml:"github-token,omitempty"`
	GitHubApp                *githubapp.Config `yaml:"github-app,omitempty"`
	Staged                   *string           `yaml:"staged,omitempty"`
	Footer                   *string           `yaml:"footer,omitempty"`
	BodyFooter               string            `yaml:"body-footer,omitempty"`
	IssueIntent              *bool             `yaml:"issue-intent,omitempty"`
	NormalizeClosingKeywords *bool             `yaml:"normalize-closing-keywords,omitempty"`
	Samples                  []map[string]any  `yaml:"samples,omitempty"`
	Target                   string            `yaml:"target,omitempty"`
	TargetRepoSlug           string            `yaml:"target-repo,omitempty"`
	AllowedRepos             []string          `yaml:"allowed-repos,omitempty"`
	MemoryID                 string            `yaml:"memory-id,omitempty"`
}

// Clone returns a deep copy of c so callers can modify fields without mutating
// the original CommentConfig.
func (c *CommentConfig) Clone() *CommentConfig {
	if c == nil {
		return nil
	}
	cp := *c
	if c.Max != nil {
		v := *c.Max
		cp.Max = &v
	}
	cp.GitHubApp = c.GitHubApp.Clone()
	if c.Staged != nil {
		v := *c.Staged
		cp.Staged = &v
	}
	if c.Footer != nil {
		v := *c.Footer
		cp.Footer = &v
	}
	if c.IssueIntent != nil {
		v := *c.IssueIntent
		cp.IssueIntent = &v
	}
	if c.NormalizeClosingKeywords != nil {
		v := *c.NormalizeClosingKeywords
		cp.NormalizeClosingKeywords = &v
	}
	cp.AllowedRepos = slices.Clone(c.AllowedRepos)
	if c.Samples != nil {
		cp.Samples = make([]map[string]any, len(c.Samples))
		for i, sample := range c.Samples {
			cp.Samples[i] = maps.Clone(sample)
		}
	}
	return &cp
}

// IsStaged reports whether comment-memory has literal staged: true.
func (c *CommentConfig) IsStaged() bool {
	return c != nil && c.Staged != nil && *c.Staged == "true"
}

func defaultCommentConfig() *CommentConfig {
	one := "1"
	return &CommentConfig{
		Max:      &one,
		MemoryID: "default",
	}
}

func decodeComment(raw any) (*CommentConfig, error) {
	switch v := raw.(type) {
	case nil:
		commentLog.Print("comment-memory explicitly disabled with null")
		return nil, nil
	case bool:
		if !v {
			commentLog.Print("comment-memory explicitly disabled with false")
			return nil, nil
		}
		return defaultCommentConfig(), nil
	}

	commentLog.Print("Parsing comment-memory configuration")
	configData, ok := raw.(map[string]any)
	if !ok {
		return defaultCommentConfig(), nil
	}

	cfg := &CommentConfig{}

	if maxVal, exists := configData["max"]; exists && maxVal != nil {
		maxStr, valid := decodeTemplatableIntString(maxVal)
		if !valid {
			commentLog.Printf("Invalid max value: %v", maxVal)
			return nil, nil
		}
		cfg.Max = &maxStr
	}

	if footerVal, exists := configData["footer"]; exists && footerVal != nil {
		footerStr, valid := decodeTemplatableBoolString(footerVal)
		if !valid {
			commentLog.Printf("Invalid footer value: %v", footerVal)
			return nil, nil
		}
		cfg.Footer = &footerStr
	}

	if stagedVal, exists := configData["staged"]; exists && stagedVal != nil {
		stagedStr, valid := decodeTemplatableBoolString(stagedVal)
		if !valid {
			return defaultCommentConfig(), nil
		}
		cfg.Staged = &stagedStr
	}

	cfg.Target = decodeCommentTarget(configData["target"])
	if slug, ok := configData["target-repo"].(string); ok {
		cfg.TargetRepoSlug = slug
	}
	repos, err := slicedecode.StringList(configData["allowed-repos"], "tools.comment-memory.allowed-repos")
	if err != nil {
		return nil, err
	}
	if len(repos) > 0 {
		cfg.AllowedRepos = repos
	}
	if memoryID, ok := configData["memory-id"].(string); ok {
		cfg.MemoryID = memoryID
	}
	if token, ok := configData["github-token"].(string); ok {
		cfg.GitHubToken = token
	}
	cfg.GitHubApp, err = githubapp.Decode(configData["github-app"], "tools.comment-memory.github-app")
	if err != nil {
		return nil, err
	}
	if bodyFooter, ok := configData["body-footer"].(string); ok {
		cfg.BodyFooter = bodyFooter
	}
	if issueIntent, ok := configData["issue-intent"].(bool); ok {
		cfg.IssueIntent = &issueIntent
	}
	if normalize, ok := configData["normalize-closing-keywords"].(bool); ok {
		cfg.NormalizeClosingKeywords = &normalize
	}
	if samples := decodeCommentSamples(configData["samples"]); len(samples) > 0 {
		cfg.Samples = samples
	}

	if cfg.Max == nil {
		one := "1"
		cfg.Max = &one
	}
	if cfg.MemoryID == "" {
		cfg.MemoryID = "default"
	}
	return cfg, nil
}

func decodeTemplatableIntString(val any) (string, bool) {
	switch v := val.(type) {
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case float64:
		return strconv.Itoa(int(v)), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case string:
		if !actionslanguageservice.IsWholeExpression(v) {
			return "", false
		}
		return v, true
	default:
		return "", false
	}
}

func decodeTemplatableBoolString(val any) (string, bool) {
	switch v := val.(type) {
	case bool:
		if v {
			return "true", true
		}
		return "false", true
	case string:
		if !actionslanguageservice.IsWholeExpression(v) {
			return "", false
		}
		return v, true
	default:
		return "", false
	}
}

func decodeCommentTarget(val any) string {
	switch v := val.(type) {
	case string:
		number := strings.TrimPrefix(v, "#")
		if stringutil.IsPositiveInteger(number) {
			return number
		}
		return v
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float64:
		return strconv.Itoa(int(v))
	default:
		return ""
	}
}

func decodeCommentSamples(raw any) []map[string]any {
	switch v := raw.(type) {
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for i, m := range v {
			out[i] = maps.Clone(m)
		}
		return out
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				out = append(out, maps.Clone(m))
			}
		}
		return out
	default:
		return nil
	}
}
