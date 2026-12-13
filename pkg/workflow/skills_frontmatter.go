package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

var skillsFrontmatterLog = logger.New("workflow:skills_frontmatter")

// SkillReference is a compatibility alias for skills.Reference until 02p
// switches downstream compiler readers directly onto the skills slice.
type SkillReference = skills.Reference

// looksLikeAmbiguousSHA delegates to the skills slice until plugins migrates to its own slice.
func looksLikeAmbiguousSHA(ref string) bool {
	return skills.LooksLikeAmbiguousSHA(ref)
}

// parsedSkillRefSpec is a compatibility projection of skills.ParsedSpec used by
// plugin helpers and skills readers until 01z and 02p migrate them.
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
