package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

var skillsFrontmatterLog = logger.New("workflow:skills_frontmatter")

// parsedSkillRefSpec is the compatibility view used by plugin installation.
type parsedSkillRefSpec struct {
	trimmed      string
	repoPath     string
	ref          string
	isLocal      bool
	isExpression bool
	isRemote     bool
	isFullSHA    bool
}

// parseSkillRefSpec delegates skill reference classification to the skills slice.
func parseSkillRefSpec(spec string) parsedSkillRefSpec {
	parsed := skills.ParseSpec(spec)
	return parsedSkillRefSpec{
		trimmed:      parsed.Trimmed,
		repoPath:     parsed.RepoPath,
		ref:          parsed.Ref,
		isLocal:      parsed.IsLocal,
		isExpression: parsed.IsExpression,
		isRemote:     parsed.IsRemote,
		isFullSHA:    parsed.IsFullSHA,
	}
}
